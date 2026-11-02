// src/utils/personal.js
//
// 个人网易云收藏的纯辅助函数（可 node:test 覆盖）。
export const PERSONAL_UNAVAILABLE_MESSAGE = '请从本机整合版打开或加入房间，使用个人网易云收藏';

export function isNumericMusicId(music) {
    return /^\d+$/.test(String(music?.id ?? ''));
}

export function isPersonalLikeSupported(music) {
    return music?.platform === 'netease' && isNumericMusicId(music);
}

export function personalLikeKey(music) {
    return `${music?.platform || ''}:${music?.id ?? ''}`;
}

/** 网易云扫码状态：800 过期 / 801 等待 / 802 已扫描 / 803 成功。 */
export function isQrExpiredCode(code) {
    return Number(code) === 800;
}

export function isQrSuccessPayload(data) {
    if (!data || typeof data !== 'object') return false;
    if (data.account && typeof data.account === 'object') return true;
    return Number(data.code) === 803;
}
