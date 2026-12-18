import test from 'node:test';
import assert from 'node:assert/strict';
import { effectScope, nextTick, ref } from 'vue';
import { filterPlaylistSongs, usePlaylistPages } from '../src/composables/usePlaylistPages.js';

const track = (id, name, ...artists) => ({ id, name, artists });
const filler = Array.from({ length: 10 }, (_, i) => track(`base-${i}`, `Track ${i}`, 'Band'));
const firstPage = { songs: filler, hasMore: true };
const deferred = () => {
    let resolve;
    const promise = new Promise(done => { resolve = done; });
    return { promise, resolve };
};

function setup(t, getPage, options = {}) {
    const scope = effectScope();
    t.after(() => scope.stop());
    const props = { platform: ref('netease'), songs: ref([]), listMode: ref('search'), loading: ref(false), isOpen: ref(true) };
    const calls = [];
    const pages = scope.run(() => usePlaylistPages({ ...props, ...options, getPage: (playlist, signal) => {
        const snapshot = { id: playlist.id, offset: playlist.offset, limit: playlist.limit, signal };
        calls.push(snapshot);
        return getPage(snapshot);
    } }));
    return { ...props, ...pages, calls };
}

async function settle() {
    for (let i = 0; i < 12; i++) await nextTick();
}

test('playlist searching ignores case and requires every term across title or artists', () => {
    const songs = [track('1', '晴天', '周杰伦'), track('2', '晴天 Remix', 'Other'), track('3', 'Snow Fall', 'Acoustic Band')];
    assert.deepEqual(filterPlaylistSongs(songs, '  周杰伦   晴天 '), [songs[0]]);
    assert.deepEqual(filterPlaylistSongs(songs, 'REMIX'), [songs[1]]);
    assert.deepEqual(filterPlaylistSongs(songs, ' BAND snow '), [songs[2]]);
    assert.equal(filterPlaylistSongs(songs, '  '), songs);
});

test('typing scans pages 2 and 3 without scroll and filters partial results', async t => {
    const targetA = track('p2', 'First Target');
    const targetB = track('p3', 'Last Target');
    const second = deferred();
    const f = setup(t, ({ offset }) => offset === 0 ? firstPage : offset === 50 ? second.promise : { songs: [targetB], hasMore: false });
    await f.loadPlaylist('list');
    f.playlistKeyword.value = 'target';
    await settle();
    assert.equal(f.autoLoading.value, true);
    assert.deepEqual(f.visibleSongs.value, []);
    second.resolve({ songs: [targetA], hasMore: true });
    await settle();
    assert.deepEqual(f.calls.map(c => c.offset), [0, 50, 100]);
    assert.deepEqual(f.visibleSongs.value, [targetA, targetB]);
    assert.equal(f.autoLoading.value, false);
    assert.equal(f.hasMore.value, false);
});

for (const action of ['clear', 'switch playlist', 'switch platform', 'global search', 'close']) {
    test(`${action} aborts an in-flight automatic page and ignores its late result`, async t => {
        const stale = deferred();
        const f = setup(t, ({ offset, id }) => {
            if (id === 'next') return { songs: [track('new', 'New playlist')], hasMore: false };
            return offset === 0 ? firstPage : stale.promise;
        });
        await f.loadPlaylist('original');
        f.playlistKeyword.value = 'anything';
        await settle();
        assert.equal(f.calls.length, 2);
        switch (action) {
        case 'clear': f.playlistKeyword.value = ''; break;
        case 'switch playlist': await f.loadPlaylist('next'); break;
        case 'switch platform': f.platform.value = 'bilibili'; break;
        case 'global search': f.listMode.value = 'search'; break;
        case 'close': f.isOpen.value = false; break;
        }
        assert.equal(f.calls[1].signal.aborted, true);
        assert.equal(f.playlistKeyword.value, '');
        stale.resolve({ songs: [track('late', 'Late result')], hasMore: true });
        await settle();
        assert.deepEqual(f.calls.map(c => c.offset), action === 'switch playlist' ? [0, 50, 0] : [0, 50]);
        assert.equal(f.songs.value.some(s => s.id === 'late'), false);
        if (action === 'clear') assert.deepEqual(f.songs.value, filler);
        if (action === 'switch playlist') assert.equal(f.songs.value[0].id, 'new');
    });
}

test('a failed page stops the scan; manual retry starts with the same offset and resumes', async t => {
    let fail = true;
    const f = setup(t, ({ offset }) => {
        if (offset === 20 && fail) throw new Error('fixture');
        return offset === 40 ? { songs: [track('final', 'Last target')], hasMore: false } : firstPage;
    });
    f.platform.value = 'bilibili';
    await f.loadPlaylist('list');
    f.playlistKeyword.value = 'target';
    await settle();
    assert.equal(f.pageFailed.value, true);
    assert.deepEqual(f.calls.map(c => c.offset), [0, 20]);
    fail = false;
    await f.loadMore();
    await settle();
    assert.deepEqual(f.calls.map(c => c.offset), [0, 20, 20, 40]);
    assert.equal(f.visibleSongs.value[0].id, 'final');
});

test('a sparse playlist obeys the physical page limit and can continue explicitly', async t => {
    const f = setup(t, ({ offset }) => offset === 0 ? firstPage :
        { songs: [track('INVALID_SKIP', 'Blocked')], hasMore: true }, { maxSearchPages: 2 });
    await f.loadPlaylist('list');
    f.playlistKeyword.value = 'missing';
    await settle();
    assert.deepEqual(f.calls.map(c => c.offset), [0, 50, 100]);
    assert.equal(f.limitReached.value, true);
    f.playlistKeyword.value = 'different';
    await settle();
    assert.equal(f.calls.length, 3);
    f.continueSearch();
    await settle();
    assert.deepEqual(f.calls.map(c => c.offset), [0, 50, 100, 150, 200]);
    assert.equal(f.limitReached.value, true);
});

const quickTrack = (id, name) => ({ ...track(id, name, 'April'), platform: 'netease' });
const tickSearch = () => new Promise(resolve => setTimeout(resolve, 12));

test('quick matches are scoped, deduplicated and available without paging to song 1197', async t => {
    const hit = quickTrack('1197', '回声');
    const f = setup(t, ({ offset }) => offset === 0 ? firstPage : { songs: [hit], hasMore: false }, {
        debounceMs: 0, findCandidates: async () => [hit, hit, quickTrack('7', '别的歌'), { ...hit, id: 'x', platform: 'bilibili' }]
    });
    await f.loadPlaylist('12');
    f.playlistKeyword.value = '回声 april';
    await tickSearch();
    assert.deepEqual(f.visibleSongs.value, [hit]);
    assert.equal(f.calls.length, 1);
    assert.equal(f.paused.value, true);
    f.continueSearch();
    await settle();
    assert.deepEqual(f.visibleSongs.value, [hit]);
    f.playlistKeyword.value = '';
    assert.deepEqual(f.songs.value, [...filler, hit]);
});

test('delayed candidate lookup cannot write into a newer query, clear or reopened playlist', async t => {
    const pending = deferred();
    const signals = [];
    const f = setup(t, () => firstPage, { debounceMs: 0, findCandidates: (_, q, signal) => {
        signals.push(signal);
        return q === 'old' ? pending.promise : [quickTrack('b', 'new')];
    } });
    await f.loadPlaylist('12');
    f.playlistKeyword.value = 'old';
    await tickSearch();
    f.playlistKeyword.value = 'new';
    await tickSearch();
    pending.resolve([quickTrack('a', 'old new')]);
    await settle();
    assert(signals[0].aborted);
    assert.deepEqual(f.visibleSongs.value.map(s => s.id), ['b']);
    f.playlistKeyword.value = '';
    assert.deepEqual(f.visibleSongs.value, filler);
    assert.equal(f.currentPlaylist().offset, 50);
    await f.loadPlaylist('13');
    assert.deepEqual(f.visibleSongs.value, filler);
});

for (const scenario of ['no match', 'old room', 'provider error', 'malformed response']) {
    test(`${scenario} never starts a slow scan without explicit consent`, async t => {
        const hit = quickTrack('501', 'Target');
        const f = setup(t, ({ offset }) => offset ? { songs: [hit], hasMore: false } : firstPage, {
            debounceMs: 0, findCandidates: async () => {
                if (scenario === 'provider error') throw new Error('timeout');
                if (scenario === 'malformed response') return '<!doctype html>';
                return scenario === 'old room' ? [] : { songs: [], complete: false };
            }
        });
        await f.loadPlaylist('10');
        f.playlistKeyword.value = 'Target';
        await tickSearch();
        assert.deepEqual(f.calls.map(c => c.offset), [0]);
        assert.equal(f.autoLoading.value, false);
        assert.equal(f.paused.value, true);
        assert.equal(f.lookupFailed.value, ['provider error', 'malformed response'].includes(scenario));
        f.continueSearch();
        await settle();
        assert.deepEqual(f.calls.map(c => c.offset), [0, 50]);
        assert.deepEqual(f.visibleSongs.value, [hit]);
    });
}

test('a complete title index covers misses and new keywords without changing the browsing cursor', async t => {
    let queries = 0;
    const hit = quickTrack('99', 'Only in index');
    const f = setup(t, () => firstPage, { debounceMs: 0, findCandidates: async () => {
        queries++;
        return { songs: [...filler.map(s => ({ ...s, platform: 'netease' })), hit], complete: true };
    } });
    await f.loadPlaylist('10');
    f.playlistKeyword.value = 'absent';
    await tickSearch();
    assert.equal(f.searchComplete.value, true);
    assert.equal(f.paused.value, false);
    assert.deepEqual(f.visibleSongs.value, []);
    f.playlistKeyword.value = 'index april';
    assert.deepEqual(f.visibleSongs.value, [hit]);
    f.playlistKeyword.value = '';
    assert.deepEqual(f.visibleSongs.value, filler);
    assert.equal(f.currentPlaylist().offset, 50);
    assert.equal(f.calls.length, 1);
    assert.equal(queries, 1);
    await f.loadPlaylist('11');
    f.playlistKeyword.value = 'absent';
    await tickSearch();
    assert.equal(queries, 2);
});

test('typing a new keyword cancels manual scanning and ignores the late page', async t => {
    const pending = deferred();
    const f = setup(t, ({ offset }) => offset ? pending.promise : firstPage, {
        debounceMs: 0, findCandidates: async () => []
    });
    await f.loadPlaylist('10');
    f.playlistKeyword.value = 'missing';
    await tickSearch();
    f.continueSearch();
    await settle();
    f.playlistKeyword.value = 'another';
    assert(f.calls[1].signal.aborted);
    pending.resolve({ songs: [quickTrack('999', 'another')], hasMore: false });
    await tickSearch();
    assert.equal(f.paused.value, true);
    assert.deepEqual(f.visibleSongs.value, []);
    assert.deepEqual(f.calls.map(c => c.offset), [0, 50]);
});
