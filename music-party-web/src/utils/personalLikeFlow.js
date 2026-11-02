// src/utils/personalLikeFlow.js
//
// 个人网易云收藏点击流程（可单测的 handler seam）：
//   - 首次状态检查/refresh 完成后捕获 actor userId；
//   - 在 loadLike 异步完成后确认账号仍是同一已登录用户；
//   - 账号切换/退出时静默取消，绝不把本次点击落到新账号；
//   - music 对象由调用方在点击时捕获，整个流程只作用于该目标。
export async function performPersonalLikeFlow(music, deps) {
    const {
        account,
        refreshStatus,
        getLikeState,
        loadLike,
        toggleLike
    } = deps || {};

    if (!music) return { status: 'no-track' };
    if (!account) return { status: 'cancelled' };

    if (!account.checked) {
        await refreshStatus();
    }
    if (account.available === false) return { status: 'unavailable' };
    if (!account.loggedIn) return { status: 'not-logged-in' };

    // 第一次 refresh/状态检查结束后锁定本次点击的账号身份
    const actorUserId = account.userId;

    const initial = getLikeState(music);
    if (!initial.loaded && !initial.loading) {
        await loadLike(music);
    }

    // loadLike 期间账号可能切换/退出：静默取消，不把旧点击交给新账号
    if (!account.loggedIn || account.userId !== actorUserId) {
        return { status: 'cancelled' };
    }

    const state = getLikeState(music);
    if (state.loading) return { status: 'busy' };
    if (!state.loaded) return { status: 'unknown' };

    const result = await toggleLike(music);
    if (result?.stale) return { status: 'cancelled' };
    return { status: 'result', result };
}
