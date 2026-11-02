// src/utils/cover.js
//
// 封面同源代理地址：只接受平台 + 曲目 id，由服务端校验是否来自已知当前歌曲/队列。
// 不能传任意 URL；不支持代理的平台不生成地址。
const COVER_PROXY_PLATFORMS = new Set(['netease', 'bilibili']);

/**
 * @param {{platform?:string,id?:string}|null|undefined} music
 * @returns {string} 同源代理地址；不可用时返回空字符串
 */
export function getCoverProxyUrl(music) {
    if (!music || !music.platform || !music.id) return '';
    if (!COVER_PROXY_PLATFORMS.has(music.platform)) return '';
    return `/api/music/cover/${encodeURIComponent(music.platform)}/${encodeURIComponent(music.id)}`;
}
