// src/composables/useCoverPalette.js
//
// 从封面图提取“低饱和主色”，用于 CenterConsole 的背景氛围光。
//
// 取色策略（对应固定接口契约）：
//   1. 优先正常封面图取色（同源 / 带 CORS / data URI）
//   2. 失败时尝试同源封面代理 /api/music/cover/...（失败即可）
//   3. 都失败 → palette=null，调用方回退主题默认色
//
// 约束：
//   - 只按封面 URL 缓存，LRU 上限 64 条，避免随歌曲数量无限增长
//   - 单张图片加载超时 8s，避免 pending 永远悬挂
//   - 异步结果带请求序号，快速切歌时旧结果不会污染新封面
import { ref, watch } from 'vue';

const MAX_CACHE_ENTRIES = 64;
const LOAD_TIMEOUT_MS = 8000;
const cache = new Map(); // url -> { r, g, b } | null，插入顺序即 LRU 顺序

function cacheGet(url) {
    if (!cache.has(url)) return undefined;
    const value = cache.get(url);
    cache.delete(url);
    cache.set(url, value);
    return value;
}

function cacheSet(url, value) {
    if (cache.has(url)) cache.delete(url);
    cache.set(url, value);
    while (cache.size > MAX_CACHE_ENTRIES) {
        const oldest = cache.keys().next().value;
        cache.delete(oldest);
    }
}

function rgbToHsl(r, g, b) {
    r /= 255; g /= 255; b /= 255;
    const max = Math.max(r, g, b);
    const min = Math.min(r, g, b);
    let h = 0;
    let s = 0;
    const l = (max + min) / 2;
    if (max !== min) {
        const d = max - min;
        s = l > 0.5 ? d / (2 - max - min) : d / (max + min);
        switch (max) {
            case r: h = (g - b) / d + (g < b ? 6 : 0); break;
            case g: h = (b - r) / d + 2; break;
            default: h = (r - g) / d + 4;
        }
        h /= 6;
    }
    return { h, s, l };
}

function hslToRgb(h, s, l) {
    let r, g, b;
    if (s === 0) {
        r = g = b = l;
    } else {
        const hue2rgb = (p, q, t) => {
            if (t < 0) t += 1;
            if (t > 1) t -= 1;
            if (t < 1 / 6) return p + (q - p) * 6 * t;
            if (t < 1 / 2) return q;
            if (t < 2 / 3) return p + (q - p) * (2 / 3 - t) * 6;
            return p;
        };
        const q = l < 0.5 ? l * (1 + s) : l + s - l * s;
        const p = 2 * l - q;
        r = hue2rgb(p, q, h + 1 / 3);
        g = hue2rgb(p, q, h);
        b = hue2rgb(p, q, h - 1 / 3);
    }
    return {
        r: Math.round(r * 255),
        g: Math.round(g * 255),
        b: Math.round(b * 255)
    };
}

/**
 * 压低饱和度并限制明度，得到适合大面积背景的柔和主色。
 * 不做“霓虹”效果：饱和度上限 0.4，明度限制在 0.3~0.62。
 */
function toMutedColor(r, g, b) {
    const { h, s, l } = rgbToHsl(r, g, b);
    return hslToRgb(h, Math.min(s, 0.4), Math.min(0.62, Math.max(0.3, l)));
}

function loadImage(src) {
    return new Promise((resolve, reject) => {
        const img = new Image();
        let settled = false;
        const timer = setTimeout(() => {
            if (settled) return;
            settled = true;
            img.src = '';
            reject(new Error('cover image load timeout'));
        }, LOAD_TIMEOUT_MS);

        // CORS 失败时不要卡住页面：加载失败/取色失败都走主题回退色
        img.crossOrigin = 'anonymous';
        img.decoding = 'async';
        img.onload = () => {
            if (settled) return;
            settled = true;
            clearTimeout(timer);
            resolve(img);
        };
        img.onerror = () => {
            if (settled) return;
            settled = true;
            clearTimeout(timer);
            reject(new Error('cover image load failed'));
        };
        img.src = src;
    });
}

async function extractColor(src) {
    const cached = cacheGet(src);
    if (cached !== undefined) return cached;

    let result = null;
    try {
        const img = await loadImage(src);
        const size = 32;
        const canvas = document.createElement('canvas');
        canvas.width = size;
        canvas.height = size;
        const ctx = canvas.getContext('2d', { willReadFrequently: true });
        if (!ctx) throw new Error('canvas unavailable');
        ctx.drawImage(img, 0, 0, size, size);
        const { data } = ctx.getImageData(0, 0, size, size);

        let r = 0, g = 0, b = 0, count = 0;
        for (let i = 0; i < data.length; i += 4) {
            if (data[i + 3] < 128) continue;
            r += data[i];
            g += data[i + 1];
            b += data[i + 2];
            count++;
        }
        if (!count) throw new Error('empty image');
        result = toMutedColor(r / count, g / count, b / count);
    } catch (e) {
        // 跨域图片会被 canvas 标记为 tainted：失败后用代理图再试一次，仍失败则回退主题色
        result = null;
    }

    cacheSet(src, result);
    return result;
}

/**
 * @param {import('vue').Ref<string>|import('vue').ComputedRef<string>} primarySource 正常封面 URL
 * @param {import('vue').Ref<string>|import('vue').ComputedRef<string>} fallbackSource 同源代理 URL
 * @returns {{ palette: import('vue').Ref<{r:number,g:number,b:number}|null>, status: import('vue').Ref<string> }}
 *          status: idle | loading | ok | failed
 */
export function useCoverPalette(primarySource, fallbackSource) {
    const palette = ref(null);
    const status = ref('idle');
    let requestId = 0;

    watch([primarySource, fallbackSource], async ([primary, fallback]) => {
        const currentId = ++requestId;
        palette.value = null;

        if (!primary && !fallback) {
            status.value = 'idle';
            return;
        }
        status.value = 'loading';

        let color = primary ? await extractColor(primary) : null;
        if (currentId !== requestId) return;

        if (!color && fallback && fallback !== primary) {
            color = await extractColor(fallback);
            if (currentId !== requestId) return;
        }

        palette.value = color;
        status.value = color ? 'ok' : 'failed';
    }, { immediate: true });

    return { palette, status };
}
