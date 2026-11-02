import test from 'node:test';
import assert from 'node:assert/strict';

import { performPersonalLikeFlow } from '../src/utils/personalLikeFlow.js';

const SONG = { platform: 'netease', id: '123456', name: 'song' };

function deferred() {
    let resolve;
    const promise = new Promise((res) => { resolve = res; });
    return { promise, resolve };
}

test('personalLikeFlow: loadLike 期间账号切换则静默取消，不落到新账号', async () => {
    const account = { checked: true, available: true, loggedIn: true, userId: 'A' };
    const load = deferred();
    let toggleCalls = 0;
    let state = { liked: false, loaded: false, loading: false };

    const flow = performPersonalLikeFlow(SONG, {
        account,
        refreshStatus: async () => ({ ok: true }),
        getLikeState: () => state,
        loadLike: async () => {
            await load.promise;
            state = { liked: false, loaded: true, loading: false };
        },
        toggleLike: async () => {
            toggleCalls += 1;
            return { ok: true };
        }
    });

    // 等待 loadLike 进入 await 后切换账号
    await Promise.resolve();
    account.userId = 'B';
    load.resolve();
    const result = await flow;

    assert.equal(result.status, 'cancelled');
    assert.equal(toggleCalls, 0);
});

test('personalLikeFlow: loadLike 期间退出登录也静默取消', async () => {
    const account = { checked: true, available: true, loggedIn: true, userId: 'A' };
    const load = deferred();
    let toggleCalls = 0;
    let state = { liked: false, loaded: false, loading: false };

    const flow = performPersonalLikeFlow(SONG, {
        account,
        refreshStatus: async () => ({ ok: true }),
        getLikeState: () => state,
        loadLike: async () => {
            await load.promise;
            state = { liked: false, loaded: true, loading: false };
        },
        toggleLike: async () => {
            toggleCalls += 1;
            return { ok: true };
        }
    });

    await Promise.resolve();
    account.loggedIn = false;
    load.resolve();
    const result = await flow;

    assert.equal(result.status, 'cancelled');
    assert.equal(toggleCalls, 0);
});

test('personalLikeFlow: 首次 refresh 后捕获账号，loadLike 成功才 toggle 同一曲目', async () => {
    const account = { checked: false, available: null, loggedIn: false, userId: '' };
    let refreshCalls = 0;
    let loadedMusic = null;
    let toggledMusic = null;
    let state = { liked: false, loaded: false, loading: false };

    const result = await performPersonalLikeFlow(SONG, {
        account,
        refreshStatus: async () => {
            refreshCalls += 1;
            account.available = true;
            account.loggedIn = true;
            account.userId = 'A';
            return { ok: true };
        },
        getLikeState: () => state,
        loadLike: async (music) => {
            loadedMusic = music;
            state = { liked: false, loaded: true, loading: false };
        },
        toggleLike: async (music) => {
            toggledMusic = music;
            return { ok: true, liked: true };
        }
    });

    assert.equal(refreshCalls, 1);
    assert.equal(loadedMusic, SONG);
    assert.equal(toggledMusic, SONG);
    assert.equal(result.status, 'result');
    assert.equal(result.result.ok, true);
});

test('personalLikeFlow: 首次 like 状态读取失败保持 unknown，不触发 toggle', async () => {
    const account = { checked: true, available: true, loggedIn: true, userId: 'A' };
    let toggleCalls = 0;
    const state = { liked: false, loaded: false, loading: false };

    const result = await performPersonalLikeFlow(SONG, {
        account,
        refreshStatus: async () => ({ ok: true }),
        getLikeState: () => state,
        loadLike: async () => { /* 失败后仍 loaded:false */ },
        toggleLike: async () => {
            toggleCalls += 1;
            return { ok: true };
        }
    });

    assert.equal(result.status, 'unknown');
    assert.equal(toggleCalls, 0);
});

test('personalLikeFlow: toggle 返回 stale 时按取消处理', async () => {
    const account = { checked: true, available: true, loggedIn: true, userId: 'A' };
    const state = { liked: false, loaded: true, loading: false };

    const result = await performPersonalLikeFlow(SONG, {
        account,
        refreshStatus: async () => ({ ok: true }),
        getLikeState: () => state,
        loadLike: async () => {},
        toggleLike: async () => ({ ok: false, stale: true })
    });

    assert.equal(result.status, 'cancelled');
});
