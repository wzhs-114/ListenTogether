import test from 'node:test';
import assert from 'node:assert/strict';

import {
    PERSONAL_UNAVAILABLE_MESSAGE,
    isNumericMusicId,
    isPersonalLikeSupported,
    isQrExpiredCode,
    isQrSuccessPayload,
    personalLikeKey
} from '../src/utils/personal.js';
import { localAccountApi } from '../src/api/localAccount.js';

test('personal: 仅网易云数字 id 支持个人收藏', () => {
    assert.equal(isNumericMusicId({ id: '123456' }), true);
    assert.equal(isNumericMusicId({ id: 123456 }), true);
    assert.equal(isNumericMusicId({ id: 'abc' }), false);
    assert.equal(isNumericMusicId({ id: 'music-1' }), false);

    assert.equal(isPersonalLikeSupported({ platform: 'netease', id: '123' }), true);
    assert.equal(isPersonalLikeSupported({ platform: 'bilibili', id: '123' }), false);
    assert.equal(isPersonalLikeSupported({ platform: 'netease', id: 'abc' }), false);
});

test('personal: 点赞缓存 key 按平台 + 曲目 id，切歌不会串状态', () => {
    assert.equal(personalLikeKey({ platform: 'netease', id: '1' }), 'netease:1');
    assert.equal(personalLikeKey({ platform: 'netease', id: '2' }), 'netease:2');
    assert.notEqual(personalLikeKey({ platform: 'netease', id: '1' }), personalLikeKey({ platform: 'netease', id: '2' }));
});

test('personal: 扫码状态辅助判断', () => {
    assert.equal(isQrExpiredCode(800), true);
    assert.equal(isQrExpiredCode('800'), true);
    assert.equal(isQrExpiredCode(801), false);
    assert.equal(isQrSuccessPayload({ code: 803 }), true);
    assert.equal(isQrSuccessPayload({ code: 802, account: { nickname: 'n' } }), true);
    assert.equal(isQrSuccessPayload({ code: 801 }), false);
});

test('localAccountApi: 使用独立 fetch + 同源绝对路径，不发送房间/管理员凭据', async () => {
    const originalFetch = globalThis.fetch;
    const calls = [];
    globalThis.fetch = async (url, options) => {
        calls.push({ url, options });
        if (url.startsWith('/local-account/like?id=')) {
            return { ok: true, status: 200, json: async () => ({ liked: true }) };
        }
        return { ok: true, status: 200, json: async () => ({ liked: true }) };
    };

    try {
        const result = await localAccountApi.getLike(42);
        assert.equal(result.liked, true);
        assert.equal(calls[0].url, '/local-account/like?id=42');
        assert.equal(calls[0].options.credentials, 'same-origin');
        assert.equal(calls[0].options.method, 'GET');
        assert.equal(calls[0].options.headers, undefined);

        await localAccountApi.setLike('42', true);
        assert.equal(calls[1].url, '/local-account/like');
        assert.equal(calls[1].options.method, 'POST');
        assert.equal(calls[1].options.credentials, 'same-origin');
        assert.deepEqual(calls[1].options.headers, { 'Content-Type': 'application/json' });
        assert.deepEqual(JSON.parse(calls[1].options.body), { id: '42', liked: true });

        for (const call of calls) {
            const headers = call.options.headers || {};
            assert.equal('X-Admin-Password' in headers, false);
            assert.equal('room-password' in headers, false);
        }
    } finally {
        globalThis.fetch = originalFetch;
    }
});

test('localAccountApi: 非 gateway 404 返回约定的简洁提示', async () => {
    const originalFetch = globalThis.fetch;
    globalThis.fetch = async () => ({
        ok: false,
        status: 404,
        json: async () => ({ message: 'not found' })
    });

    try {
        await assert.rejects(
            () => localAccountApi.status(),
            (error) => error.status === 404 && error.message === PERSONAL_UNAVAILABLE_MESSAGE
        );
    } finally {
        globalThis.fetch = originalFetch;
    }
});
