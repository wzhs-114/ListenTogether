// src/utils/coverLoader.js
//
// 封面图片加载 + decode（纯加载逻辑，可在 node:test 中用注入的 createImage 验证）。
//
// 关键约束：
//   - onload 之后必须 await img.decode()；decode reject 必须 reject 整个加载，
//     不能把 reject 当成功。否则缓存命中/半解码图片会进入「已就绪」路径，
//     取色画布拿到未解码图像，失败回退也不会触发。
//   - 单张图 8s 超时；CORS/404 走 onerror，由 useCoverPalette 回退同源代理。
//   - createImage 可注入，方便测试 decode 拒绝/加载失败/超时分支。

export const COVER_LOAD_TIMEOUT_MS = 8000;

/**
 * @param {string} url
 * @param {{ timeoutMs?: number, createImage?: () => any }} [options]
 * @returns {Promise<any>} resolve 时图片已完成 decode
 */
export function loadCoverImage(url, options = {}) {
    const timeoutMs = Number(options.timeoutMs) > 0
        ? Number(options.timeoutMs)
        : COVER_LOAD_TIMEOUT_MS;

    return new Promise((resolve, reject) => {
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

        const settle = (error) => {
            if (settled) return;
            settled = true;
            if (timer) {
                clearTimeout(timer);
                timer = null;
            }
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
