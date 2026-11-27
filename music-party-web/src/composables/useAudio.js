// src/composables/useAudio.js

import { ref, onMounted, onUnmounted, watch } from 'vue';
import { socketService } from '../services/socket';
import { WS_DEST } from '../constants/api';
import { audioDiagnostics, sanitizePlaybackError } from '../utils/audioDiagnostics';
import { createAudioRecovery } from '../utils/audioRecovery';
import { bufferedAheadMs, canResumeLocalHold } from '../utils/localAudioBuffer';

// 阈值常量
const ENDED_RESYNC_DELAY = 2500;       // 当前曲播完但服务器未推新曲时，等待多久后主动重同步
const POSITION_STATE_INTERVAL = 1000;  // setPositionState 节流间隔（ms）
const SHELL_NOTIFY_INTERVAL = 15000;   // 安卓原生壳通知栏进度刷新间隔（ms）
const RECOVERY_ERROR_GRACE_MS = 250;   // 切歌后短暂窗口内忽略迟到 error
const DIAGNOSTICS_SAMPLE_INTERVAL = 1000;
const DRIFT_CORRECTION_COOLDOWN_MS = 3000;

// 本机声音恢复：以实际媒体时间是否前进为准，事件本身不算成功。
const RECOVERY_CONFIG = {
    maxAttempts: 3,
    initialDelayMs: 8000,
    retryDelayMs: 3000,
    longRetryDelayMs: 6000,
    errorRetryDelayMs: 1500,
    verifyMs: 4000,
    successWindowMs: 1500,
    successAdvanceMs: 500,
};

export function useAudio(audioRef, playerStore, visualsSuspended, publishDesktopLyrics) {
    const isBuffering = ref(false);
    const retryCount = ref(0);
    const isErrorState = ref(false);
    let syncTimer = null;
    let wakeLock = null;
    let endedTimer = null;
    let endedTrackId = null;
    let endedPlaybackId = '';
    let lastPositionStateAt = 0;
    let lastShellNotifyAt = 0;

    // === 会话/异步守卫 ===
    let playSeq = 0;
    let sessionEpoch = 0;
    let sessionStartedAt = Date.now();
    let lastDiagAt = 0;
    let lastDiagEvent = '';
    let lastDiagEventAt = 0;
    let lastTickAt = 0;
    let localHoldSince = 0;
    let removeRateListener;

    const recovery = createAudioRecovery(RECOVERY_CONFIG);
    let recoveryAlignment = { attempt: 0, done: false };
    let suppressCorrectionUntil = 0;
    let nextDriftCorrectionAt = 0;

    // === 服务器 seek 对齐 ===
    // 仅当 PlayerState.seekRevision 变化（= 有一次成功 seek）时强制应用服务器目标位置；
    // 普通播放仍沿用下方 2s / 200ms 的纠偏阈值，避免正常播放被频繁打断。
    let lastSeekRevision = Number.isFinite(Number(playerStore.seekRevision)) ? Number(playerStore.seekRevision) : 0;
    let lastSeekPlaybackId = playerStore.playbackId || '';
    let pendingSeekTarget = null; // { playbackId, revision, targetMs }

    const getAudio = () => audioRef.value;
    const readPlaybackProgress = (audio = getAudio(), targetMs = playerStore.getCurrentProgress()) => {
        if (!playerStore.nowPlaying && !playerStore.isLoading) return 0;
        return audio && !audio.paused ? audio.currentTime * 1000 : targetMs;
    };

    const getTargetMs = () => {
        try {
            const value = Number(playerStore.getCurrentProgress());
            return Number.isFinite(value) ? Math.max(0, Math.round(value)) : 0;
        } catch (error) {
            return 0;
        }
    };

    const recordDiagnostics = (event, stage = '', extra = {}, force = false) => {
        const now = Date.now();
        if (!force && event === lastDiagEvent && now - lastDiagEventAt < 500) return;
        lastDiagEvent = event;
        lastDiagEventAt = now;
        const audio = getAudio();
        try {
            audioDiagnostics.record({
                t: now,
                event,
                stage,
                elapsedMs: Math.max(0, now - sessionStartedAt),
                readyState: audio ? audio.readyState : undefined,
                networkState: audio ? audio.networkState : undefined,
                paused: audio ? !!audio.paused : undefined,
                actualMs: audio ? Math.round((audio.currentTime || 0) * 1000) : 0,
                targetMs: getTargetMs(),
                hidden: document.hidden,
                bufferedAheadMs: audio ? bufferedAheadMs(audio.buffered, audio.currentTime * 1000) : undefined,
                rateMilli: audio ? audio.playbackRate * 1000 : undefined,
                tickGapMs: extra.tickGapMs,
                error: extra.error || '',
                attempt: extra.attempt ?? recovery.attempts()
            });
        } catch (error) {
            // 诊断绝不影响播放。
        }
    };

    const toAbsoluteUrl = (value) => {
        if (typeof document === 'undefined') return value || '';
        try {
            return new URL(value, document.baseURI).href;
        } catch (error) {
            return value || '';
        }
    };

    const audioMatchesCurrentSource = () => {
        const audio = getAudio();
        const expected = playerStore.nowPlaying?.music?.url;
        if (!audio || !expected) return false;
        const actual = audio.currentSrc;
        if (!actual) return true; // 尚未建立 currentSrc，不据此丢弃事件
        return actual === toAbsoluteUrl(expected);
    };

    const applyServerSeekTarget = (playbackId, revision) => {
        const audio = getAudio();
        if (!audio || !playerStore.nowPlaying) return;
        const targetMs = playerStore.getCurrentProgress();
        if (!Number.isFinite(targetMs)) return;
        // Give a deliberate seek time to settle without a second, automatic seek.
        nextDriftCorrectionAt = Date.now() + DRIFT_CORRECTION_COOLDOWN_MS;

        if (audio.readyState >= 1) {
            try {
                audio.currentTime = targetMs / 1000;
            } catch (e) {
                // 某些媒体状态暂时不可 seek，等 ready 后由 flush 再试
                pendingSeekTarget = { playbackId, revision, targetMs };
                return;
            }
            playerStore.localProgress = Math.round(targetMs);
        } else {
            // 音频尚未 ready：记录目标，在 canplay 后应用一次
            pendingSeekTarget = { playbackId, revision, targetMs };
        }
    };

    const flushPendingSeekTarget = () => {
        if (!pendingSeekTarget) return;
        const pending = pendingSeekTarget;
        // 防旧目标覆盖新曲：播放标识或版本已变化就丢弃
        if (pending.playbackId !== playerStore.playbackId
            || pending.revision !== playerStore.seekRevision
            || !playerStore.nowPlaying) {
            pendingSeekTarget = null;
            return;
        }
        const audio = getAudio();
        if (!audio) return;
        if (audio.readyState < 1) return;
        pendingSeekTarget = null;
        const targetMs = playerStore.getCurrentProgress();
        if (!Number.isFinite(targetMs)) return;
        try {
            audio.currentTime = targetMs / 1000;
        } catch (e) {
            return;
        }
        playerStore.localProgress = Math.round(targetMs);
    };

    // 恢复尝试成功后只做一次“跟房间当前位置”的对齐；不要和 200ms 纠偏抢。
    const maybeAlignRecoveryTarget = () => {
        if (!recovery.isAttempting()) return false;
        const audio = getAudio();
        if (!audio || audio.readyState < 2 || !playerStore.nowPlaying) return false;
        const attempt = recovery.attempts();
        if (!recoveryAlignment.attempt || recoveryAlignment.attempt !== attempt) {
            recoveryAlignment = { attempt, done: false };
        }
        if (recoveryAlignment.done) return false;

        const targetMs = playerStore.getCurrentProgress();
        if (!Number.isFinite(targetMs) || targetMs <= 0) {
            recoveryAlignment.done = true;
            return false;
        }

        try {
            const duration = Number(audio.duration);
            let targetSec = targetMs / 1000;
            if (Number.isFinite(duration) && duration > 0) {
                targetSec = Math.min(targetSec, Math.max(0, duration - 0.25));
            }
            const seekable = audio.seekable;
            if (seekable && seekable.length > 0) {
                const target = targetSec;
                let inRange = false;
                for (let i = 0; i < seekable.length; i += 1) {
                    if (target >= seekable.start(i) - 0.25 && target <= seekable.end(i) + 0.25) {
                        inRange = true;
                        break;
                    }
                }
                if (!inRange) {
                    recoveryAlignment.done = true;
                    recordDiagnostics('align-skipped', 'recovery', { attempt }, true);
                    return false;
                }
            }
            audio.currentTime = targetSec;
            recoveryAlignment.done = true;
            recovery.noteAlignment({ now: Date.now(), currentTimeMs: targetSec * 1000 });
            suppressCorrectionUntil = Date.now() + 2000;
            recordDiagnostics('align', 'recovery', { attempt }, true);
            return true;
        } catch (error) {
            recoveryAlignment.done = true;
            recordDiagnostics('align-failed', 'recovery', {
                attempt,
                error: sanitizePlaybackError(error)
            }, true);
            return false;
        }
    };

    // 请求唤醒锁 (防止 WebSocket 断连)
    const requestWakeLock = async () => {
        if ('wakeLock' in navigator) {
            try {
                wakeLock = await navigator.wakeLock.request('screen');
                console.log('Wake Lock active');
            } catch (err) {
                console.warn('Wake Lock request failed:', err);
            }
        }
    };

    // 释放唤醒锁
    const releaseWakeLock = async () => {
        if (wakeLock !== null) {
            await wakeLock.release();
            wakeLock = null;
        }
    };

    // 更新系统媒体中心 (锁屏控制)
    const updateMediaSession = () => {
        if (!('mediaSession' in navigator) || !playerStore.nowPlaying) return;

        const music = playerStore.nowPlaying.music;

        // 1. 设置元数据
        navigator.mediaSession.metadata = new MediaMetadata({
            title: music.name,
            artist: music.artists.join(' / '),
            artwork: [
                { src: music.coverUrl, sizes: '512x512', type: 'image/png' }
            ]
        });

        // 2. 注册控制事件 (关键：告诉系统我们支持后台控制)
        try {
            navigator.mediaSession.setActionHandler('play', () => playerStore.togglePause());
            navigator.mediaSession.setActionHandler('pause', () => playerStore.togglePause());
            navigator.mediaSession.setActionHandler('previoustrack', () => playerStore.playPrevious());
            navigator.mediaSession.setActionHandler('nexttrack', () => playerStore.playNext());
        } catch (e) {
            console.warn('Media Session actions warning:', e);
        }
    };

    // 安卓原生壳：把播放状态推给通知栏媒体控制器（window.AndroidBridge 由原生注入）
    const notifyAndroidShell = () => {
        const bridge = typeof window !== 'undefined' ? window.AndroidBridge : null;
        if (!bridge?.updateMedia || !playerStore.nowPlaying) return;
        const music = playerStore.nowPlaying.music;
        bridge.updateMedia(JSON.stringify({
            title: music.name,
            artist: music.artists.join(' / '),
            position: Math.round(readPlaybackProgress() / 1000),
            duration: Math.round((music.duration || 0) / 1000),
            paused: playerStore.isPaused,
            coverUrl: music.coverUrl || '',
        }));
    };

    // 尝试播放并处理浏览器拦截；play() resolve 不等于恢复成功，只有实际时间前进才算。
    const safePlay = async () => {
        const audio = getAudio();
        if (!audio || !playerStore.nowPlaying || playerStore.isPaused || playerStore.localBufferHold) return;
        const seq = ++playSeq;
        const epoch = sessionEpoch;

        try {
            await audio.play();
            if (seq !== playSeq || epoch !== sessionEpoch) return;
            updateMediaSession();
            requestWakeLock();
            recordDiagnostics('play-resolved', 'play');
        } catch (e) {
            if (seq !== playSeq || epoch !== sessionEpoch) return;
            const errorName = sanitizePlaybackError(e);
            recordDiagnostics('play-rejected', 'play', { error: errorName }, true);
            if (e?.name === 'AbortError') return;
            if (e?.name === 'NotAllowedError') {
                isBuffering.value = false;
                isErrorState.value = true;
                retryCount.value = recovery.attempts();
                recovery.forceFailure('autoplay-blocked');
                recordDiagnostics('play-blocked', 'failure', { error: errorName }, true);
                return;
            }
            // 其他 play rejection 交给 error/stalled/时间看门狗，不在这里做无限重试。
        }
    };

    const performRecoveryAttempt = (attempt, reason) => {
        const audio = getAudio();
        if (!audio || !playerStore.nowPlaying?.music?.url) return;
        recoveryAlignment = { attempt, done: false };
        isErrorState.value = false;
        isBuffering.value = true;
        retryCount.value = attempt;
        playSeq += 1;
        recordDiagnostics('retry', 'recovery', { attempt }, true);

        try {
            // load() 会中止 seek；清除上一轮 stuck seeking 的宽限，给新请求重新计时。
            recovery.noteReloadStarted({ now: Date.now(), currentTimeMs: 0 });
            audio.load();
        } catch (error) {
            recordDiagnostics('retry-load-failed', 'recovery', {
                attempt,
                error: sanitizePlaybackError(error)
            }, true);
        }

        // load() 后主动起播一次；canplay 还会再尝试。两者都受同一 session 守卫。
        if (!playerStore.isPaused) void safePlay();

        // 只请求既有房间状态，不发送暂停/切歌/seek，也不强制重建已连接 socket。
        playerStore.tryReconnect();
        socketService.send(WS_DEST.RESYNC);
    };

    const handleRecoveryAction = (action) => {
        if (!action || action.type === 'none') return;
        if (action.type === 'attempt') {
            performRecoveryAttempt(action.attempt, action.reason);
            return;
        }
        if (action.type === 'success') {
            recoveryAlignment.done = true;
            suppressCorrectionUntil = Date.now() + 1000;
            isErrorState.value = false;
            isBuffering.value = false;
            retryCount.value = 0;
            flushPendingSeekTarget();
            recordDiagnostics('success', 'recovery', { attempt: 0 }, true);
            return;
        }
        if (action.type === 'exhausted') {
            recoveryAlignment.done = true;
            isBuffering.value = false;
            isErrorState.value = true;
            retryCount.value = recovery.attempts();
            recordDiagnostics('exhausted', 'failure', { attempt: recovery.attempts() }, true);
        }
    };

    const resetPlaybackSession = (reason) => {
        sessionEpoch += 1;
        playSeq += 1;
        clearTimeout(endedTimer);
        endedTimer = null;
        endedTrackId = null;
        endedPlaybackId = '';
        recoveryAlignment = { attempt: 0, done: false };
        suppressCorrectionUntil = 0;
        nextDriftCorrectionAt = 0;
        pendingSeekTarget = null;
        recovery.startSession({ now: Date.now(), currentTimeMs: 0 });
        sessionStartedAt = Date.now();
        retryCount.value = 0;
        isErrorState.value = false;
        recordDiagnostics('session-start', reason, {}, true);
    };

    // === 1. 监听资源加载 (canplay/seeked) ===
    const checkAutoPlay = () => {
        if (!playerStore.nowPlaying) return;
        isBuffering.value = false;
        clearTimeout(endedTimer);

        // 服务端 seek 目标若因音频未 ready 被暂存，在 canplay 后应用一次
        flushPendingSeekTarget();
        maybeAlignRecoveryTarget();

        if (playerStore.isPaused) {
            getAudio()?.pause();
        } else {
            void safePlay();
        }
        recordDiagnostics('canplay', 'media');
    };

    const handleSeeked = () => {
        const audio = getAudio();
        if (audio) {
            recovery.noteSeeking({
                now: Date.now(),
                currentTimeMs: audio.currentTime * 1000,
                seeking: false
            });
        }
        recordDiagnostics('seeked', 'media');
        checkAutoPlay();
    };

    // === 2. 监听后端状态变化 ===
    watch(() => playerStore.isPaused, (newPaused) => {
        const audio = getAudio();
        if (!audio) return;
        const now = Date.now();
        if (newPaused) {
            playSeq += 1;
            audio.pause();
            isBuffering.value = false;
            recovery.notePaused({
                now,
                currentTimeMs: audio.currentTime * 1000,
                paused: true
            });
            if ('mediaSession' in navigator) navigator.mediaSession.playbackState = 'paused';
            releaseWakeLock();
            recordDiagnostics('paused', 'control', {}, true);
        } else {
            recovery.notePaused({
                now,
                currentTimeMs: audio.currentTime * 1000,
                paused: false
            });
            void safePlay();
            if ('mediaSession' in navigator) navigator.mediaSession.playbackState = 'playing';
            recordDiagnostics('resumed', 'control', {}, true);
        }
        notifyAndroidShell();
    });

    // Local hold never emits a room command. Keep the loaded element so the
    // browser can fill its existing buffer instead of restarting the request.
    watch(() => playerStore.localBufferHold, (held) => {
        const audio = getAudio();
        if (!audio) return;
        const now = Date.now();
        playSeq += 1;
        if (held) {
            localHoldSince = now;
            audio.pause();
            recovery.notePaused({ now, currentTimeMs: audio.currentTime * 1000, paused: true });
            recordDiagnostics('local-hold', 'buffer', {}, true);
        } else {
            recovery.notePaused({ now, currentTimeMs: audio.currentTime * 1000, paused: playerStore.isPaused });
            if (playerStore.nowPlaying) {
                applyServerSeekTarget(playerStore.playbackId, playerStore.seekRevision);
                if (isErrorState.value && !playerStore.isPaused) playerStore.requestAudioRetry();
                else void safePlay();
            }
            recordDiagnostics('local-catch-up', 'buffer', {}, true);
        }
    });

    // === 3. 监听切歌/重播/换源 ===
    let lastPlaybackKey = '';
    let lastMusic = null;

    const getPlaybackKey = () => {
        const music = playerStore.nowPlaying?.music;
        if (!music) return '';
        return `${playerStore.playbackId || ''}\u0000${music.id || ''}\u0000${music.url || ''}`;
    };

    const applyPlaybackChange = ([key, loading]) => {
        const music = playerStore.nowPlaying?.music;

        // 服务器短暂 nowPlaying=null 且 isLoading：保留 lastGoodUrl 与当前会话，
        // 不要清 src、不要打断上一首，也不要把恢复会话判死。
        if (!music) {
            if (loading) {
                recordDiagnostics('playback-null', 'session');
                return;
            }
            if (lastPlaybackKey === '' && !lastMusic) return;
            lastPlaybackKey = '';
            lastMusic = null;
            sessionEpoch += 1;
            playSeq += 1;
            clearTimeout(endedTimer);
            endedTimer = null;
            endedTrackId = null;
            endedPlaybackId = '';
            recovery.stopSession();
            recoveryAlignment = { attempt: 0, done: false };
            suppressCorrectionUntil = 0;
            isBuffering.value = false;
            isErrorState.value = false;
            playerStore.localBufferHold = false;
            retryCount.value = 0;
            getAudio()?.pause();
            recordDiagnostics('playback-clear', 'session', {}, true);
            return;
        }

        if (key === lastPlaybackKey) return;

        const previousMusic = lastMusic;
        const sameSource = !!previousMusic
            && previousMusic.id === music.id
            && previousMusic.url === music.url;
        lastPlaybackKey = key;
        lastMusic = music;

        resetPlaybackSession('track-change');
        const audio = getAudio();
        const hasLiveAudio = !!audio && !audio.paused && audio.readyState >= 2;
        // 同一 URL 只换 playbackId 时音频可能仍在播；此时不要把界面锁进“缓冲中”。
        isBuffering.value = !playerStore.isPaused && (!sameSource || !hasLiveAudio);

        if ('mediaSession' in navigator) {
            navigator.mediaSession.metadata = new MediaMetadata({
                title: music.name,
                artist: music.artists.join(' / '),
                artwork: [{ src: music.coverUrl, sizes: '512x512', type: 'image/png' }]
            });
        }
        updateMediaSession();
        notifyAndroidShell();

        // 同一 URL 的重播/新 playbackId 不会让浏览器自动重载；结束时显式重载。
        if (sameSource && audio && (audio.ended || (audio.paused && !playerStore.isPaused))) {
            try {
                audio.load();
            } catch (error) {
                recordDiagnostics('replay-load-failed', 'session', {
                    error: sanitizePlaybackError(error)
                }, true);
            }
            if (!playerStore.isPaused) void safePlay();
        }
    };

    watch([getPlaybackKey, () => playerStore.isLoading], applyPlaybackChange, { immediate: true });

    // === 4. 错误重试：由恢复控制器决定次数/间隔，不再用裸 1.5s timer ===
    const handleError = () => {
        const audio = getAudio();
        const now = Date.now();
        const expected = playerStore.nowPlaying?.music?.url;
        const errorName = sanitizePlaybackError(audio?.error);
        recordDiagnostics('error', 'media', { error: errorName }, true);

        if (!expected) {
            recordDiagnostics('error-no-source', 'media', { error: errorName }, true);
            return;
        }
        if (!audioMatchesCurrentSource()) {
            recordDiagnostics('error-stale-source', 'media', { error: errorName }, true);
            return;
        }
        if (now - sessionStartedAt < RECOVERY_ERROR_GRACE_MS) {
            recordDiagnostics('error-grace-ignored', 'media', { error: errorName }, true);
            return;
        }
        if (playerStore.isPaused || recovery.isExhausted() || isErrorState.value) return;

        isBuffering.value = true;
        recovery.noteError({ now });
    };

    // === 5. 音频自然结束兜底：服务器没推新曲就主动重同步 ===
    const handleEnded = () => {
        if (playerStore.isPaused) return; // 服务器暂停态：保持暂停，不动作
        recovery.noteEnded({ now: Date.now() });
        isBuffering.value = false;
        recordDiagnostics('ended', 'media', {}, true);

        endedTrackId = playerStore.nowPlaying?.music?.id ?? null;
        endedPlaybackId = playerStore.playbackId || '';
        clearTimeout(endedTimer);
        endedTimer = setTimeout(() => {
            const currentId = playerStore.nowPlaying?.music?.id ?? null;
            const currentPlaybackId = playerStore.playbackId || '';
            // 超时仍停留在同一曲（或无曲目）→ 服务器广播丢失/连接异常
            if (currentId === endedTrackId && currentPlaybackId === endedPlaybackId) {
                console.warn('[Ended] No next track pushed, forcing resync...');
                playerStore.tryReconnect();
                socketService.send(WS_DEST.RESYNC);
            }
        }, ENDED_RESYNC_DELAY);
    };

    // === 6. 媒体事件：只更新 UI/诊断；超时由 200ms 时间看门狗决定 ===
    const onWaiting = () => {
        if (!playerStore.nowPlaying) return;
        recovery.noteWaiting();
        if (playerStore.isPaused || recovery.isExhausted() || isErrorState.value) return;
        isBuffering.value = true;
        recordDiagnostics('waiting', 'media');
    };

    const onStalled = () => {
        if (!playerStore.nowPlaying) return;
        if (playerStore.isPaused || recovery.isExhausted() || isErrorState.value) return;
        isBuffering.value = true;
        recordDiagnostics('stalled', 'media');
    };

    const onLoadStart = () => {
        if (!playerStore.nowPlaying) return;
        if (recovery.isExhausted() || isErrorState.value) return;
        if (!playerStore.isPaused) isBuffering.value = true;
        recordDiagnostics('loadstart', 'media');
    };

    const onSeeking = () => {
        const audio = getAudio();
        if (!audio) return;
        recovery.noteSeeking({
            now: Date.now(),
            currentTimeMs: audio.currentTime * 1000,
            seeking: true
        });
        recordDiagnostics('seeking', 'media');
    };

    const onSuspended = () => {
        recordDiagnostics('suspend', 'media');
    };

    const onPlaying = () => {
        isBuffering.value = false;
        flushPendingSeekTarget();
        recordDiagnostics('playing', 'media');
    };

    // 页面可见性变化监听
    const handleVisibilityChange = () => {
        recordDiagnostics('visibility', 'window', {}, true);
        if (document.visibilityState === 'visible') {
            playerStore.localProgress = readPlaybackProgress();
            playerStore.tryReconnect();
            // 回到前台无条件重同步，立即对齐服务器进度
            socketService.send(WS_DEST.RESYNC);
            if (!playerStore.isPaused) requestWakeLock();
        }
    };

    // 网络状态监听
    const handleNetworkChange = () => {
        if (navigator.onLine) {
            console.log('[Network] Back online, checking socket...');
            playerStore.tryReconnect();
            socketService.send(WS_DEST.RESYNC);
        }
    };
    const handlePlaybackRateChange = () => recordDiagnostics('rate-change', 'media', {}, true);
    const handleWindowBlur = () => recordDiagnostics('focus-lost', 'window', {}, true);
    const handleWindowFocus = () => recordDiagnostics('focus-return', 'window', {}, true);

    // 手动“重试播放”：只重置本机恢复预算并触发一次本地 load，不发送房间控制。
    watch(() => playerStore.audioRetryNonce, () => {
        const audio = getAudio();
        if (!audio || !playerStore.nowPlaying?.music?.url) return;
        if (playerStore.isPaused || playerStore.localBufferHold) {
            recordDiagnostics('manual-retry-blocked', 'recovery', {}, true);
            return;
        }
        playSeq += 1;
        isErrorState.value = false;
        isBuffering.value = true;
        retryCount.value = 0;
        const now = Date.now();
        if (!recovery.isActive()) {
            recovery.startSession({ now, currentTimeMs: audio.currentTime * 1000 });
        }
        recovery.requestManualRetry({ now, currentTimeMs: audio.currentTime * 1000 });
        recoveryAlignment = { attempt: 0, done: false };
        suppressCorrectionUntil = 0;
        recordDiagnostics('manual-retry', 'recovery', {}, true);
    });

    // === 7. 进度条同步与恢复看门狗 ===
    onMounted(() => {
        document.addEventListener('visibilitychange', handleVisibilityChange);
        window.addEventListener('online', handleNetworkChange);
        window.addEventListener('blur', handleWindowBlur);
        window.addEventListener('focus', handleWindowFocus);
        const audioElement = getAudio();
        audioElement?.addEventListener('ratechange', handlePlaybackRateChange);

        // 注册通知栏媒体控制的 Web 端动作（由原生 evaluateJavascript 调用）
        if (typeof window !== 'undefined') {
            window.MusicPartyControl = {
                togglePause: () => playerStore.togglePause(),
                next: () => playerStore.playNext(),
            };
        }

        lastTickAt = performance.now();
        syncTimer = setInterval(() => {
            const now = Date.now();
            const audio = getAudio();
            const tickAt = performance.now();
            const tickGapMs = tickAt - lastTickAt;
            lastTickAt = tickAt;

            if (!playerStore.nowPlaying) {
                publishDesktopLyrics();
                // 服务器短暂 null 但 isLoading：AudioEngine 仍保留 lastGoodUrl，
                // 进度继续跟随实际音频，不要显示成 0 并打断下一首。
                if (!visualsSuspended()) playerStore.localProgress = readPlaybackProgress(audio, 0);
                return;
            }

            // 0. 若存在暂存的服务器 seek 目标，且音频已 ready，则补应用
            flushPendingSeekTarget();

            // 1. 获取理论上的正确进度
            const targetTime = playerStore.getCurrentProgress();
            const localHold = playerStore.localBufferHold;
            if (localHold && audio && !isErrorState.value && audioMatchesCurrentSource() &&
                canResumeLocalHold(audio.buffered, targetTime, now - localHoldSince, playerStore.isPaused)) {
                playerStore.localBufferHold = false;
            }

            // 2. 后台不持续发布 UI 进度，音频和系统媒体控件仍用实际播放位置。
            if (!visualsSuspended()) playerStore.localProgress = readPlaybackProgress(audio, targetTime);
            publishDesktopLyrics();

            // 3. 强行同步逻辑 (纠偏)：恢复尝试/验证/对齐期间不抢媒体控制权。
            if (audio && !localHold && !audio.seeking && !isBuffering.value && !isErrorState.value
                && !recovery.isAttempting() && now > suppressCorrectionUntil && now >= nextDriftCorrectionAt) {
                if (playerStore.isPaused) {
                    if (Math.abs(audio.currentTime * 1000 - targetTime) > 200) {
                        nextDriftCorrectionAt = now + DRIFT_CORRECTION_COOLDOWN_MS;
                        audio.currentTime = targetTime / 1000;
                    }
                } else {
                    const domTime = audio.currentTime * 1000;
                    const threshold = document.hidden ? 10000 : 2000;
                    if (Math.abs(domTime - targetTime) > threshold) {
                        if (audio.readyState >= 2) {
                            nextDriftCorrectionAt = now + DRIFT_CORRECTION_COOLDOWN_MS;
                            console.log(`[Sync] Correcting time (${document.hidden ? 'bg' : 'fg'}): ${domTime} -> ${targetTime}`);
                            recordDiagnostics('sync-correction', 'control', {}, true);
                            audio.currentTime = targetTime / 1000;
                        }
                    }
                }
            }

            // 4. 恢复看门狗：实际媒体时间是否前进，而不是 waiting/playing 事件次数。
            if (audio) {
                const action = recovery.tick({
                    now,
                    currentTimeMs: audio.currentTime * 1000,
                    paused: playerStore.isPaused || localHold,
                    seeking: !!audio.seeking,
                    hasTrack: true
                });
                handleRecoveryAction(action);
            }

            // 5. 每秒一条脱敏采样，便于重开后回看最近约 100 秒。
            if (now - lastDiagAt >= DIAGNOSTICS_SAMPLE_INTERVAL || tickGapMs >= 650) {
                lastDiagAt = now;
                recordDiagnostics(tickGapMs >= 650 ? 'tick-delayed' : 'sample', 'periodic', { tickGapMs }, true);
            }

            // 6. 锁屏/通知栏真实进度（节流，避免每 200ms 都调用）
            if (now - lastPositionStateAt >= POSITION_STATE_INTERVAL
                && 'mediaSession' in navigator && navigator.mediaSession.setPositionState) {
                lastPositionStateAt = now;
                try {
                    navigator.mediaSession.setPositionState({
                        duration: playerStore.nowPlaying.music.duration / 1000,
                        playbackRate: playerStore.isPaused || localHold ? 0 : 1,
                        position: readPlaybackProgress(audio, targetTime) / 1000,
                    });
                } catch (e) {
                    // 某些状态（如无有效时长）会抛异常，忽略
                }
            }

            // 7. 安卓原生壳：定期刷新通知栏进度（WebView 无原生 MediaSession，靠轮询补偿）
            if (now - lastShellNotifyAt >= SHELL_NOTIFY_INTERVAL) {
                lastShellNotifyAt = now;
                notifyAndroidShell();
            }
        }, 200);
        removeRateListener = () => audioElement?.removeEventListener('ratechange', handlePlaybackRateChange);
    });

    onUnmounted(() => {
        sessionEpoch += 1;
        playSeq += 1;
        recovery.stopSession();
        if (typeof window !== 'undefined') {
            delete window.MusicPartyControl;
        }
        document.removeEventListener('visibilitychange', handleVisibilityChange);
        window.removeEventListener('online', handleNetworkChange);
        window.removeEventListener('blur', handleWindowBlur);
        window.removeEventListener('focus', handleWindowFocus);
        removeRateListener?.();
        clearInterval(syncTimer);
        clearTimeout(endedTimer);
        releaseWakeLock();
    });

    return {
        isBuffering,
        isErrorState,
        retryCount,
        handleError,
        checkAutoPlay,
        handleSeeked,
        handleEnded,
        onWaiting,
        onStalled,
        onLoadStart,
        onSeeking,
        onSuspended,
        onPlaying
    };
}
