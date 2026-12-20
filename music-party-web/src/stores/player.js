// src/stores/player.js

import { defineStore } from 'pinia';
import { ref, computed, watch } from 'vue';
import { useUserStore } from './user';
import { socketService } from '../services/socket';
import { createSocketSubscriptions, createSocketCallbacks } from '../services/socketHandler'; // 引入新文件
import { musicApi } from '../api/music';
import { WS_DEST } from '../constants/api';
import { STORAGE_KEYS } from '../constants/keys';
import { loadLyrics } from '../utils/lyricsRetry';
import {
    createRenameConfirmation,
    normalizeNicknameForServer,
    queuePreferredNicknameWrite
} from '../utils/preferredNickname.js';

// 改名成功由服务端 /user/queue/me 确认；超时后丢弃，避免旧请求误写首选名。
const RENAME_CONFIRM_TIMEOUT_MS = 20000;

/** 兼容字符串/对象两种歌词响应，并容忍后端尚未下发 instrumental 字段。 */
function normalizeLyricsPayload(data) {
    if (typeof data === 'string') {
        return { original: data, translated: '', instrumental: false };
    }
    if (!data || typeof data !== 'object') {
        return { original: '', translated: '', instrumental: false };
    }
    return {
        original: typeof data.original === 'string' ? data.original : '',
        translated: typeof data.translated === 'string' ? data.translated : '',
        instrumental: data.instrumental === true
    };
}

export const usePlayerStore = defineStore('player', () => {
    // === 1. State ===
    const nowPlaying = ref(null);
    const queue = ref([]);
    const isPaused = ref(false);
    const playMode = ref('SEQUENTIAL'); // 'SEQUENTIAL' | 'SHUFFLE' | 'REPEAT_ONE'
    const isShuffle = computed(() => playMode.value === 'SHUFFLE');
    const isRepeatOne = computed(() => playMode.value === 'REPEAT_ONE');
    const isFairShuffle = ref(true);
    const allowOfflineShuffle = ref(false);
    const isPauseLocked = ref(false);
    const isSkipLocked = ref(false);
    const isPlayModeLocked = ref(false);
    // 进度调整锁：固定接口契约 PlayerState.isSeekLocked，默认锁定 true
    const isSeekLocked = ref(true);
    // 当前播放标识：每开始一首新歌/新片段更新，seek/pause 不更新（固定接口契约）
    const playbackId = ref('');
    // seek 成功版本号：仅成功 seek 递增（服务端 PlayerState.seekRevision，缺失时按 0 兼容）
    const seekRevision = ref(0);

    // 歌词（原文/译文均保存 LRC 文本）
    const lyricText = ref('');
    const translatedLyricText = ref('');
    const lyricStatus = ref('idle'); // idle | loading | ready | empty | error | instrumental
    const lyricError = ref('');
    const lyricsRetryNonce = ref(0);

    // seek 交互：
    //   seekPreviewMs —— 拖动中的纯预览，不发请求、不动 audio
    //   seekPending    —— 已提交、等待服务器确认的展示位置（防止旧音频进度回拉显示）
    const seekPreviewMs = ref(null);
    const seekPending = ref(null);

    const connected = ref(false);
    // STOMP 已连接时，首份房间状态可能还没到。此时不能按断线前的进度恢复。
    const roomStateReady = ref(false);
    const isLoading = ref(false);
    const streamListenerCount = ref(0);
    const streamActive = ref(false);
    const lastControlTime = ref(0);
    const remotePosition = ref(0);
    const lastSyncTime = ref(0);
    const localProgress = ref(0);
    const isBuffering = ref(false);
    const isErrorState = ref(false);
    // 本机声音恢复：按钮只递增这个令牌，由 useAudio 消费；不发送任何房间控制。
    const audioRetryNonce = ref(0);
    const localBufferHold = ref(false);

    // 投票切歌相关
    const isVoteSkipEnabled = ref(false);
    const voteSkipThreshold = ref(0.5);
    const voteSkipWaitTime = ref(15);
    const currentVotes = ref(0);
    const eligibleUsers = ref(0);
    // 上一首 / 双向导航投票状态（后端 PlayerState 可选字段，缺省兼容）
    const canPrevious = ref(false);
    const previousVotes = ref(0);
    const navigationVoteDirection = ref('');

    const config = ref({
        maxQueueSize: 1000,
        maxHistorySize: 50,
        maxUserSongs: 100,
        maxPlaylistImportSize: 100,
        maxChatHistorySize: 1000,
        minChatIntervalMs: 1000,
        maxChatMessageLength: 200,
        neteaseEnabled: true,
        bilibiliEnabled: true,
        voteSkipEnabled: false,
        voteSkipThreshold: 0.5,
        voteSkipWaitTime: 15,
        neteaseCookieConfigured: false,
        privateDj: {
            mode: 'OFF',
            fillBlankEnabled: false,
            joinQueueEnabled: false,
            custodyEnabled: false
        }
    });

    const userStore = useUserStore();
    const LOCAL_COOLDOWN = 500; // 稍微调低一点冷却时间提升手感

    // 用户主动发起的改名：只有服务端随后确认的正式名字才能更新共享首选名。
    // 连接时被服务器加去重后缀、改名被拒绝或游客回退都不会匹配到这里。
    const renameConfirmation = createRenameConfirmation(
        (name) => { void queuePreferredNicknameWrite(name); },
        { timeoutMs: RENAME_CONFIRM_TIMEOUT_MS }
    );

    const confirmRenameFromServer = (me) => {
        if (renameConfirmation.confirmed(me?.name, me?.isGuest)) {
            userStore.showNameModal = false;
            userStore.renameError = '';
        }
    };

    // RENAME_FAILED 会在 userStore.renameError 中留下原因，及时丢弃待确认请求。
    watch(() => userStore.renameError, (message) => {
        if (message) renameConfirmation.failed();
    });

    // === 2. Logic ===
    const getCurrentProgress = () => {
        if (!nowPlaying.value) return 0;
        if (isPaused.value) {
            return remotePosition.value;
        } else {
            // 本地简单的推算：服务器给的进度 + (当前时间 -收到包的时间)
            return remotePosition.value + (Date.now() - lastSyncTime.value);
        }
    };

    /** 进度显示：拖动预览 > 等待服务器确认的位置 > 服务器锚点推算 */
    const getDisplayProgress = () => {
        if (seekPreviewMs.value != null) return seekPreviewMs.value;
        if (seekPending.value) return seekPending.value.positionMs;
        return getCurrentProgress();
    };

    const requireAuth = () => {
        if (userStore.isGuest) {
            userStore.showNameModal = true;
            return false;
        }
        return true;
    };

    const checkCooldown = () => {
        const now = Date.now();
        if (now - lastControlTime.value < LOCAL_COOLDOWN) {
            // 这里可以不再弹 Toast 报错，而是静默失败，避免刷屏
            return false;
        }
        lastControlTime.value = now;
        return true;
    };

    // === 3. Actions ===

    const syncState = (state) => {
        roomStateReady.value = true;
        const prevPlaybackId = playbackId.value;
        const prevSeekRevision = seekRevision.value;
        const hasSeekRevisionField = Number.isFinite(Number(state.seekRevision));

        nowPlaying.value = state.nowPlaying;
        queue.value = state.queue;
        isPaused.value = state.isPaused;
        playMode.value = state.playMode || (state.isShuffle ? 'SHUFFLE' : 'SEQUENTIAL');
        isFairShuffle.value = state.isFairShuffle !== undefined ? state.isFairShuffle : true;
        allowOfflineShuffle.value = state.allowOfflineShuffle || false;
        isPauseLocked.value = state.isPauseLocked || false;
        isSkipLocked.value = state.isSkipLocked || false;
        isPlayModeLocked.value = state.isPlayModeLocked || false;
        // 默认锁定：旧服务端未下发 isSeekLocked 时按 true 处理
        isSeekLocked.value = state.isSeekLocked !== undefined ? !!state.isSeekLocked : true;
        playbackId.value = state.playbackId || '';
        // 可选兼容：旧服务端没有 seekRevision 时始终按 0 处理
        seekRevision.value = hasSeekRevisionField ? Number(state.seekRevision) : 0;
        isLoading.value = state.isLoading || false;
        streamListenerCount.value = state.streamListenerCount || 0;
        streamActive.value = state.isStreamEnabled || false;

        // 投票状态同步
        isVoteSkipEnabled.value = state.isVoteSkipEnabled || false;
        voteSkipThreshold.value = state.voteSkipThreshold || 0.5;
        voteSkipWaitTime.value = state.voteSkipWaitTime || 15;
        currentVotes.value = state.currentVotes || 0;
        eligibleUsers.value = state.eligibleUsers || 0;
        canPrevious.value = state.canPrevious !== undefined ? !!state.canPrevious : false;
        previousVotes.value = Number(state.previousVotes) || 0;
        navigationVoteDirection.value = state.navigationVoteDirection || '';

        // 记录服务器发来的进度和收到包的时间
        if (state.nowPlaying) {
            remotePosition.value = Number(state.nowPlaying.currentPosition) || 0;
            lastSyncTime.value = Date.now();
        } else {
            remotePosition.value = 0;
        }

        // 切歌 / 成功的 seek 都会让本地等待态失效，避免旧位置覆盖新状态
        const playbackChanged = state.playbackId !== prevPlaybackId;
        const revisionChanged = seekRevision.value !== prevSeekRevision;
        if (!state.nowPlaying || playbackChanged) {
            seekPending.value = null;
        } else if (revisionChanged) {
            seekPending.value = null;
            // 成功 seek 后立即用服务器新锚点更新 UI；音频由 useAudio 在 revision 变化时对齐
            localProgress.value = remotePosition.value;
        } else if (!hasSeekRevisionField && seekPending.value) {
            // 兼容没有 seekRevision 的旧服务端：位置接近即视为已应用
            const pending = seekPending.value;
            if (pending.playbackId === playbackId.value
                && Math.abs(remotePosition.value - pending.positionMs) <= 1000) {
                seekPending.value = null;
            }
        }
        if (seekPending.value && Date.now() - seekPending.value.at > 5000) {
            seekPending.value = null;
        }

        if (state.onlineUsers) {
            userStore.setOnlineUsers(state.onlineUsers, state.reconnectingUsers ?? []);
        }

        if (state.config) {
            config.value = { ...state.config };
        }
    };

    const connect = async (entryNickname) => {
        let pendingEntryName = normalizeNicknameForServer(entryNickname);
        // 本房间已有确认名时直接沿用；只有全新房间才在有限时间内读取共享首选名。
        // 普通浏览器/网关异常返回空字符串，仍按原来的游客流程连接。
        let connectName = '';
        try {
            connectName = await userStore.resolveConnectName();
        } catch (e) {
            connectName = '';
        }
        const authHeaders = {
            'user-name': connectName || '游客',
            'user-token': userStore.userToken,
            'room-password': localStorage.getItem(STORAGE_KEYS.ROOM_PASSWORD) || ''
        };

        // 使用抽离出的订阅配置
        const subscriptions = createSocketSubscriptions();

        const applyUserIdentity = (me) => {
            // me: { token, sessionId, name, isGuest }
            userStore.initUser(me.sessionId, me.name, me.isGuest);
        };

        // 初始 /app/user/me 响应只同步身份，不能当作改名成功。
        subscriptions[WS_DEST.USER_ME] = (me) => {
            applyUserIdentity(me);
            // Existing tokens keep their server identity on connect. Apply only an
            // explicit edit through the same confirmed rename path as the member list.
            const requested = pendingEntryName;
            pendingEntryName = '';
            if (requested && (me.isGuest || requested !== me.name)) renameUser(requested);
        };

        // Java 只在改名成功后推送 /user/queue/me，用它核对首选名更新。
        subscriptions[WS_DEST.USER_ME_UPDATE] = (me) => {
            applyUserIdentity(me);
            confirmRenameFromServer(me);
        };

        const callbacks = createSocketCallbacks();
        // A pending rename belongs to one STOMP session. Drop it on disconnect
        // and on every new connection so a late ack from an old session cannot
        // update the shared name after a reconnect.
        const originalOnConnect = callbacks.onConnect;
        callbacks.onConnect = (...args) => {
            renameConfirmation.failed();
            if (originalOnConnect) originalOnConnect(...args);
        };
        const originalOnDisconnect = callbacks.onDisconnect;
        callbacks.onDisconnect = (...args) => {
            renameConfirmation.failed();
            if (originalOnDisconnect) originalOnDisconnect(...args);
        };

        socketService.connect(authHeaders, callbacks, subscriptions);
    };

    const tryReconnect = () => {
        if (!connected.value) {
            socketService.forceReconnect();
        }
    };

    const requestResync = () => socketService.send(WS_DEST.RESYNC);
    // 仅重试本机 audio；不 pause/切歌/seek，也不重建房间连接。
    const requestAudioRetry = () => {
        audioRetryNonce.value += 1;
    };

    // --- 指令发送 ---
    const playNext = () => requireAuth() && checkCooldown() && socketService.send(WS_DEST.PLAYER_NEXT);
    const playPrevious = () => requireAuth() && checkCooldown() && socketService.send(WS_DEST.PLAYER_PREVIOUS);
    const togglePause = () => requireAuth() && checkCooldown() && socketService.send(WS_DEST.PLAYER_PAUSE);
    const cyclePlayMode = () => requireAuth() && checkCooldown() && socketService.send(WS_DEST.PLAYER_SHUFFLE);

    const enqueue = (platform, musicId) => requireAuth() && socketService.send(WS_DEST.ENQUEUE, { platform, musicId });
    const enqueuePlaylist = (platform, playlistId) => requireAuth() && socketService.send(WS_DEST.ENQUEUE_PLAYLIST, { platform, playlistId });
    const topSong = (queueId) => requireAuth() && socketService.send(WS_DEST.QUEUE_TOP, { queueId });
    const removeSong = (queueId) => requireAuth() && socketService.send(WS_DEST.QUEUE_REMOVE, { queueId });

    const bindAccount = (platform, accountId) => {
        socketService.send(WS_DEST.USER_BIND, { platform, accountId });
        userStore.updateBinding(platform, accountId);
    };

    const renameUser = (newName) => {
        // 记住这次主动改名，等 /user/queue/me 确认后再更新共享首选名。
        renameConfirmation.requested(newName);
        socketService.send(WS_DEST.USER_RENAME, { newName });
        // userStore.saveName(newName) removed; relying on backend sync
    };

    const sendLike = () => {
        // 上报当前本地播放位置（音频实际听到的位置），服务器用它作为打点，
        // 避免服务器时钟从歌曲开始计时、音频需缓冲后才起播导致打点超前于听感位置
        if (requireAuth()) socketService.send(WS_DEST.PLAYER_LIKE, { position: Math.round(localProgress.value) });
    };

    const sendChatMessage = (content) => {
        if (requireAuth()) socketService.send(WS_DEST.CHAT_SEND, { content });
    };

    const sendMemberSeek = (playbackIdValue, positionMs) => {
        socketService.send(WS_DEST.PLAYER_SEEK, {
            playbackId: playbackIdValue,
            positionMs: Math.round(positionMs)
        });
    };

    // === seek 交互状态（仅 UI 层，不动真实 audio） ===
    const setSeekPreview = (positionMs) => {
        seekPreviewMs.value = Math.max(0, Math.round(Number(positionMs) || 0));
    };
    const clearSeekPreview = () => {
        seekPreviewMs.value = null;
    };
    const beginSeekPending = (playbackIdValue, positionMs) => {
        seekPending.value = {
            playbackId: playbackIdValue,
            positionMs: Math.max(0, Math.round(Number(positionMs) || 0)),
            at: Date.now()
        };
    };
    const clearSeekPending = () => {
        seekPending.value = null;
    };

    // 歌词监听：切歌/换源后旧请求的响应必须丢弃
    watch([
        () => {
            const music = nowPlaying.value?.music;
            return music ? `${music.platform || ''}\u0000${music.id || ''}` : '';
        }, lyricsRetryNonce],
        async (_, __, onCleanup) => {
            const request = new AbortController();
            onCleanup(() => request.abort());
            lyricText.value = '';
            translatedLyricText.value = '';
            lyricError.value = '';

            const music = nowPlaying.value?.music;
            if (!music?.id) {
                lyricStatus.value = 'idle';
                return;
            }

            lyricStatus.value = 'loading';
            const platform = music.platform;
            try {
                const data = await loadLyrics(signal => musicApi.getLyrics(platform, music.id, signal), request.signal);
                if (request.signal.aborted) return;
                const normalized = normalizeLyricsPayload(data);
                lyricText.value = normalized.original;
                translatedLyricText.value = normalized.translated;
                if (normalized.instrumental) {
                    lyricStatus.value = 'instrumental';
                } else if (!normalized.original.trim() && !normalized.translated.trim()) {
                    lyricStatus.value = 'empty';
                } else {
                    lyricStatus.value = 'ready';
                }
            } catch (e) {
                if (request.signal.aborted) return;
                lyricStatus.value = 'error';
                lyricError.value = e?.response?.data?.message || '歌词加载失败';
            }
        },
        { immediate: true }
    );

    return {
        nowPlaying, queue, isPaused, playMode, isShuffle, isRepeatOne, isFairShuffle, allowOfflineShuffle, config,
        isPauseLocked, isSkipLocked, isPlayModeLocked, isSeekLocked, playbackId, seekRevision,
        connected, roomStateReady, isLoading, lyricText, translatedLyricText, lyricStatus, lyricError,
        seekPreviewMs, seekPending,
        localProgress, isBuffering, isErrorState, audioRetryNonce, localBufferHold, streamListenerCount, streamActive,
        isVoteSkipEnabled, voteSkipThreshold, voteSkipWaitTime, currentVotes, eligibleUsers,
        canPrevious, previousVotes, navigationVoteDirection,
        connect, tryReconnect, getCurrentProgress, getDisplayProgress, syncState, // 导出 syncState
        requestAudioRetry, retryLyrics: () => { lyricsRetryNonce.value++; },
        playNext, playPrevious, togglePause, cyclePlayMode,
        enqueue, enqueuePlaylist, topSong, removeSong,
        bindAccount, renameUser, sendChatMessage, sendLike,
        sendMemberSeek, setSeekPreview, clearSeekPreview, beginSeekPending, clearSeekPending, requestResync
    };
});
