import test from 'node:test';
import assert from 'node:assert/strict';
import { createPreferredVolume, PREFERRED_VOLUME_PATH } from '../src/utils/preferredVolume.js';

const origin = 'http://127.0.0.1:14225';
const response = (data, ok = true) => ({ ok, json: async () => data });
const memory = (values = {}) => ({
    getItem: key => values[key] ?? null,
    setItem: (key, value) => { values[key] = value; }
});

test('room value takes priority, with an atomic migration into an empty shared slot', async () => {
    const storage = memory({ mp_volume: '0.4' });
    const writes = [];
    let shared = { hasVolume: false };
    const fetchImpl = async (path, init) => {
        assert.equal(path, PREFERRED_VOLUME_PATH);
        if (init.method === 'GET') return response(shared);
        writes.push(JSON.parse(init.body));
        shared = { hasVolume: true, volume: 0.93 };
        return response(shared);
    };
    const first = createPreferredVolume({ origin, storage, fetchImpl });
    await first.initialize();
    assert.deepEqual(writes, [{ volume: 0.4, lastVolume: 0.4, onlyIfEmpty: true }]);
    const second = createPreferredVolume({ origin, storage, fetchImpl });
    await second.initialize();
    assert.equal(second.volume, 0.4);
    assert.equal(writes.length, 1);
});

test('new room restores a shared mute and its pre-mute level, including after reload', async () => {
    const storage = memory();
    const changes = [];
    const fetchImpl = async () => response({ hasVolume: true, volume: 0, lastVolume: 0.28 });
    const room = createPreferredVolume({ origin, storage, fetchImpl, onChange: ({ volume }) => changes.push(volume) });
    assert.equal(room.volume, 0.5);
    await room.initialize();
    assert.deepEqual(changes, [0]);
    assert.equal(storage.getItem('mp_volume'), '0');
    assert.equal(storage.getItem('mp_last_volume'), '0.28');
    const reloaded = createPreferredVolume({ storage });
    assert.equal(reloaded.volume, 0);
    reloaded.toggleMute();
    assert.equal(reloaded.volume, 0.28);
    await reloaded.flush();
});

test('new room initializes from a shared nonzero value without writing it back', async () => {
    const storage = memory();
    const methods = [];
    const c = createPreferredVolume({ origin, storage, fetchImpl: async (_, init) => {
        methods.push(init.method);
        return response({ hasVolume: true, volume: 0.251 });
    } });
    await c.initialize();
    assert.equal(c.volume, 0.251);
    assert.equal(storage.getItem('mp_volume'), '0.251');
    assert.equal(storage.getItem('mp_last_volume'), '0.251');
    assert.deepEqual(methods, ['GET']);
});

test('missing, damaged and out-of-range storage values normalize safely', async () => {
    for (const [stored, expected] of [[undefined, 0.5], ['bad', 0.5], ['Infinity', 0.5], ['0.4noise', 0.5],
        ['', 0.5], ['0', 0], ['1.8', 1], ['-0.1', 0]]) {
        const controller = createPreferredVolume({ storage: memory({ mp_volume: stored }) });
        assert.equal(controller.volume, expected, String(stored));
    }
});

test('non-JSON, a localhost 404 and remote browser origins leave the default and do not write', async () => {
    for (const [page, result, count] of [
        [origin, response({}, false), 1],
        [origin, { ok: true, json: async () => { throw new Error('HTML'); } }, 1],
        ['https://room.example', response({ hasVolume: true, volume: 1 }), 0]
    ]) {
        const calls = [];
        const c = createPreferredVolume({ origin: page, storage: memory(),
            fetchImpl: async (_, request) => { calls.push(request.method); return result; } });
        await c.initialize();
        assert.equal(c.volume, 0.5);
        c.setVolume(0.14);
        await c.flush();
        assert.equal(calls.length, count);
        assert.ok(calls.every(method => method === 'GET'));
    }
});

test('late startup response cannot undo user input; drag writes are coalesced', async () => {
    let release;
    const storage = memory();
    const writes = [];
    const c = createPreferredVolume({ origin, storage, debounceMs: 100,
        fetchImpl: async (_, init) => {
            if (init.method === 'GET') return new Promise(resolve => { release = resolve; });
            writes.push(JSON.parse(init.body));
            return response({ hasVolume: true, ...writes.at(-1) });
        } });
    const loading = c.initialize();
    c.setVolume(0.3);
    c.setVolume(0.32);
    c.setVolume(0.32149);
    assert.equal(storage.getItem('mp_volume'), '0.321');
    release(response({ hasVolume: true, volume: 0.8 }));
    await loading;
    assert.equal(c.volume, 0.321);
    assert.deepEqual(writes, []);
    await c.flush();
    assert.deepEqual(writes, [{ volume: 0.321, lastVolume: 0.321 }]);
});
