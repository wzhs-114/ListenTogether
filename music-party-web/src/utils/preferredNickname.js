// Shared preferred player nickname bridge (integrated launcher only).
//
// A room's confirmed display name stays in that room's localStorage
// (STORAGE_KEYS.USERNAME) because every room is served from its own loopback
// origin. The preferred name is remembered once per computer by the trusted
// gateway at /__mp/profile/nickname. A plain browser is never asked to contact
// a local API and keeps its current behavior.

import { STORAGE_KEYS } from '../constants/keys.js';

export const PREFERRED_NICKNAME_PATH = '/__mp/profile/nickname';
export const MAX_NICKNAME_UNITS = 20;
export const DEFAULT_NICKNAME_TIMEOUT_MS = 1500;

// Java String.trim()/substring() operate on UTF-16 code units. JS string
// slicing matches those units, including the room server's 20-unit cap.
const CONTROL_CHARACTERS = /[\u0000-\u001F\u007F-\u009F]/;

/** The gateway listens on loopback only; any other origin is a plain page. */
export function isLoopbackOrigin(origin) {
    if (typeof origin !== 'string' || origin === '') return false;
    try {
        const parsed = new URL(origin);
        if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return false;
        return parsed.hostname === '127.0.0.1'
            || parsed.hostname === 'localhost'
            || parsed.hostname === '[::1]'
            || parsed.hostname === '::1';
    } catch (e) {
        return false;
    }
}

/** Trim and cap exactly like the room server; reject unusable shared names. */
export function normalizeNicknameForServer(raw) {
    if (typeof raw !== 'string') return '';
    const trimmed = raw.trim();
    if (!trimmed || CONTROL_CHARACTERS.test(trimmed)) return '';
    const capped = trimmed.slice(0, MAX_NICKNAME_UNITS);
    if (!capped || CONTROL_CHARACTERS.test(capped)) return '';
    const lower = capped.toLowerCase();
    if (lower.startsWith('guest') || capped.startsWith('游客')) return '';
    return capped;
}

/**
 * Only an explicit successful rename may update the shared preference.
 * The room server pushes /user/queue/me after a successful rename; that push
 * must be non-guest and must match the requested name. A connection-time
 * deduplication suffix (for example Alice_1) never matches and never overwrites.
 */
export function confirmedRenameNickname(requestedName, serverName, serverIsGuest) {
    if (serverIsGuest !== false) return '';
    const requested = normalizeNicknameForServer(requestedName);
    if (!requested || typeof serverName !== 'string') return '';
    // Compare against the server's actual confirmed value. Re-normalizing here
    // would cap a 21+ unit server name at 20 and could mistake "Alice_1" for a
    // successful rename to "Alice"; the room server already trims/truncates.
    if (serverName !== requested) return '';
    return serverName;
}

function currentOrigin() {
    if (typeof window !== 'undefined' && window.location) {
        return window.location.origin || '';
    }
    return '';
}

function defaultFetch() {
    return typeof fetch === 'function' ? fetch : null;
}

export async function fetchJSONWithTimeout(fetchImpl, url, init, timeoutMs) {
    const controller = typeof AbortController !== 'undefined' ? new AbortController() : null;
    let timer = null;
    let timedOut = false;
    const timeout = new Promise((resolve, reject) => {
        timer = setTimeout(() => {
            timedOut = true;
            if (controller) controller.abort();
            reject(new Error('local profile request timed out'));
        }, Math.max(1, timeoutMs));
    });
    try {
        const response = await Promise.race([
            fetchImpl(url, controller ? { ...init, signal: controller.signal } : init),
            timeout
        ]);
        let data = null;
        if (response && typeof response.json === 'function') {
            try {
                // Reading the body shares the same timer/abort budget as the
                // request. Headers arriving is not enough: a body that never
                // completes must not block room connect or the write queue.
                data = await Promise.race([response.json(), timeout]);
            } catch (e) {
                if (timedOut) throw e;
                data = null;
            }
        }
        return { response, data };
    } finally {
        if (timer !== null) clearTimeout(timer);
    }
}

/**
 * Read the shared preferred nickname. Never throws and never sends a request
 * from a non-loopback page, so an ordinary browser room is unaffected.
 * @returns {Promise<{ok: boolean, nickname: string}>}
 */
export async function getPreferredNickname(options = {}) {
    const {
        fetchImpl = defaultFetch(),
        origin = currentOrigin(),
        timeoutMs = DEFAULT_NICKNAME_TIMEOUT_MS
    } = options;
    if (!fetchImpl || !isLoopbackOrigin(origin)) {
        return { ok: false, nickname: '' };
    }
    try {
        const { response, data } = await fetchJSONWithTimeout(fetchImpl, PREFERRED_NICKNAME_PATH, {
            method: 'GET',
            credentials: 'same-origin',
            cache: 'no-store',
            headers: { Accept: 'application/json' }
        }, timeoutMs);
        if (!response || !response.ok) return { ok: false, nickname: '' };
        if (!data || typeof data.nickname !== 'string') return { ok: false, nickname: '' };
        const nickname = normalizeNicknameForServer(data.nickname);
        if (data.nickname !== '' && nickname === '') {
            return { ok: false, nickname: '' };
        }
        return { ok: true, nickname };
    } catch (e) {
        return { ok: false, nickname: '' };
    }
}

/**
 * Write the shared preferred nickname (used after a confirmed rename, and for
 * the one-time empty-slot legacy migration).
 * @returns {Promise<{ok: boolean, nickname: string, saved: boolean}>}
 */
export async function requestPreferredNickname(name, options = {}) {
    const {
        fetchImpl = defaultFetch(),
        origin = currentOrigin(),
        timeoutMs = DEFAULT_NICKNAME_TIMEOUT_MS,
        onlyIfEmpty = false
    } = options;
    const normalized = normalizeNicknameForServer(name);
    if (!normalized) return { ok: false, nickname: '', saved: false };
    if (!fetchImpl || !isLoopbackOrigin(origin)) {
        return { ok: false, nickname: '', saved: false };
    }
    const body = { nickname: normalized };
    if (onlyIfEmpty) body.onlyIfEmpty = true;
    try {
        const { response, data } = await fetchJSONWithTimeout(fetchImpl, PREFERRED_NICKNAME_PATH, {
            method: 'PUT',
            credentials: 'same-origin',
            cache: 'no-store',
            // The payload is tiny; keepalive lets the confirmed write finish even
            // if the window immediately navigates to the next room.
            keepalive: true,
            headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
            body: JSON.stringify(body)
        }, timeoutMs);
        if (!response || !response.ok) return { ok: false, nickname: '', saved: false };
        const nickname = data && typeof data.nickname === 'string'
            ? normalizeNicknameForServer(data.nickname)
            : normalized;
        return { ok: true, nickname, saved: data?.saved === true };
    } catch (e) {
        return { ok: false, nickname: '', saved: false };
    }
}

// Confirmed renames arrive asynchronously; serializing writes keeps the last
// confirmed name last even when two responses land close together.
let preferredWriteQueue = Promise.resolve();

export function queuePreferredNicknameWrite(name, options = {}) {
    const task = () => requestPreferredNickname(name, options);
    preferredWriteQueue = preferredWriteQueue.then(task, task);
    return preferredWriteQueue;
}

/**
 * Tracks one user-initiated rename until the room server confirms it. This is
 * deliberately separate from connection identity sync: an initial /user/me
 * response or a connection-time deduplication suffix must not update the
 * shared name.
 */
export function createRenameConfirmation(writeConfirmed, options = {}) {
    const {
        timeoutMs = 20000,
        setTimeoutImpl = setTimeout,
        clearTimeoutImpl = clearTimeout
    } = options;
    let pending = '';
    let timer = null;

    const clear = () => {
        if (timer !== null) {
            clearTimeoutImpl(timer);
            timer = null;
        }
        pending = '';
    };

    return {
        /** @returns {boolean} whether this looked like a viable rename request. */
        requested(newName) {
            clear();
            const normalized = normalizeNicknameForServer(newName);
            if (!normalized) return false;
            pending = normalized;
            timer = setTimeoutImpl(clear, Math.max(1, timeoutMs));
            return true;
        },
        /** Called only for the server's rename-success push (/user/queue/me). */
        confirmed(serverName, serverIsGuest) {
            const confirmed = confirmedRenameNickname(pending, serverName, serverIsGuest);
            if (!confirmed) return '';
            clear();
            try {
                writeConfirmed(confirmed);
            } catch (e) {
                // Persisting the shared name is background work; the room
                // display name has already been confirmed by the server.
            }
            return confirmed;
        },
        failed() {
            clear();
        },
        get pending() {
            return pending;
        }
    };
}

function readStorage(storage) {
    try {
        return (storage && storage.getItem(STORAGE_KEYS.USERNAME)) || '';
    } catch (e) {
        return '';
    }
}

/**
 * A new room has no confirmed local name yet, so it starts with the shared
 * preferred name. The returned value is only a connect header; room
 * localStorage is written after the server confirms its final display name.
 */
export async function resolveRoomConnectNickname(options = {}) {
    const { storage, ...rest } = options;
    const stored = readStorage(storage);
    if (stored) return stored;
    const shared = await getPreferredNickname(rest);
    return shared.ok ? shared.nickname : '';
}

/**
 * One-time bridge for users who already had a confirmed name in a room before
 * this feature existed: copy that name only when the shared slot is still empty.
 * The conditional write on the gateway re-checks emptiness, so a rename that
 * raced with this migration always wins.
 */
export async function migrateRoomNicknameIfNeeded(options = {}) {
    const { storage, ...rest } = options;
    const stored = normalizeNicknameForServer(readStorage(storage));
    if (!stored) return { ok: false, migrated: false };
    const shared = await getPreferredNickname(rest);
    if (!shared.ok || shared.nickname) return { ok: shared.ok, migrated: false };
    const result = await queuePreferredNicknameWrite(stored, { ...rest, onlyIfEmpty: true });
    return { ok: result.ok, migrated: result.saved };
}
