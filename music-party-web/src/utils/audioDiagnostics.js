// src/utils/audioDiagnostics.js
//
// 本机、脱敏、跨重开保留的播放诊断环。只保存有限的结构化字段；
// 不保存完整 URL、query、Cookie/token/账号、房间密码、原始异常对象或 message。
// 存储失败不能影响播放：所有 localStorage 访问都吞掉异常并退回内存环。

export const AUDIO_DIAGNOSTICS_KEY = 'mp.audioDiagnostics.v1';
export const AUDIO_DIAGNOSTICS_MAX_ENTRIES = 100;

const SAFE_ERROR_NAMES = new Set([
    'AbortError',
    'NotAllowedError',
    'NotSupportedError',
    'SecurityError',
    'NetworkError',
    'DecodeError',
    'UnknownError'
]);

const MEDIA_ERROR_NAMES = Object.freeze({
    1: 'MediaErrorAborted',
    2: 'MediaErrorNetwork',
    3: 'MediaErrorDecode',
    4: 'MediaErrorSrcNotSupported'
});

function safeString(value, maxLength = 40) {
    if (typeof value !== 'string') return '';
    return value.replace(/[\u0000-\u001f\u007f]/g, '').trim().slice(0, maxLength);
}

function finiteNumber(value) {
    const number = Number(value);
    return Number.isFinite(number) ? number : null;
}

function clampInt(value, min, max) {
    const number = finiteNumber(value);
    if (number === null) return null;
    return Math.min(max, Math.max(min, Math.round(number)));
}

/**
 * 只接受标准、短的错误名或 MediaError 数字码，绝不读取 error.message/stack。
 */
export function sanitizePlaybackError(errorLike) {
    if (!errorLike) return '';
    if (typeof errorLike === 'string') {
        const name = safeString(errorLike, 40);
        return SAFE_ERROR_NAMES.has(name) ? name : 'UnknownError';
    }
    if (typeof errorLike !== 'object') return 'UnknownError';

    const name = safeString(errorLike.name, 40);
    if (SAFE_ERROR_NAMES.has(name)) return name;
    if (/^MediaError(Aborted|Network|Decode|SrcNotSupported)$/.test(name)) return name;

    const code = clampInt(errorLike.code, 0, 4);
    if (code && MEDIA_ERROR_NAMES[code]) return MEDIA_ERROR_NAMES[code];
    return 'UnknownError';
}

/**
 * 把任意输入压成白名单字段。extra 字段不会被保留。
 */
export function normalizeDiagnosticEntry(entry, fallbackNow = Date.now()) {
    if (!entry || typeof entry !== 'object') return null;
    const t = finiteNumber(entry.t);
    const elapsedMs = finiteNumber(entry.elapsedMs);
    const actualMs = finiteNumber(entry.actualMs);
    const targetMs = finiteNumber(entry.targetMs);
    const paused = typeof entry.paused === 'boolean' ? entry.paused : null;
    const readyState = clampInt(entry.readyState, 0, 4);
    const networkState = clampInt(entry.networkState, 0, 3);
    const attempt = clampInt(entry.attempt, 0, 999);
    const event = safeString(entry.event, 40) || 'unknown';
    const stage = safeString(entry.stage, 40);

    return {
        t: t === null ? fallbackNow : Math.max(0, Math.round(t)),
        event,
        stage,
        elapsedMs: elapsedMs === null ? null : Math.max(0, Math.round(elapsedMs)),
        readyState,
        networkState,
        paused,
        actualMs: actualMs === null ? null : Math.max(0, Math.round(actualMs)),
        targetMs: targetMs === null ? null : Math.max(0, Math.round(targetMs)),
        hidden: typeof entry.hidden === 'boolean' ? entry.hidden : null,
        bufferedAheadMs: clampInt(entry.bufferedAheadMs, 0, 86400000),
        rateMilli: clampInt(entry.rateMilli, -16000, 16000),
        tickGapMs: clampInt(entry.tickGapMs, 0, 86400000),
        error: sanitizePlaybackError(entry.error),
        attempt: attempt === null ? 0 : attempt
    };
}

function defaultStorage() {
    try {
        if (typeof globalThis !== 'undefined' && globalThis.localStorage) {
            return globalThis.localStorage;
        }
    } catch (error) {
        // 隐私模式/禁用存储：只用内存。
    }
    return null;
}

export function createAudioDiagnostics(options = {}) {
    const storage = options.storage === undefined ? defaultStorage() : options.storage;
    const storageKey = options.key || AUDIO_DIAGNOSTICS_KEY;
    const requestedMax = Number(options.maxEntries);
    const maxEntries = Number.isFinite(requestedMax)
        ? Math.min(AUDIO_DIAGNOSTICS_MAX_ENTRIES, Math.max(1, Math.floor(requestedMax)))
        : AUDIO_DIAGNOSTICS_MAX_ENTRIES;
    const now = typeof options.now === 'function' ? options.now : Date.now;
    let entries = [];

    try {
        const raw = storage && typeof storage.getItem === 'function' ? storage.getItem(storageKey) : null;
        if (raw) {
            const parsed = JSON.parse(raw);
            if (Array.isArray(parsed)) {
                entries = parsed
                    .map((item) => normalizeDiagnosticEntry(item, now()))
                    .filter(Boolean)
                    .slice(-maxEntries);
            }
        }
    } catch (error) {
        entries = [];
    }

    const persist = () => {
        try {
            if (storage && typeof storage.setItem === 'function') {
                storage.setItem(storageKey, JSON.stringify(entries));
            }
        } catch (error) {
            // 配额/权限/隐私模式：保留内存环，不影响播放。
        }
    };

    const record = (entry) => {
        const normalized = normalizeDiagnosticEntry(entry, now());
        if (!normalized) return null;
        entries.push(normalized);
        if (entries.length > maxEntries) entries = entries.slice(-maxEntries);
        persist();
        return { ...normalized };
    };

    const snapshot = () => entries.map((entry) => ({ ...entry }));

    const clear = () => {
        entries = [];
        try {
            if (storage && typeof storage.removeItem === 'function') storage.removeItem(storageKey);
        } catch (error) {
            // 忽略存储异常。
        }
    };

    const formatForClipboard = () => {
        return JSON.stringify({
            version: 1,
            capturedAt: new Date(now()).toISOString(),
            entries: snapshot()
        }, null, 2);
    };

    return {
        maxEntries,
        record,
        snapshot,
        clear,
        formatForClipboard
    };
}

// 浏览器里多个组件/多次挂载共享同一个持久化环；Node 测试可注入独立实例。
export const audioDiagnostics = createAudioDiagnostics();

export async function copyPlaybackDiagnostics() {
    const text = audioDiagnostics.formatForClipboard();
    try {
        if (navigator.clipboard?.writeText) {
            await navigator.clipboard.writeText(text);
            return true;
        }
    } catch { /* 隔离的本地 WebView 可以继续尝试旧路径。 */ }
    const field = document.createElement('textarea');
    field.value = text;
    field.readOnly = true;
    field.style.cssText = 'position:fixed;opacity:0;pointer-events:none';
    try {
        document.body.appendChild(field);
        field.select();
        return document.execCommand('copy');
    } catch {
        return false;
    } finally {
        field.remove();
    }
}
