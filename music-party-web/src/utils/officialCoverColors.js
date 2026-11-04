// src/utils/officialCoverColors.js
//
// 网易云封面「官方分区颜色」响应头的严格解析与缓存（纯数据，无 DOM/Vue 依赖）。
//
// 后端同源封面代理 GET /api/music/cover/{platform}/{id} 会在响应头
// `X-MP-Cover-Colors` 返回已校验、规范化的：
//   V:0.3|M:RRGGBB;RRGGBB|T:...|B:...|L:...|R:...
// 分号前为客户端解析的 domain 色，分号后为 custom 色；只接受 V0.3、M/T/B/L/R
// 五组完整六位十六进制。任何缺失/重复/未知键/坏值都返回 null，调用方保留自制
// 场景回退，不能因为 header 不可用而影响封面显示。
//
// 这里只做格式校验、只读深拷贝与「有限并发 + LRU」请求包装；不解释颜色语义、
// 不做取色/调色，也不消费官方颜色——沉浸派生由后续调用方决定。

/** 同源封面代理固定返回的颜色头名称（与后端一致）。 */
export const OFFICIAL_COLORS_HEADER = 'X-MP-Cover-Colors';

/** 唯一接受的版本。 */
export const OFFICIAL_COLORS_VERSION = '0.3';

/** 头部最大长度（与后端校验一致）。 */
export const OFFICIAL_COLORS_MAX_LENGTH = 512;

/** 只允许同源的网易云封面代理地址；不接受任意 URL、B 站或其他平台。 */
const OFFICIAL_COLORS_URL_PATTERN = /^\/api\/music\/cover\/netease\/([A-Za-z0-9_-]+)$/;

const COLOR_KEYS = [
    ['M', 'dominant'],
    ['T', 'top'],
    ['B', 'bottom'],
    ['L', 'left'],
    ['R', 'right']
];
const HEX6 = /^[0-9a-fA-F]{6}$/;

function hasControlOrWhitespace(value) {
    for (let i = 0; i < value.length; i += 1) {
        const code = value.charCodeAt(i);
        if (code < 0x20 || code === 0x7f || /\s/.test(value[i])) return true;
    }
    return false;
}

function hexToRgb(hex) {
    return {
        r: parseInt(hex.slice(0, 2), 16),
        g: parseInt(hex.slice(2, 4), 16),
        b: parseInt(hex.slice(4, 6), 16)
    };
}

function deepFreeze(colors) {
    for (const [, part] of COLOR_KEYS) {
        Object.freeze(colors[part].domain);
        Object.freeze(colors[part].custom);
        Object.freeze(colors[part]);
    }
    return Object.freeze(colors);
}

/**
 * 严格解析封面颜色头。
 * @param {unknown} raw 响应头原文
 * @returns {null|{version:string, dominant:{domain:object,custom:object}, top:object, bottom:object, left:object, right:object}}
 */
export function parseOfficialCoverColors(raw) {
    if (typeof raw !== 'string') return null;
    if (raw.length === 0 || raw.length > OFFICIAL_COLORS_MAX_LENGTH) return null;
    if (hasControlOrWhitespace(raw)) return null;
    if (raw.startsWith(' ') || raw.endsWith(' ')) return null;

    const segments = raw.split('|');
    if (segments.length !== 6) return null;

    const parts = new Map();
    for (const segment of segments) {
        const separator = segment.indexOf(':');
        if (separator <= 0 || separator !== segment.lastIndexOf(':') || separator === segment.length - 1) {
            return null;
        }
        const key = segment.slice(0, separator).toUpperCase();
        if (key !== 'V' && !COLOR_KEYS.some(([k]) => k === key)) return null;
        if (parts.has(key)) return null;
        parts.set(key, segment.slice(separator + 1));
    }
    if (!parts.has('V') || parts.get('V') !== OFFICIAL_COLORS_VERSION) return null;

    const colors = { version: OFFICIAL_COLORS_VERSION };
    for (const [key, name] of COLOR_KEYS) {
        if (!parts.has(key)) return null;
        const pair = parts.get(key).split(';');
        if (pair.length !== 2) return null;
        if (!HEX6.test(pair[0]) || !HEX6.test(pair[1])) return null;
        colors[name] = { domain: hexToRgb(pair[0]), custom: hexToRgb(pair[1]) };
    }
    return deepFreeze(colors);
}

/** 深拷贝为新的只读对象；用于 scene metadata，避免调用方与缓存共享可变引用。 */
export function cloneOfficialColors(colors) {
    if (!colors) return null;
    const copy = { version: colors.version };
    for (const [, name] of COLOR_KEYS) {
        copy[name] = {
            domain: { ...colors[name].domain },
            custom: { ...colors[name].custom }
        };
    }
    return deepFreeze(copy);
}

/** 是否为本前端唯一允许读取官方颜色的同源封面代理地址（仅网易云）。 */
export function isOfficialCoverColorsUrl(url) {
    if (typeof url !== 'string') return false;
    const match = OFFICIAL_COLORS_URL_PATTERN.exec(url.trim());
    return !!match && match[1].length > 0;
}

/**
 * 创建官方颜色加载器：LRU<=limit、同 URL 并发去重、超时/失败永不 reject。
 * fetchImpl 在请求时解析，便于测试注入；默认使用全局 fetch。
 *
 * @param {{ fetchImpl?: Function, timeoutMs?: number, limit?: number }} [options]
 */
export function createOfficialCoverColorsLoader(options = {}) {
    const limit = Math.max(1, Math.floor(Number(options.limit) || 64));
    const timeoutMs = Number(options.timeoutMs) > 0 ? Number(options.timeoutMs) : 6000;
    const cache = new Map();
    const inflight = new Map();

    function getCached(url) {
        if (!cache.has(url)) return null;
        const value = cache.get(url);
        cache.delete(url);
        cache.set(url, value);
        return value;
    }

    function remember(url, colors) {
        if (cache.has(url)) cache.delete(url);
        cache.set(url, colors);
        while (cache.size > limit) {
            const oldest = cache.keys().next().value;
            cache.delete(oldest);
        }
    }

    function resolveFetch() {
        if (typeof options.fetchImpl === 'function') return options.fetchImpl;
        return typeof fetch === 'function' ? fetch : null;
    }

    async function request(url) {
        if (!isOfficialCoverColorsUrl(url)) return null;
        const cached = getCached(url);
        if (cached) return cached;
        const running = inflight.get(url);
        if (running) return running;

        const task = (async () => {
            const fetchImpl = resolveFetch();
            if (!fetchImpl) return null;
            let controller = null;
            let timer = null;
            let response = null;
            try {
                // Refresh images cached before this header was introduced; image display
                // remains independent, and the parsed metadata has its own bounded LRU.
                const init = { method: 'GET', credentials: 'same-origin', cache: 'reload' };
                const timeoutPromise = new Promise((resolve, reject) => {
                    timer = setTimeout(() => {
                        try {
                            if (controller) controller.abort();
                        } catch (error) { /* ignore */ }
                        reject(new Error('cover colors timeout'));
                    }, timeoutMs);
                });
                if (typeof AbortController !== 'undefined') {
                    controller = new AbortController();
                    init.signal = controller.signal;
                }
                // 即使 fetch 实现忽略 AbortSignal，超时也保证按 null 收敛，绝不悬挂。
                response = await Promise.race([fetchImpl(url, init), timeoutPromise]);
                if (!response || !response.ok) return null;
                const raw = response.headers && typeof response.headers.get === 'function'
                    ? response.headers.get(OFFICIAL_COLORS_HEADER)
                    : null;
                const colors = parseOfficialCoverColors(raw);
                if (colors) remember(url, colors);
                return colors;
            } catch (error) {
                // 无 header、超时、网络错误或坏头都只是没有官方颜色，绝不 reject
                return null;
            } finally {
                // 只读了 header，不再需要图片 body：取消本次独立请求的剩余下载，
                // 不影响 <img> 自己的封面请求；mock 无 body 或 cancel 失败都安全跳过。
                try {
                    if (response && response.body && typeof response.body.cancel === 'function') {
                        const canceled = response.body.cancel();
                        if (canceled && typeof canceled.catch === 'function') canceled.catch(() => {});
                    }
                } catch (error) { /* ignore */ }
                if (timer) clearTimeout(timer);
                inflight.delete(url);
            }
        })();
        inflight.set(url, task);
        return task;
    }

    return {
        request,
        get: getCached,
        get size() {
            return cache.size;
        },
        clear() {
            cache.clear();
        }
    };
}
