import test from 'node:test';
import assert from 'node:assert/strict';
import { loadLyrics } from '../src/utils/lyricsRetry.js';

test('weak-network lyric fetch retries and accepts the recovered result', async () => {
    let attempts = 0;
    const lyrics = { original: '[00:00]Recovered' };
    const result = await loadLyrics(async () => {
        if (++attempts === 1) throw { response: { status: 502 } };
        return lyrics;
    }, new AbortController().signal, [1, 1]);
    assert.deepEqual(result, lyrics);
    assert.equal(attempts, 2);
});

test('lyrics retry is bounded, never treats an empty success as a failure, and aborts on track change', async () => {
    let attempts = 0;
    const failed = () => { attempts++; throw new Error('offline'); };
    await assert.rejects(loadLyrics(failed, new AbortController().signal, [1, 1]), /offline/);
    assert.equal(attempts, 3);
    const empty = { original: '', translated: '' };
    assert.equal(await loadLyrics(() => empty, new AbortController().signal, [1]), empty);
    const stopped = new AbortController();
    const pending = loadLyrics(failed, stopped.signal, [3000]);
    stopped.abort();
    assert.equal(await pending, undefined);
    assert.equal(attempts, 4);
});
