import { STORAGE_KEYS } from '../constants/keys.js';
import { fetchJSONWithTimeout, isLoopbackOrigin } from './preferredNickname.js';

export const PREFERRED_VOLUME_PATH = '/__mp/profile/volume';
const DEFAULT_VOLUME = 0.5;

function parseVolume(value) {
    if (typeof value === 'string' && value.trim() !== '') value = Number(value);
    if (!Number.isFinite(value)) return null;
    return Math.round(Math.max(0, Math.min(1, value)) * 1000) / 1000;
}

function safeRead(storage, key) {
    try { return storage?.getItem(key); } catch { return null; }
}

function safeWrite(storage, state) {
    try {
        storage?.setItem(STORAGE_KEYS.VOLUME, String(state.volume));
        storage?.setItem(STORAGE_KEYS.LAST_VOLUME, String(state.lastVolume));
    } catch { /* Local storage may be unavailable in a browser. */ }
}

function browserStorage() {
    try { return globalThis.localStorage; } catch { return undefined; }
}

// One controller per room page. Local UI changes take priority over a slow startup read.
export function createPreferredVolume({
    storage = browserStorage(),
    fetchImpl = globalThis.fetch?.bind(globalThis),
    origin = globalThis.location?.origin,
    timeoutMs = 1200,
    debounceMs = 275,
    onChange = () => {}
} = {}) {
    const stored = parseVolume(safeRead(storage, STORAGE_KEYS.VOLUME));
    const volume = stored ?? DEFAULT_VOLUME;
    let state = { volume, lastVolume: volume > 0 ? volume :
        parseVolume(safeRead(storage, STORAGE_KEYS.LAST_VOLUME)) || DEFAULT_VOLUME };
    let changed = false;
    let supported;
    let pending;
    let timer;
    let writes = Promise.resolve();
    if (stored !== null) safeWrite(storage, state);

    function apply(next) {
        state = next;
        safeWrite(storage, state);
        onChange(state);
    }

    async function request(method, body) {
        try {
            const { response, data } = await fetchJSONWithTimeout(fetchImpl, PREFERRED_VOLUME_PATH, {
                method, credentials: 'same-origin', cache: 'no-store', redirect: 'error',
                headers: { Accept: 'application/json', ...(body && { 'Content-Type': 'application/json' }) },
                ...(body && { body: JSON.stringify(body), keepalive: true })
            }, timeoutMs);
            if (!response?.ok || typeof data?.hasVolume !== 'boolean') return null;
            if (data.hasVolume && (!Number.isFinite(data.volume) || data.volume < 0 || data.volume > 1)) return null;
            return data;
        } catch { return null; }
    }

    function flush() {
        clearTimeout(timer);
        timer = undefined;
        if (!supported || !pending) return writes;
        const snapshot = pending;
        pending = undefined;
        writes = writes.then(() => request('PUT', snapshot));
        return writes;
    }

    function setVolume(value) {
        const next = parseVolume(value);
        if (next === null) return;
        changed = true;
        apply({ volume: next, lastVolume: next || state.lastVolume });
        if (supported === false) return;
        pending = state;
        clearTimeout(timer);
        timer = setTimeout(flush, debounceMs);
    }

    async function initialize() {
        const shared = fetchImpl && isLoopbackOrigin(origin) ? await request('GET') : null;
        supported = shared !== null;
        if (!supported) {
            pending = undefined;
            clearTimeout(timer);
            timer = undefined;
            return;
        }
        if (changed) {
            if (timer === undefined) await flush();
        } else if (stored === null && shared.hasVolume) {
            const restored = parseVolume(shared.volume);
            apply({ volume: restored, lastVolume: restored || parseVolume(shared.lastVolume) || DEFAULT_VOLUME });
        } else if (stored !== null && !shared.hasVolume) {
            const snapshot = { ...state, onlyIfEmpty: true };
            writes = writes.then(() => request('PUT', snapshot));
            await writes;
        }
    }

    return {
        get volume() { return state.volume; },
        setVolume,
        toggleMute: () => setVolume(state.volume > 0 ? 0 : state.lastVolume),
        initialize,
        flush
    };
}
