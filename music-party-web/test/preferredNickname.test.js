import test from 'node:test';
import assert from 'node:assert/strict';

import {
    PREFERRED_NICKNAME_PATH,
    confirmedRenameNickname,
    createRenameConfirmation,
    getPreferredNickname,
    isLoopbackOrigin,
    migrateRoomNicknameIfNeeded,
    normalizeNicknameForServer,
    queuePreferredNicknameWrite,
    requestPreferredNickname,
    resolveRoomConnectNickname
} from '../src/utils/preferredNickname.js';

function storageWith(name) {
    const values = new Map();
    if (name !== undefined) values.set('mp_username', name);
    return {
        getItem: (key) => (values.has(key) ? values.get(key) : null),
        setItem: (key, value) => values.set(key, value),
        removeItem: (key) => values.delete(key)
    };
}

function jsonResponse(data, { ok = true, status = 200 } = {}) {
    return {
        ok,
        status,
        json: async () => data
    };
}

test('preferred nickname: loopback detection only enables the local gateway bridge', () => {
    assert.equal(isLoopbackOrigin('http://127.0.0.1:52341'), true);
    assert.equal(isLoopbackOrigin('http://localhost:52341'), true);
    assert.equal(isLoopbackOrigin('http://[::1]:52341'), true);
    assert.equal(isLoopbackOrigin('https://abc.trycloudflare.com'), false);
    assert.equal(isLoopbackOrigin('http://192.168.1.20:8080'), false);
    assert.equal(isLoopbackOrigin('file:///C:/index.html'), false);
    assert.equal(isLoopbackOrigin(''), false);
    assert.equal(isLoopbackOrigin(undefined), false);
});

test('preferred nickname: normalization mirrors the room server rename contract', () => {
    assert.equal(normalizeNicknameForServer('  Alice  '), 'Alice');
    assert.equal(normalizeNicknameForServer('a'.repeat(20)), 'a'.repeat(20));
    assert.equal(normalizeNicknameForServer('a'.repeat(21)), 'a'.repeat(20));
    assert.equal(normalizeNicknameForServer('😀'.repeat(10)), '😀'.repeat(10));
    assert.equal(normalizeNicknameForServer('😀'.repeat(11)), '😀'.repeat(10));
    assert.equal(normalizeNicknameForServer(''), '');
    assert.equal(normalizeNicknameForServer('   '), '');
    assert.equal(normalizeNicknameForServer('游客'), '');
    assert.equal(normalizeNicknameForServer('游客Alice'), '');
    assert.equal(normalizeNicknameForServer('guest'), '');
    assert.equal(normalizeNicknameForServer('Guest123'), '');
    assert.equal(normalizeNicknameForServer('a\nb'), '');
    assert.equal(normalizeNicknameForServer('a\u0000b'), '');
    assert.equal(normalizeNicknameForServer(null), '');
});

test('preferred nickname: only an exact confirmed non-guest rename can update the shared name', () => {
    assert.equal(confirmedRenameNickname('Alice', 'Alice', false), 'Alice');
    assert.equal(confirmedRenameNickname('  Alice  ', 'Alice', false), 'Alice');
    assert.equal(confirmedRenameNickname('a'.repeat(25), 'a'.repeat(20), false), 'a'.repeat(20));
    // Connection-time deduplication suffix or rejection never matches.
    assert.equal(confirmedRenameNickname('Alice', 'Alice_1', false), '');
    // A 20-unit name plus a suffix must not be truncated back to the requested
    // name and mistaken for a successful rename.
    assert.equal(confirmedRenameNickname('a'.repeat(20), 'a'.repeat(20) + '_1', false), '');
    assert.equal(confirmedRenameNickname('a'.repeat(25), 'a'.repeat(20) + '_1', false), '');
    // Guest fallback or an unknown identity state never matches.
    assert.equal(confirmedRenameNickname('Alice', 'Alice', true), '');
    assert.equal(confirmedRenameNickname('Alice', 'Alice', undefined), '');
    // Invalid server names never reach the shared store.
    assert.equal(confirmedRenameNickname('Alice', '游客', false), '');
    assert.equal(confirmedRenameNickname('Alice', 'a\nb', false), '');
});

test('preferred nickname: ordinary browsers never contact a local API', async () => {
    let calls = 0;
    const fetchImpl = async () => {
        calls += 1;
        return jsonResponse({ nickname: 'Alice' });
    };
    const remote = await getPreferredNickname({
        fetchImpl,
        origin: 'https://room.trycloudflare.com'
    });
    assert.deepEqual(remote, { ok: false, nickname: '' });
    assert.equal(calls, 0);

    const write = await requestPreferredNickname('Alice', {
        fetchImpl,
        origin: 'https://room.trycloudflare.com'
    });
    assert.deepEqual(write, { ok: false, nickname: '', saved: false });
    assert.equal(calls, 0);

    const migration = await migrateRoomNicknameIfNeeded({
        storage: storageWith('Alice'),
        fetchImpl,
        origin: 'https://room.trycloudflare.com'
    });
    assert.deepEqual(migration, { ok: false, migrated: false });
    assert.equal(calls, 0);

    const connectName = await resolveRoomConnectNickname({
        storage: storageWith(),
        fetchImpl,
        origin: 'https://room.trycloudflare.com'
    });
    assert.equal(connectName, '');
    assert.equal(calls, 0);
});

test('preferred nickname: loopback GET is relative, same-origin and bounded', async () => {
    const calls = [];
    const fetchImpl = async (url, init) => {
        calls.push({ url, init });
        return jsonResponse({ nickname: 'Alice' });
    };
    const result = await getPreferredNickname({
        fetchImpl,
        origin: 'http://127.0.0.1:50001'
    });
    assert.deepEqual(result, { ok: true, nickname: 'Alice' });
    assert.equal(calls.length, 1);
    assert.equal(calls[0].url, PREFERRED_NICKNAME_PATH);
    assert.equal(calls[0].url.includes('?'), false);
    assert.equal(calls[0].url.includes('Alice'), false);
    assert.equal(calls[0].init.method, 'GET');
    assert.equal(calls[0].init.credentials, 'same-origin');
    assert.equal(calls[0].init.cache, 'no-store');

    const failed = await getPreferredNickname({
        fetchImpl: async () => jsonResponse({ message: 'no' }, { ok: false, status: 404 }),
        origin: 'http://127.0.0.1:50001'
    });
    assert.deepEqual(failed, { ok: false, nickname: '' });

    const malformed = await getPreferredNickname({
        fetchImpl: async () => ({
            ok: true,
            status: 200,
            json: async () => {
                throw new Error('bad json');
            }
        }),
        origin: 'http://127.0.0.1:50001'
    });
    assert.deepEqual(malformed, { ok: false, nickname: '' });

    const invalid = await getPreferredNickname({
        fetchImpl: async () => jsonResponse({ nickname: '游客' }),
        origin: 'http://127.0.0.1:50001'
    });
    assert.deepEqual(invalid, { ok: false, nickname: '' });

    const started = Date.now();
    const timedOut = await getPreferredNickname({
        fetchImpl: () => new Promise(() => {}),
        origin: 'http://127.0.0.1:50001',
        timeoutMs: 20
    });
    assert.deepEqual(timedOut, { ok: false, nickname: '' });
    assert.ok(Date.now() - started < 1000, 'timeout was not bounded');
});

test('preferred nickname: a hanging response body is still bounded for GET and PUT', async () => {
    const hangingFetch = async () => ({
        ok: true,
        status: 200,
        // Headers have arrived, but the body never resolves.
        json: () => new Promise(() => {})
    });
    const options = {
        fetchImpl: hangingFetch,
        origin: 'http://127.0.0.1:1234',
        timeoutMs: 25
    };

    const getStarted = Date.now();
    assert.deepEqual(await getPreferredNickname(options), { ok: false, nickname: '' });
    assert.ok(Date.now() - getStarted < 110, 'GET body read was not bounded');

    const putStarted = Date.now();
    assert.deepEqual(
        await requestPreferredNickname('Alice', options),
        { ok: false, nickname: '', saved: false }
    );
    assert.ok(Date.now() - putStarted < 110, 'PUT body read was not bounded');
});

test('preferred nickname: PUT sends only the nickname body and honors onlyIfEmpty', async () => {
    const calls = [];
    const fetchImpl = async (url, init) => {
        calls.push({ url, init });
        return jsonResponse({ nickname: 'Alice', saved: true });
    };
    const result = await requestPreferredNickname(' Alice ', {
        fetchImpl,
        origin: 'http://127.0.0.1:50001'
    });
    assert.deepEqual(result, { ok: true, nickname: 'Alice', saved: true });
    assert.equal(calls[0].url, PREFERRED_NICKNAME_PATH);
    assert.equal(calls[0].init.method, 'PUT');
    assert.equal(calls[0].init.credentials, 'same-origin');
    assert.equal(calls[0].init.cache, 'no-store');
    assert.equal(calls[0].init.keepalive, true);
    assert.deepEqual(JSON.parse(calls[0].init.body), { nickname: 'Alice' });

    calls.length = 0;
    await requestPreferredNickname('Alice', {
        fetchImpl,
        origin: 'http://127.0.0.1:50001',
        onlyIfEmpty: true
    });
    assert.deepEqual(JSON.parse(calls[0].init.body), { nickname: 'Alice', onlyIfEmpty: true });

    // A rejected/invalid nickname never leaves the browser.
    calls.length = 0;
    const invalid = await requestPreferredNickname('游客', {
        fetchImpl,
        origin: 'http://127.0.0.1:50001'
    });
    assert.deepEqual(invalid, { ok: false, nickname: '', saved: false });
    assert.equal(calls.length, 0);

    // The gateway's conditional answer is reported as not saved.
    const conditional = await requestPreferredNickname('Bob', {
        fetchImpl: async () => jsonResponse({ nickname: 'Alice', saved: false }),
        origin: 'http://127.0.0.1:50001',
        onlyIfEmpty: true
    });
    assert.deepEqual(conditional, { ok: true, nickname: 'Alice', saved: false });
});

test('preferred nickname: legacy room name migrates only into an empty shared slot', async () => {
    const calls = [];
    const fetchImpl = async (url, init) => {
        calls.push({ url, init });
        if (init.method === 'GET') return jsonResponse({ nickname: '' });
        return jsonResponse({ nickname: 'OldName', saved: true });
    };
    const result = await migrateRoomNicknameIfNeeded({
        storage: storageWith('OldName'),
        fetchImpl,
        origin: 'http://127.0.0.1:50001'
    });
    assert.deepEqual(result, { ok: true, migrated: true });
    assert.equal(calls.length, 2);
    assert.equal(calls[0].init.method, 'GET');
    assert.equal(calls[1].init.method, 'PUT');
    assert.deepEqual(JSON.parse(calls[1].init.body), {
        nickname: 'OldName',
        onlyIfEmpty: true
    });

    // Non-empty shared slot: read only, never overwrite.
    calls.length = 0;
    const preserved = await migrateRoomNicknameIfNeeded({
        storage: storageWith('OldName'),
        fetchImpl: async (url, init) => {
            calls.push({ url, init });
            return jsonResponse({ nickname: 'Alice' });
        },
        origin: 'http://127.0.0.1:50001'
    });
    assert.deepEqual(preserved, { ok: true, migrated: false });
    assert.equal(calls.length, 1);
    assert.equal(calls[0].init.method, 'GET');

    // No room-local confirmed name or an invalid one: nothing happens.
    calls.length = 0;
    const emptyRoom = await migrateRoomNicknameIfNeeded({
        storage: storageWith(),
        fetchImpl,
        origin: 'http://127.0.0.1:50001'
    });
    assert.deepEqual(emptyRoom, { ok: false, migrated: false });
    assert.equal(calls.length, 0);

    const guestRoom = await migrateRoomNicknameIfNeeded({
        storage: storageWith('游客'),
        fetchImpl,
        origin: 'http://127.0.0.1:50001'
    });
    assert.deepEqual(guestRoom, { ok: false, migrated: false });
    assert.equal(calls.length, 0);

    // A read failure must not be treated as an empty slot.
    calls.length = 0;
    const readFailure = await migrateRoomNicknameIfNeeded({
        storage: storageWith('OldName'),
        fetchImpl: async (url, init) => {
            calls.push({ url, init });
            return jsonResponse({ message: 'down' }, { ok: false, status: 503 });
        },
        origin: 'http://127.0.0.1:50001'
    });
    assert.deepEqual(readFailure, { ok: false, migrated: false });
    assert.equal(calls.length, 1);
    assert.equal(calls[0].init.method, 'GET');
});

test('preferred nickname: new room gets the shared name before connecting', async () => {
    let calls = 0;
    const fetchImpl = async () => {
        calls += 1;
        return jsonResponse({ nickname: 'Alice' });
    };
    const newRoom = await resolveRoomConnectNickname({
        storage: storageWith(),
        fetchImpl,
        origin: 'http://127.0.0.1:50001'
    });
    assert.equal(newRoom, 'Alice');
    assert.equal(calls, 1);

    // A room that already confirmed a display name keeps it (including a
    // server-side deduplication suffix) and does not ask the gateway again.
    calls = 0;
    const existingRoom = await resolveRoomConnectNickname({
        storage: storageWith('Alice_1'),
        fetchImpl,
        origin: 'http://127.0.0.1:50001'
    });
    assert.equal(existingRoom, 'Alice_1');
    assert.equal(calls, 0);

    // Gateway failure leaves the ordinary guest flow untouched.
    const unavailable = await resolveRoomConnectNickname({
        storage: storageWith(),
        fetchImpl: async () => {
            throw new Error('gateway down');
        },
        origin: 'http://127.0.0.1:50001'
    });
    assert.equal(unavailable, '');
});

test('preferred nickname: only a matching rename-success push writes the shared name', () => {
    const writes = [];
    let nextTimer = 1;
    const timers = new Map();
    const confirmation = createRenameConfirmation(
        (name) => writes.push(name),
        {
            timeoutMs: 1000,
            setTimeoutImpl: (callback) => {
                const id = nextTimer++;
                timers.set(id, callback);
                return id;
            },
            clearTimeoutImpl: (id) => timers.delete(id)
        }
    );

    // Requested but not confirmed yet: nothing is written.
    assert.equal(confirmation.requested('Alice'), true);
    assert.equal(confirmation.pending, 'Alice');
    assert.deepEqual(writes, []);

    // A connection-time dedup suffix or guest fallback is not a confirmation.
    assert.equal(confirmation.confirmed('Alice_1', false), '');
    assert.equal(confirmation.confirmed('Alice', true), '');
    assert.deepEqual(writes, []);
    assert.equal(confirmation.pending, 'Alice');

    // The exact non-guest server response confirms and clears the request.
    assert.equal(confirmation.confirmed('Alice', false), 'Alice');
    assert.deepEqual(writes, ['Alice']);
    assert.equal(confirmation.pending, '');

    // A rejected rename clears without writing.
    confirmation.requested('Alice');
    confirmation.failed();
    assert.equal(confirmation.pending, '');
    assert.equal(confirmation.confirmed('Alice', false), '');
    assert.deepEqual(writes, ['Alice']);

    // An unanswered request expires and can no longer match.
    confirmation.requested('Alice');
    const timeout = [...timers.values()][0];
    assert.equal(typeof timeout, 'function');
    timeout();
    assert.equal(confirmation.pending, '');
    assert.equal(confirmation.confirmed('Alice', false), '');
    assert.deepEqual(writes, ['Alice']);

    // Invalid input cannot become a pending confirmation.
    assert.equal(confirmation.requested('游客'), false);
    assert.equal(confirmation.pending, '');

    // A newer request replaces the older one.
    confirmation.requested('Alice');
    confirmation.requested('Bob');
    assert.equal(confirmation.confirmed('Alice', false), '');
    assert.equal(confirmation.confirmed('Bob', false), 'Bob');
    assert.deepEqual(writes, ['Alice', 'Bob']);

    // A throwing background writer cannot break the rename flow.
    const throwing = createRenameConfirmation(() => {
        throw new Error('write failed');
    }, { timeoutMs: 1000 });
    assert.equal(throwing.requested('Alice'), true);
    assert.equal(throwing.confirmed('Alice', false), 'Alice');
});

test('preferred nickname: confirmed writes stay in confirmation order', async () => {
    const writes = [];
    const fetchImpl = async (url, init) => {
        const body = JSON.parse(init.body);
        await new Promise((resolve) => setTimeout(resolve, body.nickname === 'First' ? 20 : 0));
        writes.push(body.nickname);
        return jsonResponse({ nickname: body.nickname, saved: true });
    };
    const first = queuePreferredNicknameWrite('First', {
        fetchImpl,
        origin: 'http://127.0.0.1:50001'
    });
    const second = queuePreferredNicknameWrite('Second', {
        fetchImpl,
        origin: 'http://127.0.0.1:50001'
    });
    await Promise.all([first, second]);
    assert.deepEqual(writes, ['First', 'Second']);
});
