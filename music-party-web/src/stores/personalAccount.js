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
    // qrFailed: the QR flow ended with a terminal problem (expired / no
    // credential / rejected / save failed). The panel stays visible with an
    // explicit "refresh" action instead of silently disappearing.
    const qrFailed = ref(false);
    // qrNotice: a short success notice, including a same-account rescan.
    const qrNotice = ref('');

    const likeStates = ref({});

    let flowEpoch = 0;             // 账号/二维码/身份变化时代际递增
    let pollTimer = null;
    let polling = false;
    let pollFailures = 0;          // 连续网络失败次数，避免无限重试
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
        qrFailed.value = false;
        qrNotice.value = '';
        qrImage.value = '';
        pollFailures = 0;
        try {
            const data = await localAccountApi.startQr();
            if (epoch !== flowEpoch) return { ok: false, stale: true };
            qrImage.value = data?.image || '';
            qrMessage.value = data?.message || '请使用网易云音乐扫码';
            qrActive.value = !!qrImage.value;
            // A start without an image is a terminal failure (network/API
            // error) reported by the gateway; show it with a refresh action.
            qrFailed.value = !qrActive.value;
            if (qrActive.value) startPolling();
            return { ok: qrActive.value, message: qrMessage.value };
        } catch (e) {
            if (epoch !== flowEpoch) return { ok: false, stale: true };
            qrActive.value = false;
            qrFailed.value = true;
            stopPolling();
            qrMessage.value = e?.message || PERSONAL_UNAVAILABLE_MESSAGE;
            return { ok: false, message: qrMessage.value };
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
            const kind = data?.kind || '';
            if (data?.message) qrMessage.value = data.message;
            if (isQrSuccessPayload(data)) {
                const sameAccount = loggedIn.value
                    && userId.value
                    && data?.account
                    && String(data.account.userId ?? '') === userId.value;
                const nextNickname = data?.account?.nickname || '';
                qrActive.value = false;
                qrFailed.value = false;
                qrImage.value = '';
                qrMessage.value = '';
                pollFailures = 0;
                stopPolling();
                applyIdentity({ loggedIn: true, nickname: nextNickname, userId: data?.account?.userId });
                qrNotice.value = sameAccount
                    ? '登录成功：仍是同一网易云账号，凭证已刷新'
                    : (nextNickname ? `登录成功：已登录 ${nextNickname}` : '登录成功：个人账号已保存');
                return;
            }
            // A transient network problem keeps the QR and the polling loop;
            // the message already explains the retry. A run of failures is not
            // retried forever: after three attempts the flow ends with an
            // explicit refresh action.
            if (kind === 'network' && Number(data?.code) === 0) {
                pollFailures += 1;
                if (pollFailures >= 3) {
                    qrMessage.value = '网络或账号服务持续异常，请刷新二维码重试';
                    qrActive.value = false;
                    qrFailed.value = true;
                    qrImage.value = '';
                    stopPolling();
                }
                return;
            }
            pollFailures = 0;
            if (isQrExpiredCode(data?.code) || kind === 'no_credential' || kind === 'verify_failed'
                || kind === 'save_failed' || kind === 'bad_response' || kind === 'closed' || kind === 'stale') {
                if (!qrMessage.value) qrMessage.value = '二维码已失效，请刷新后重试';
                qrActive.value = false;
                qrFailed.value = true;
                qrImage.value = '';
                stopPolling();
            }
        } catch (e) {
            if (epoch !== flowEpoch) return;
            qrActive.value = false;
            qrFailed.value = true;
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
        // qrLoading covers the slow initial Create: closing the settings while
        // the first QR is still being prepared must still cancel it on the
        // backend, otherwise the late result would become a pending login.
        const hadQr = qrActive.value || polling || qrFailed.value || qrLoading.value;
        qrActive.value = false;
        qrFailed.value = false;
        qrNotice.value = '';
        pollFailures = 0;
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
        qrFailed.value = false;
        qrNotice.value = '';
        stopPolling();
        qrImage.value = '';
        qrMessage.value = '';
        qrLoading.value = false;
        pollFailures = 0;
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
        qrFailed,
        qrNotice,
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
