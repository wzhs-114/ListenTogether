// test/coverLoader.test.js
//
// 封面加载/decode 测试（node:test，注入假 Image，不依赖浏览器）。
// 重点：decode reject 必须让整个加载失败；否则缓存命中时会把半解码图片
// 当成可用图，失败回退也不会触发。
import test from 'node:test';
import assert from 'node:assert/strict';

import { loadCoverImage, nextCoverRefreshNonce } from '../src/utils/coverLoader.js';

/**
 * 假 Image：设置 src 后按选项触发 onload/onerror/静默（超时）。
 * decode 由用例注入，便于精确验证 resolve/reject 分支。
 */
function makeFakeImage({ decode, load = 'async', fail = false } = {}) {
    const image = {
        crossOrigin: null,
        decoding: null,
        onload: null,
        onerror: null,
        decode,
        srcValue: ''
    };
    Object.defineProperty(image, 'src', {
        get() {
            return image.srcValue;
        },
        set(value) {
            image.srcValue = value;
            if (!value || load === 'none') return;
            if (fail) {
                queueMicrotask(() => { if (image.onerror) image.onerror(); });
            } else {
                queueMicrotask(() => { if (image.onload) image.onload(); });
            }
        }
    });
    return image;
}

test('loadCoverImage: decode reject 必须 reject（不能当成功）', async () => {
    const image = makeFakeImage({
        decode: () => Promise.reject(new Error('decode boom'))
    });
    await assert.rejects(
        loadCoverImage('cover-a.jpg', { createImage: () => image, timeoutMs: 1000 }),
        /decode boom/
    );
});

test('loadCoverImage: decode resolve 后 resolve 图片', async () => {
    const image = makeFakeImage({ decode: () => Promise.resolve() });
    const loaded = await loadCoverImage('cover-b.jpg', { createImage: () => image, timeoutMs: 1000 });
    assert.equal(loaded, image);
    assert.equal(image.crossOrigin, 'anonymous');
    assert.equal(image.decoding, 'async');
});

test('loadCoverImage: 没有 decode 能力时按 onload 成功', async () => {
    const image = makeFakeImage();
    const loaded = await loadCoverImage('cover-c.jpg', { createImage: () => image, timeoutMs: 1000 });
    assert.equal(loaded, image);
});

test('loadCoverImage: 图片加载失败 reject', async () => {
    const image = makeFakeImage({ fail: true, decode: () => Promise.resolve() });
    await assert.rejects(
        loadCoverImage('cover-d.jpg', { createImage: () => image, timeoutMs: 1000 }),
        /load failed/
    );
});

test('loadCoverImage: 超时 reject，且不会把超时当成功', async () => {
    const image = makeFakeImage({ load: 'none', decode: () => Promise.resolve() });
    await assert.rejects(
        loadCoverImage('cover-e.jpg', { createImage: () => image, timeoutMs: 25 }),
        /timeout/
    );
});

test('loadCoverImage: createImage 抛错时 reject', async () => {
    await assert.rejects(
        loadCoverImage('cover-f.jpg', {
            createImage: () => { throw new Error('no image'); },
            timeoutMs: 1000
        }),
        /no image/
    );
});

test('loadCoverImage: AbortSignal 中止立即拒绝并清理回调/定时器', async () => {
    const image = makeFakeImage({ load: 'none', decode: () => Promise.resolve() });
    const controller = new AbortController();
    const pending = loadCoverImage('cover-g.jpg', {
        createImage: () => image,
        timeoutMs: 1000,
        signal: controller.signal
    });
    controller.abort();
    await assert.rejects(pending, (error) => error && error.name === 'AbortError');
    assert.equal(image.onload, null, '中止后必须清理 onload');
    assert.equal(image.onerror, null, '中止后必须清理 onerror');
});

test('loadCoverImage: 已中止 signal 不创建 Image 直接拒绝', async () => {
    const controller = new AbortController();
    controller.abort();
    let created = 0;
    await assert.rejects(
        loadCoverImage('cover-h.jpg', {
            createImage: () => { created += 1; return makeFakeImage(); },
            signal: controller.signal
        }),
        (error) => error && error.name === 'AbortError'
    );
    assert.equal(created, 0, '已中止时不应再创建 Image');
});

test('nextCoverRefreshNonce: 会话前缀 + 单调序号，整页内唯一且有界', () => {
    const first = nextCoverRefreshNonce();
    const second = nextCoverRefreshNonce();
    assert.notEqual(first, second, '每次刷新 nonce 必须不同');
    assert.match(first, /^[a-z0-9]+-[a-z0-9]+$/, '格式为 日期/随机前缀-序号');
    const prefix = first.slice(0, first.lastIndexOf('-'));
    assert.ok(prefix.length >= 8 && prefix.length <= 24, `前缀长度有界: ${prefix.length}`);
    assert.ok(second.startsWith(`${prefix}-`), '同一页面共享会话前缀');
    assert.notEqual(first.slice(first.lastIndexOf('-') + 1), second.slice(second.lastIndexOf('-') + 1));
    assert.ok(first.length <= 40 && second.length <= 40, 'nonce 总长度有界');
});
