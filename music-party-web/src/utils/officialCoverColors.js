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
//
// 手动刷新（refresh: true）只对「单个规范 URL」失效缓存/在途，并给网络请求追加
// 本项目内部 nonce（`__mp_refresh`）以绕开浏览器缓存；缓存键、并发键与迟到护栏
// 仍使用规范 URL，nonce 永远不会被当成合法规范 URL 接受。

import { nextCoverRefreshNonce } from './coverLoader.js';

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
    // 每 URL 的「最新尝试」身份令牌：只有最新尝试能写缓存，迟到旧响应被拒绝。
    // 令牌在任务完成时移除，数量只与并发在途相关，不会随刷新次数无限增长。
    const latestTasks = new Map();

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

    /** 仅内部使用：规范 URL 通过校验后才追加刷新 nonce，不改缓存键。 */
    function withRefreshNonce(url) {
        const separator = url.includes('?') ? '&' : '?';
        return `${url}${separator}__mp_refresh=${nextCoverRefreshNonce()}`;
    }

    /**
     * @param {string} url 规范同源网易云封面代理地址
     * @param {{ refresh?: boolean, signal?: AbortSignal }} [requestOptions]
     */
    async function request(url, requestOptions = {}) {
        if (!isOfficialCoverColorsUrl(url)) return null;
        const refresh = !!requestOptions.refresh;
        const signal = requestOptions.signal;

        if (!refresh) {
            const cached = getCached(url);
            if (cached) return cached;
            const running = inflight.get(url);
            if (running) return running;
        } else {
            // 只失效这一个 URL 的缓存；不清空其它曲目的 LRU。
            cache.delete(url);
        }

        let externalAbortHandler = null;
        let abortReject = null;
        // 身份令牌在任务创建前生成，避免同步异常路径引用未赋值的 task。
        const token = {};

        const task = (async () => {
            const fetchImpl = resolveFetch();
            if (!fetchImpl) return null;
            let controller = null;
            let timer = null;
            let response = null;
            try {
                if (signal && signal.aborted) return null;
                const init = { method: 'GET', credentials: 'same-origin', cache: 'reload' };
                if (typeof AbortController !== 'undefined') {
                    controller = new AbortController();
                    init.signal = controller.signal;
                }
                let abortPromise = null;
                if (signal) {
                    abortPromise = new Promise((resolve, reject) => { abortReject = reject; });
                    // 即使调用方不 await 也不会产生未处理拒绝。
                    abortPromise.catch(() => {});
                    externalAbortHandler = () => {
                        try {
                            if (controller) controller.abort();
                        } catch (error) { /* ignore */ }
                        if (abortReject) abortReject(new Error('cover colors aborted'));
                    };
                    signal.addEventListener('abort', externalAbortHandler, { once: true });
                }
                const timeoutPromise = new Promise((resolve, reject) => {
                    timer = setTimeout(() => {
                        try {
                            if (controller) controller.abort();
                        } catch (error) { /* ignore */ }
                        reject(new Error('cover colors timeout'));
                    }, timeoutMs);
                });
                const pending = [fetchImpl(refresh ? withRefreshNonce(url) : url, init), timeoutPromise];
                if (abortPromise) pending.push(abortPromise);
                // 即使 fetch 实现忽略 AbortSignal，超时/中止也保证按 null 收敛，绝不悬挂。
                response = await Promise.race(pending);
                if (!response || !response.ok) return null;
                const raw = response.headers && typeof response.headers.get === 'function'
                    ? response.headers.get(OFFICIAL_COLORS_HEADER)
                    : null;
                const colors = parseOfficialCoverColors(raw);
                // 迟到护栏：只有最新尝试可以写缓存，旧响应返回给调用方但不得污染。
                if (colors && latestTasks.get(url) === token) remember(url, colors);
                return colors;
            } catch (error) {
                // 无 header、超时、网络错误、中止或坏头都只是没有官方颜色，绝不 reject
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
                if (signal && externalAbortHandler) {
                    signal.removeEventListener('abort', externalAbortHandler);
                    externalAbortHandler = null;
                }
            }
        })();
        latestTasks.set(url, token);
        inflight.set(url, task);
        // 只清理自己这一代：旧任务完成时不能删掉刷新后的新在途/新令牌。
        const cleanup = () => {
            if (inflight.get(url) === task) inflight.delete(url);
            if (latestTasks.get(url) === token) latestTasks.delete(url);
        };
        task.then(cleanup, cleanup);
        return task;
    }

    return {
        request,
        get: getCached,
        get size() {
            return cache.size;
        },
        /** 诊断/测试：尚未完成清理的在途令牌数量（有界，随并发回落）。 */
        get pending() {
            return latestTasks.size;
        },
        clear() {
            cache.clear();
        }
    };
}
