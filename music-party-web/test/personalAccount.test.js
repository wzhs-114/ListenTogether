import test from 'node:test';
import assert from 'node:assert/strict';
import { createPinia, setActivePinia } from 'pinia';

import { usePersonalAccountStore } from '../src/stores/personalAccount.js';
import { localAccountApi } from '../src/api/localAccount.js';

const ORIGINAL_API = { ...localAccountApi };

function resetApi() {
    Object.assign(localAccountApi, ORIGINAL_API);
}

function freshStore() {
    setActivePinia(createPinia());
    return usePersonalAccountStore();
}

function deferred() {
    let resolve;
    let reject;
    const promise = new Promise((res, rej) => {
        resolve = res;
        reject = rej;
    });
    return { promise, resolve, reject };
}

const NETEASE_SONG = { platform: 'netease', id: '123456' };

test('personalAccount: logout 失败保留已登录状态并明确回报', async () => {
    const store = freshStore();
    localAccountApi.status = async () => ({ loggedIn: true, nickname: 'A', userId: '1' });
    localAccountApi.logout = async () => {
        throw Object.assign(new Error('服务暂不可用'), { status: 500 });
    };

    try {
        await store.refreshStatus();
        assert.equal(store.loggedIn, true);

        const result = await store.logout();
        assert.equal(result.ok, false);
        assert.equal(result.message, '服务暂不可用');
        assert.equal(store.loggedIn, true);
        assert.equal(store.nickname, 'A');
    } finally {
        resetApi();
    }
});

test('personalAccount: 取消二维码后旧 803 响应不能重新登录', async () => {
    const store = freshStore();
    const poll = deferred();
    localAccountApi.status = async () => ({ loggedIn: false, nickname: '', userId: '' });
    localAccountApi.startQr = async () => ({ image: 'data:image/png;base64,AA==', message: '请扫码' });
    localAccountApi.pollQr = () => poll.promise;
    localAccountApi.cancelQr = async () => null;

    try {
        await store.refreshStatus();
        await store.startQr();
        assert.equal(store.qrActive, true);

        const pending = store.pollQrOnce();
        await Promise.resolve();
        await store.cancelQr();
        poll.resolve({ code: 803, account: { nickname: 'B', userId: '2' } });
        await pending;

        assert.equal(store.loggedIn, false);
        assert.equal(store.userId, '');
    } finally {
        resetApi();
    }
});

test('personalAccount: 首次 GET like 失败时状态未知，不直接 POST true', async () => {
    const store = freshStore();
    let setLikeCalls = 0;
    localAccountApi.status = async () => ({ loggedIn: true, nickname: 'A', userId: '1' });
    localAccountApi.getLike = async () => {
        throw Object.assign(new Error('读取失败'), { status: 500 });
    };
    localAccountApi.setLike = async () => {
        setLikeCalls += 1;
        return { liked: true };
    };

    try {
        await store.refreshStatus();
        await store.loadLike(NETEASE_SONG);
        const state = store.getLikeState(NETEASE_SONG);
        assert.equal(state.loaded, false);

        const result = await store.toggleLike(NETEASE_SONG);
        assert.equal(result.ok, false);
        assert.equal(setLikeCalls, 0);
    } finally {
        resetApi();
    }
});

test('personalAccount: 换账号后旧 like 响应不能写入新账号缓存', async () => {
    const store = freshStore();
    const setLike = deferred();
    let statusAccount = { loggedIn: true, nickname: 'A', userId: '1' };
    localAccountApi.status = async () => statusAccount;
    localAccountApi.getLike = async () => ({ liked: false });
    localAccountApi.setLike = () => setLike.promise;

    try {
        await store.refreshStatus();
        await store.loadLike(NETEASE_SONG);
        const pending = store.toggleLike(NETEASE_SONG);

        statusAccount = { loggedIn: true, nickname: 'B', userId: '2' };
        await store.refreshStatus();
        setLike.resolve({ liked: true });
        const result = await pending;

        assert.equal(result.ok, false);
        assert.equal(store.userId, '2');
        assert.equal(store.likeStates?.['netease:123456']?.liked, undefined);
    } finally {
        resetApi();
    }
});

test('personalAccount: logout 成功后才清空身份与收藏缓存', async () => {
    const store = freshStore();
    localAccountApi.status = async () => ({ loggedIn: true, nickname: 'A', userId: '1' });
    localAccountApi.getLike = async () => ({ liked: true });
    localAccountApi.logout = async () => null;

    try {
        await store.refreshStatus();
        await store.loadLike(NETEASE_SONG);
        assert.equal(store.getLikeState(NETEASE_SONG).liked, true);

        const result = await store.logout();
        assert.equal(result.ok, true);
        assert.equal(store.loggedIn, false);
        assert.deepEqual(store.likeStates, {});
    } finally {
        resetApi();
    }
});
