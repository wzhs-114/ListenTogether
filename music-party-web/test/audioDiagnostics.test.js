import test from 'node:test';
import assert from 'node:assert/strict';

import {
    AUDIO_DIAGNOSTICS_KEY,
    AUDIO_DIAGNOSTICS_MAX_ENTRIES,
    createAudioDiagnostics,
    sanitizePlaybackError
} from '../src/utils/audioDiagnostics.js';

function memoryStorage() {
    const map = new Map();
    return {
        map,
        getItem(key) {
            return map.has(key) ? map.get(key) : null;
        },
        setItem(key, value) {
            map.set(key, String(value));
        },
        removeItem(key) {
            map.delete(key);
        }
    };
}

const ALLOWED_KEYS = [
    't',
    'event',
    'stage',
    'elapsedMs',
    'readyState',
    'networkState',
    'paused',
    'actualMs',
    'targetMs',
    'hidden',
    'bufferedAheadMs',
    'rateMilli',
    'tickGapMs',
    'error',
    'attempt'
].sort();

test('诊断记录只保留白名单字段，不保留 URL/query/cookie/message', () => {
    const storage = memoryStorage();
    const diagnostics = createAudioDiagnostics({ storage, now: () => 1000 });

    diagnostics.record({
        t: 1000,
        event: 'waiting',
        stage: 'media',
        elapsedMs: 123,
        readyState: 0,
        networkState: 2,
        paused: false,
        actualMs: 0,
        targetMs: 12000,
        error: 'NetworkError',
        attempt: 1,
        // 以下字段必须被丢弃。
        url: 'https://cdn.example.test/audio.mp3?token=secret-signature',
        query: 'token=secret',
        cookie: 'SESSION=secret',
        message: 'request https://cdn.example.test/audio.mp3?token=secret failed',
        user: 'real-user',
        password: 'room-password'
    });

    const [entry] = diagnostics.snapshot();
    assert.deepEqual(Object.keys(entry).sort(), ALLOWED_KEYS);
    const serialized = JSON.stringify(entry);
    assert.equal(serialized.includes('cdn.example'), false);
    assert.equal(serialized.includes('secret'), false);
    assert.equal(serialized.includes('SESSION'), false);
    assert.equal(serialized.includes('real-user'), false);
    assert.equal(entry.error, 'NetworkError');
});

test('环形记录最多 100 条，旧记录被淘汰，导出同样受限', () => {
    const storage = memoryStorage();
    const diagnostics = createAudioDiagnostics({ storage, maxEntries: 1000, now: () => 2000 });

    for (let i = 0; i < 150; i += 1) {
        diagnostics.record({
            t: 2000 + i,
            event: 'sample',
            stage: 'periodic',
            actualMs: i,
            targetMs: i + 1,
            attempt: 0
        });
    }

    const entries = diagnostics.snapshot();
    assert.equal(entries.length, AUDIO_DIAGNOSTICS_MAX_ENTRIES);
    assert.equal(entries[0].actualMs, 50);
    assert.equal(entries.at(-1).actualMs, 149);

    const persisted = JSON.parse(storage.getItem(AUDIO_DIAGNOSTICS_KEY));
    assert.equal(persisted.length, AUDIO_DIAGNOSTICS_MAX_ENTRIES);
    assert.equal(JSON.parse(diagnostics.formatForClipboard()).entries.length, AUDIO_DIAGNOSTICS_MAX_ENTRIES);
});

test('存储跨重开保留：新实例读取同一存储并重新脱敏', () => {
    const storage = memoryStorage();
    const first = createAudioDiagnostics({ storage, now: () => 3000 });
    first.record({
        event: 'play-blocked',
        stage: 'failure',
        error: { name: 'NotAllowedError', message: 'https://private.example/?token=abc' },
        attempt: 2,
        url: 'https://private.example/?token=abc'
    });

    const second = createAudioDiagnostics({ storage, now: () => 4000 });
    const entries = second.snapshot();
    assert.equal(entries.length, 1);
    assert.equal(entries[0].error, 'NotAllowedError');
    assert.equal(JSON.stringify(entries).includes('private.example'), false);

    // 新的记录仍会被追加，而不是覆盖已有记录。
    second.record({ event: 'success', stage: 'recovery', attempt: 0 });
    assert.equal(createAudioDiagnostics({ storage }).snapshot().length, 2);
});

test('存储异常/损坏数据不影响记录与播放调用', () => {
    const brokenStorage = {
        getItem() {
            throw new Error('quota');
        },
        setItem() {
            throw new Error('quota');
        },
        removeItem() {
            throw new Error('quota');
        }
    };
    const diagnostics = createAudioDiagnostics({ storage: brokenStorage, now: () => 5000 });
    assert.doesNotThrow(() => diagnostics.record({ event: 'waiting', stage: 'media' }));
    assert.equal(diagnostics.snapshot().length, 1);
    assert.doesNotThrow(() => diagnostics.formatForClipboard());
    assert.doesNotThrow(() => diagnostics.clear());

    const malformed = memoryStorage();
    malformed.setItem(AUDIO_DIAGNOSTICS_KEY, '{not-json');
    const afterMalformed = createAudioDiagnostics({ storage: malformed });
    assert.deepEqual(afterMalformed.snapshot(), []);
    assert.doesNotThrow(() => afterMalformed.record({ event: 'canplay' }));
});

test('错误名只保留标准短名或 MediaError 数字码，不读取 message', () => {
    assert.equal(sanitizePlaybackError({ name: 'NotAllowedError', message: 'https://secret' }), 'NotAllowedError');
    assert.equal(sanitizePlaybackError({ name: 'AbortError' }), 'AbortError');
    assert.equal(sanitizePlaybackError({ code: 2, message: 'https://secret' }), 'MediaErrorNetwork');
    assert.equal(sanitizePlaybackError({ code: 4, name: 'Error' }), 'MediaErrorSrcNotSupported');
    assert.equal(sanitizePlaybackError({ name: 'Error', message: 'https://secret' }), 'UnknownError');
    assert.equal(sanitizePlaybackError('https://secret.example/audio?token=x'), 'UnknownError');
    assert.equal(sanitizePlaybackError(null), '');
});

test('非法数值/布尔字段被规范化，不把任意字段带进导出', () => {
    const diagnostics = createAudioDiagnostics({ now: () => 6000 });
    diagnostics.record({
        event: 'stalled',
        stage: 'media',
        readyState: 99,
        networkState: -1,
        paused: 'yes',
        actualMs: 'not-a-number',
        targetMs: Infinity,
        attempt: -3,
        nested: { url: 'https://secret' }
    });

    const [entry] = diagnostics.snapshot();
    assert.equal(entry.readyState, 4);
    assert.equal(entry.networkState, 0);
    assert.equal(entry.paused, null);
    assert.equal(entry.actualMs, null);
    assert.equal(entry.targetMs, null);
    assert.equal(entry.attempt, 0);
    assert.equal(Object.hasOwn(entry, 'nested'), false);
    assert.equal(JSON.stringify(entry).includes('secret'), false);
});
