// src/stores/personalAccount.js
//
// 个人网易云账号（仅本机整合版 gateway 可用）：
//   - 状态只保存在本 store，不上报/广播，也不替换房间 user binding。
//   - 二维码登录/退出由本机 Go gateway 持久化；网页只负责发起与展示。
//   - 个人红心状态按曲目 id 缓存；切歌不会把旧歌结果写进新歌的红心。
//   - 账号/二维码生命周期用 generation 失效在途 status/poll/like 响应。
import { defineStore } from 'pinia';
import { computed, onScopeDispose, ref } from 'vue';
import { localAccountApi } from '../api/localAccount.js';
import {
    PERSONAL_UNAVAILABLE_MESSAGE,
    isPersonalLikeSupported,
    isQrExpiredCode,
    isQrSuccessPayload,
    personalLikeKey
} from '../utils/personal.js';

const EMPTY_LIKE = { liked: false, loading: false, loaded: false, error: '' };

export const usePersonalAccountStore = defineStore('personalAccount', () => {
    const available = ref(null);   // null 未检查 / true 可用 / false 不可用
    const checked = ref(false);
    const loggedIn = ref(false);
    const nickname = ref('');
    const userId = ref('');
    const statusError = ref('');

    const qrImage = ref('');
    const qrMessage = ref('');
    const qrActive = ref(false);
    const qrLoading = ref(false);

    const likeStates = ref({});

    let flowEpoch = 0;             // 账号/二维码/身份变化时代际递增
    let pollTimer = null;
    let polling = false;
    const likeTokens = new Map();

    const availabilityMessage = computed(() => statusError.value || PERSONAL_UNAVAILABLE_MESSAGE);
    const canUse = computed(() => available.value === true);

    function stopPolling() {
        if (pollTimer) {
            clearInterval(pollTimer);
            pollTimer = null;
        }
    }

    function resetLikeCache() {
        likeStates.value = {};
        likeTokens.clear();
    }

    /** 账号/二维码生命周期变化时，取消在途 like 的 loading 占位（保留已读状态）。 */
    function invalidateLikeRequests() {
        likeTokens.clear();
        const next = {};
        for (const [key, state] of Object.entries(likeStates.value)) {
            next[key] = state.loading ? { ...state, loading: false, error: '' } : state;
        }
        likeStates.value = next;
    }

    /** 身份变化（登录/退出/换账号）必须清掉旧账号的收藏缓存，并失效在途响应。 */
    function applyIdentity(next) {
        const nextLoggedIn = !!next.loggedIn;
        const nextNickname = next.nickname || '';
        const nextUserId = next.userId != null ? String(next.userId) : '';
        const changed = nextLoggedIn !== loggedIn.value
            || nextNickname !== nickname.value
            || nextUserId !== userId.value;
        if (changed) {
            resetLikeCache();
            flowEpoch += 1;
        }
        loggedIn.value = nextLoggedIn;
        nickname.value = nextNickname;
        userId.value = nextUserId;
    }

    async function refreshStatus() {
        const epoch = ++flowEpoch;
        invalidateLikeRequests();
        checked.value = true;
        try {
            const data = await localAccountApi.status();
            if (epoch !== flowEpoch) return { ok: false, stale: true };
            available.value = true;
            statusError.value = '';
            applyIdentity({
                loggedIn: !!data?.loggedIn,
                nickname: data?.nickname,
                userId: data?.userId
            });
            if (loggedIn.value) stopPolling();
            return { ok: true };
        } catch (e) {
            if (epoch !== flowEpoch) return { ok: false, stale: true };
            available.value = false;
            statusError.value = e?.status === 404
                ? PERSONAL_UNAVAILABLE_MESSAGE
                : '网易云账号状态获取失败';
            // 失败时不擅自清空已经登录的身份；仅标记状态不可用
            return { ok: false, message: statusError.value };
        }
    }

    async function startQr() {
        if (!canUse.value) {
            return { ok: false, message: availabilityMessage.value };
        }
        const epoch = ++flowEpoch;
        invalidateLikeRequests();
        stopPolling();
        qrLoading.value = true;
        qrMessage.value = '';
        try {
            const data = await localAccountApi.startQr();
            if (epoch !== flowEpoch) return { ok: false, stale: true };
            qrImage.value = data?.image || '';
            qrMessage.value = data?.message || '请使用网易云音乐扫码';
            qrActive.value = !!qrImage.value;
            if (qrActive.value) startPolling();
            return { ok: qrActive.value, message: qrMessage.value };
        } catch (e) {
            if (epoch !== flowEpoch) return { ok: false, stale: true };
            qrActive.value = false;
            stopPolling();
            return { ok: false, message: e?.message || PERSONAL_UNAVAILABLE_MESSAGE };
        } finally {
            if (epoch === flowEpoch) qrLoading.value = false;
        }
    }

    async function pollQrOnce() {
        if (!qrActive.value || polling) return;
        const epoch = flowEpoch;
        polling = true;
        try {
            const data = await localAccountApi.pollQr();
            // cancel/start/logout/换账号期间旧二维码结果必须丢弃
            if (epoch !== flowEpoch || !qrActive.value) return;
            if (data?.message) qrMessage.value = data.message;
            if (data?.account) {
                applyIdentity({ loggedIn: true, nickname: data.account.nickname, userId: data.account.userId });
                qrActive.value = false;
                stopPolling();
                return;
            }
            if (isQrSuccessPayload(data)) {
                qrActive.value = false;
                stopPolling();
                await refreshStatus();
                return;
            }
            if (isQrExpiredCode(data?.code)) {
                qrActive.value = false;
                stopPolling();
            }
        } catch (e) {
            if (epoch !== flowEpoch) return;
            qrActive.value = false;
            stopPolling();
            qrMessage.value = e?.message || '二维码轮询失败';
            if (e?.status === 404) {
                available.value = false;
                statusError.value = PERSONAL_UNAVAILABLE_MESSAGE;
            }
        } finally {
            polling = false;
        }
    }

    function startPolling() {
        stopPolling();
        pollTimer = setInterval(pollQrOnce, 2000);
    }

    async function cancelQr() {
        const epoch = ++flowEpoch;
        invalidateLikeRequests();
        const hadQr = qrActive.value || polling;
        qrActive.value = false;
        stopPolling();
        qrImage.value = '';
        qrMessage.value = '';
        qrLoading.value = false;
        if (!hadQr) return;
        try {
            await localAccountApi.cancelQr();
        } catch (e) {
            // 取消失败不阻塞界面；后端会按会话超时清理
        }
        if (epoch !== flowEpoch) return;
    }

    async function logout() {
        // 先让所有在途 QR/status/like 响应失效
        const epoch = ++flowEpoch;
        invalidateLikeRequests();
        qrActive.value = false;
        stopPolling();
        qrImage.value = '';
        qrMessage.value = '';
        qrLoading.value = false;
        try {
            await localAccountApi.logout();
        } catch (e) {
            if (epoch !== flowEpoch) return { ok: false, stale: true };
            // 服务端仍保存登录态，本地绝不能显示“已退出”
            return {
                ok: false,
                message: e?.status === 404 ? PERSONAL_UNAVAILABLE_MESSAGE : (e?.message || '退出登录失败，请重试')
            };
        }
        if (epoch !== flowEpoch) return { ok: false, stale: true };
        applyIdentity({ loggedIn: false, nickname: '', userId: '' });
        statusError.value = '';
        return { ok: true };
    }

    function getLikeState(music) {
        if (!music) return EMPTY_LIKE;
        return likeStates.value[personalLikeKey(music)] || EMPTY_LIKE;
    }

    async function loadLike(music) {
        if (!loggedIn.value || !isPersonalLikeSupported(music)) return;
        const epoch = flowEpoch;
        const key = personalLikeKey(music);
        const current = likeStates.value[key];
        if (current?.loading) return;
        const token = (likeTokens.get(key) || 0) + 1;
        likeTokens.set(key, token);
        likeStates.value = {
            ...likeStates.value,
            [key]: { ...(current || EMPTY_LIKE), loading: true, error: '' }
        };
        try {
            const data = await localAccountApi.getLike(music.id);
            if (epoch !== flowEpoch || likeTokens.get(key) !== token) return;
            likeStates.value = {
                ...likeStates.value,
                [key]: { liked: !!data?.liked, loading: false, loaded: true, error: '' }
            };
        } catch (e) {
            if (epoch !== flowEpoch || likeTokens.get(key) !== token) return;
            likeStates.value = {
                ...likeStates.value,
                [key]: { ...(current || EMPTY_LIKE), loading: false, loaded: false, error: e?.message || '' }
            };
        }
    }

    async function toggleLike(music) {
        if (!loggedIn.value || !isPersonalLikeSupported(music)) {
            return { ok: false, message: '仅登录后的网易云歌曲支持个人收藏' };
        }
        const key = personalLikeKey(music);
        const state = likeStates.value[key] || EMPTY_LIKE;
        if (state.loading) return { ok: false, message: '正在处理，请稍候' };
        // 首次状态未知：必须先 GET 成功，绝不把未知当成“未收藏”直接写 true
        if (!state.loaded) {
            return { ok: false, message: '收藏状态未知，请先刷新后再试' };
        }

        const epoch = flowEpoch;
        const target = !state.liked;
        const token = (likeTokens.get(key) || 0) + 1;
        likeTokens.set(key, token);
        likeStates.value = {
            ...likeStates.value,
            [key]: { ...state, loading: true, error: '' }
        };

        try {
            const data = await localAccountApi.setLike(music.id, target);
            if (epoch !== flowEpoch || likeTokens.get(key) !== token) return { ok: false, stale: true };
            const liked = typeof data?.liked === 'boolean' ? data.liked : target;
            likeStates.value = {
                ...likeStates.value,
                [key]: { liked, loading: false, loaded: true, error: '' }
            };
            return { ok: true, liked };
        } catch (e) {
            if (epoch === flowEpoch && likeTokens.get(key) === token) {
                likeStates.value = {
                    ...likeStates.value,
                    [key]: { ...state, loading: false, loaded: true, error: e?.message || '' }
                };
            }
            return { ok: false, message: e?.message || '个人收藏失败' };
        }
    }

    onScopeDispose(() => {
        flowEpoch += 1;
        stopPolling();
        likeTokens.clear();
    });

    return {
        available,
        checked,
        loggedIn,
        nickname,
        userId,
        statusError,
        availabilityMessage,
        canUse,
        qrImage,
        qrMessage,
        qrActive,
        qrLoading,
        likeStates,
        refreshStatus,
        startQr,
        pollQrOnce,
        cancelQr,
        logout,
        getLikeState,
        loadLike,
        toggleLike
    };
});
