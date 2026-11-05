// src/utils/coverLoader.js
//
// 封面图片加载 + decode（纯加载逻辑，可在 node:test 中用注入的 createImage 验证）。
//
// 关键约束：
//   - onload 之后必须 await img.decode()；decode reject 必须 reject 整个加载，
//     不能把 reject 当成功。否则缓存命中/半解码图片会进入「已就绪」路径，
//     取色画布拿到未解码图像，失败回退也不会触发。
//   - 单张图 8s 超时；CORS/404 走 onerror，由 useCoverPalette 回退同源代理。
//   - 可选 AbortSignal：切歌/手动刷新/卸载时立即中止本次请求并清理定时器与
//     onload/onerror，避免旧请求继续占用或迟到回调。
//   - createImage 可注入，方便测试 decode 拒绝/加载失败/超时/中止分支。

export const COVER_LOAD_TIMEOUT_MS = 8000;

/**
 * 页面会话前缀（时间 + 随机）+ 单调序号：刷新 nonce 在整页生命周期内唯一，
 * 且 reload 之后也不会复用上一次页面请求过的 URL（浏览器 HTTP 缓存可能保留
 * 6h）。只用于本项目同源封面代理 URL，长度有界。
 */
const REFRESH_SESSION_PREFIX = `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 10)}`;
let coverRefreshNonceSeq = 0;

export function nextCoverRefreshNonce() {
    coverRefreshNonceSeq += 1;
    return `${REFRESH_SESSION_PREFIX}-${coverRefreshNonceSeq.toString(36)}`;
}

function abortError() {
    const error = new Error('cover image aborted');
    error.name = 'AbortError';
    return error;
}

/**
 * @param {string} url
 * @param {{ timeoutMs?: number, createImage?: () => any, signal?: AbortSignal }} [options]
 * @returns {Promise<any>} resolve 时图片已完成 decode
 */
export function loadCoverImage(url, options = {}) {
    const timeoutMs = Number(options.timeoutMs) > 0
        ? Number(options.timeoutMs)
        : COVER_LOAD_TIMEOUT_MS;
    const signal = options.signal;

    return new Promise((resolve, reject) => {
        if (signal && signal.aborted) {
            reject(abortError());
            return;
        }

        let img;
        try {
            img = options.createImage
                ? options.createImage()
                : (typeof Image !== 'undefined' ? new Image() : null);
        } catch (error) {
            reject(error);
            return;
        }
        if (!img) {
            reject(new Error('Image unavailable'));
            return;
        }

        let settled = false;
        let timer = null;
        let onAbort = null;

        const cleanup = () => {
            if (timer) {
                clearTimeout(timer);
                timer = null;
            }
            if (signal && onAbort) {
                signal.removeEventListener('abort', onAbort);
                onAbort = null;
            }
            try {
                img.onload = null;
                img.onerror = null;
            } catch (error) {
                // 注入的假 Image 可能不允许写回调，忽略
            }
        };

        const settle = (error) => {
            if (settled) return;
            settled = true;
            cleanup();
            if (error) reject(error);
            else resolve(img);
        };

        timer = setTimeout(() => {
            try {
                img.src = '';
            } catch (error) {
                // 忽略中止失败：超时本身仍按失败处理
            }
            settle(new Error('cover image timeout'));
        }, timeoutMs);

        img.crossOrigin = 'anonymous';
        img.decoding = 'async';

        if (signal) {
            onAbort = () => {
                try {
                    img.src = '';
                } catch (error) {
                    // 中止失败仍按中止处理
                }
                settle(abortError());
            };
            signal.addEventListener('abort', onAbort, { once: true });
        }

        img.onload = () => {
            if (settled) return;
            if (typeof img.decode !== 'function') {
                settle(null);
                return;
            }
            let decoded;
            try {
                decoded = img.decode();
            } catch (error) {
                settle(error);
                return;
            }
            // decode 失败 = 本次加载失败，交给上层回退代理/主题默认场景
            Promise.resolve(decoded).then(
                () => settle(null),
                (error) => settle(error || new Error('cover image decode failed'))
            );
        };
        img.onerror = () => settle(new Error('cover image load failed'));
        img.src = url;
    });
}
