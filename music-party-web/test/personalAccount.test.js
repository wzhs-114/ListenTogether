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

test('personalAccount: 二维码过期/无凭证等终止状态保留可见反馈并停止轮询', async () => {
    const store = freshStore();
    localAccountApi.status = async () => ({ loggedIn: false, nickname: '', userId: '' });
    localAccountApi.startQr = async () => ({ image: 'data:image/png;base64,AA==', message: '请扫码' });
    localAccountApi.cancelQr = async () => null;

    try {
        await store.refreshStatus();
        for (const payload of [
            { code: 800, kind: 'expired', message: '二维码已过期，请刷新后重试' },
            { code: 800, kind: 'no_credential', message: '已扫码授权，但网易云未返回有效登录凭证，未保存，请重新扫码' },
            { code: 800, kind: 'verify_failed', message: '已扫码授权，但账号核验失败，未保存，原账号保持不变；请重新扫码' },
            { code: 800, kind: 'save_failed', message: '登录成功但保存失败，原账号保持不变' }
        ]) {
            await store.startQr();
            assert.equal(store.qrActive, true);
            localAccountApi.pollQr = async () => payload;
            await store.pollQrOnce();
            assert.equal(store.qrActive, false);
            assert.equal(store.qrFailed, true, payload.kind);
            assert.equal(store.qrImage, '');
            assert.equal(store.qrMessage, payload.message);
        }
    } finally {
        resetApi();
    }
});

test('personalAccount: 网络异常保持二维码与轮询并可继续重试', async () => {
    const store = freshStore();
    localAccountApi.status = async () => ({ loggedIn: false, nickname: '', userId: '' });
    localAccountApi.startQr = async () => ({ image: 'data:image/png;base64,AA==', message: '请扫码' });
    localAccountApi.pollQr = async () => ({ code: 0, kind: 'network', message: '网易云接口暂时无响应，请检查网络后重试；正在重试' });

    try {
        await store.refreshStatus();
        await store.startQr();
        await store.pollQrOnce();
        assert.equal(store.qrActive, true);
        assert.equal(store.qrFailed, false);
        assert.match(store.qrMessage, /网络|重试/);
    } finally {
        resetApi();
    }
});

test('personalAccount: 同账号重扫给出明确成功反馈', async () => {
    const store = freshStore();
    localAccountApi.status = async () => ({ loggedIn: true, nickname: 'A', userId: '1' });
    localAccountApi.startQr = async () => ({ image: 'data:image/png;base64,AA==', message: '请扫码' });

    try {
        await store.refreshStatus();
        await store.startQr();
        localAccountApi.pollQr = async () => ({
            code: 803,
            kind: 'success',
            message: '登录成功，个人账号已保存',
            account: { nickname: 'A', userId: 1 }
        });
        await store.pollQrOnce();
        assert.equal(store.qrActive, false);
        assert.equal(store.qrMessage, '');
        assert.match(store.qrNotice, /同一网易云账号/);
        assert.equal(store.loggedIn, true);
        assert.equal(store.userId, '1');
    } finally {
        resetApi();
    }
});

test('personalAccount: 切换到不同账号更新身份与提示', async () => {
    const store = freshStore();
    localAccountApi.status = async () => ({ loggedIn: true, nickname: 'A', userId: '1' });
    localAccountApi.startQr = async () => ({ image: 'data:image/png;base64,AA==', message: '请扫码' });

    try {
        await store.refreshStatus();
        await store.startQr();
        localAccountApi.pollQr = async () => ({
            code: 803,
            kind: 'success',
            message: '登录成功，个人账号已保存',
            account: { nickname: 'B', userId: 2 }
        });
        await store.pollQrOnce();
        assert.match(store.qrNotice, /已登录 B/);
        assert.equal(store.userId, '2');
        assert.equal(store.nickname, 'B');
    } finally {
        resetApi();
    }
});

test('personalAccount: 失败后可手动刷新出新二维码', async () => {
    const store = freshStore();
    localAccountApi.status = async () => ({ loggedIn: false, nickname: '', userId: '' });
    let calls = 0;
    localAccountApi.startQr = async () => {
        calls += 1;
        return { image: `data:image/png;base64,AA==`, message: `请扫码-${calls}` };
    };
    localAccountApi.pollQr = async () => ({ code: 800, kind: 'expired', message: '二维码已过期，请刷新后重试' });

    try {
        await store.refreshStatus();
        await store.startQr();
        await store.pollQrOnce();
        assert.equal(store.qrFailed, true);

        const result = await store.startQr();
        assert.equal(result.ok, true);
        assert.equal(store.qrFailed, false);
        assert.equal(store.qrActive, true);
        assert.equal(store.qrMessage, '请扫码-2');
        assert.equal(calls, 2);
    } finally {
        resetApi();
    }
});

test('personalAccount: 慢速取码期间关闭设置仍通知后端取消，迟到结果不回显', async () => {
    const store = freshStore();
    const start = deferred();
    let cancelCalls = 0;
    localAccountApi.status = async () => ({ loggedIn: false, nickname: '', userId: '' });
    localAccountApi.startQr = () => start.promise;
    localAccountApi.cancelQr = async () => { cancelCalls += 1; };

    try {
        await store.refreshStatus();
        const pending = store.startQr();
        assert.equal(store.qrLoading, true);
        await store.cancelQr();
        assert.equal(cancelCalls, 1);

        start.resolve({ image: 'data:image/png;base64,AA==', message: '请扫码' });
        const result = await pending;
        assert.equal(result.stale, true);
        assert.equal(store.qrActive, false);
        assert.equal(store.qrFailed, false);
        assert.equal(store.qrImage, '');
    } finally {
        resetApi();
    }
});

test('personalAccount: 连续网络失败后停止重试并提示刷新', async () => {
    const store = freshStore();
    localAccountApi.status = async () => ({ loggedIn: false, nickname: '', userId: '' });
    localAccountApi.startQr = async () => ({ image: 'data:image/png;base64,AA==', message: '请扫码' });
    localAccountApi.pollQr = async () => ({ code: 0, kind: 'network', message: '网络异常，正在重试' });

    try {
        await store.refreshStatus();
        await store.startQr();
        for (let i = 0; i < 3; i += 1) await store.pollQrOnce();
        assert.equal(store.qrActive, false);
        assert.equal(store.qrFailed, true);
        assert.match(store.qrMessage, /刷新二维码/);
    } finally {
        resetApi();
    }
});
