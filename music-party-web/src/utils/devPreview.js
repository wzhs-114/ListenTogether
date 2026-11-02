// src/utils/devPreview.js
//
// 显式开发预览入口的判定逻辑。
// 生产构建里 import.meta.env.DEV === false，整个函数会退化为返回 null，
// 不会引入任何 fixtures 数据，也不影响默认真实页面。
export function getDevPreviewParams() {
    if (!import.meta.env.DEV) return null;
    if (typeof window === 'undefined') return null;
    const params = new URLSearchParams(window.location.search);
    // 必须显式带上 ?preview=fixtures 才启用，默认页面完全不受影响
    if (params.get('preview') !== 'fixtures') return null;
    return params;
}

export function isDevPreviewRequested() {
    return getDevPreviewParams() !== null;
}
