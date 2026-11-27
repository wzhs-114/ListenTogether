// test/coverPalette.test.js
//
// useCoverPalette 失败/自动恢复/手动刷新/展示层失败回归（node:test，mock document/Image/fetch）。
//
// 重点：
//   1. 缓存命中 decode reject 仍必须失败，不得交付缓存 scene/src。
//   2. 两种来源都失败 → 只有一次有界自动恢复，之后明确 failed；
//      手动刷新真发起新请求（同源代理带 refresh nonce），成功后恢复。
//   3. 手动刷新绕过场景缓存/旧 inflight；旧尝试迟到失败不覆盖新结果。
//   4. 刷新失败时保留当前封面/颜色并提示，不串上一首。
//   5. 官方 metadata 失败不得当成图片失败。
//   6. 展示层 <img> 失败只认当前 src；只做一次有界恢复，之后明确 failed。
//   7. 快速切歌撤销旧重试；第三方签名 URL 永不追加参数。
import test from 'node:test';
import assert from 'node:assert/strict';
import { effectScope, nextTick, ref } from 'vue';

import { useCoverPalette } from '../src/composables/useCoverPalette.js';

const FINDME = 'V:0.3|M:d8f0e8;d8f0e8|T:30a0d0;30a0d0|B:98d8c0;98d8c0|L:70c0d0;70c0d0|R:c8e8e0;c8e8e0';

let drawCount = 0;
let createdImages = [];
let behavior = () => 'ok';       // 'ok' | 'error' | 'hang' | 'decode-error'
let fetchCalls = [];
let fetchImpl = async () => ({ ok: true, headers: { get: () => FINDME } });
let urlSeq = 0;

function uniqueUrl(prefix = 'cover') {
    urlSeq += 1;
    return `https://cdn.example/${prefix}-${urlSeq}.jpg`;
}

function restoreBrowserMocks() {
    // 由 installBrowserMocks 返回，统一在 finally 中恢复
}

function installBrowserMocks() {
    drawCount = 0;
    createdImages = [];
    behavior = () => 'ok';
    fetchCalls = [];
    fetchImpl = async () => ({ ok: true, headers: { get: () => FINDME } });

    const original = {
        document: globalThis.document,
        Image: globalThis.Image,
        getComputedStyle: globalThis.getComputedStyle,
        MutationObserver: globalThis.MutationObserver,
        fetch: globalThis.fetch
    };

    const bluePixels = new Uint8ClampedArray(64 * 64 * 4);
    for (let i = 0; i < 64 * 64; i += 1) {
        bluePixels[i * 4] = 40;
        bluePixels[i * 4 + 1] = 120;
        bluePixels[i * 4 + 2] = 200;
        bluePixels[i * 4 + 3] = 255;
    }
    const context = {
        clearRect() {},
        drawImage() { drawCount += 1; },
        getImageData() { return { data: bluePixels }; }
    };
    const canvas = { width: 0, height: 0, getContext: () => context };

    globalThis.document = {
        documentElement: {},
        createElement: (tag) => (tag === 'canvas' ? canvas : {})
    };
    globalThis.getComputedStyle = () => ({
        getPropertyValue(name) {
            return {
                '--mp-bg': '249 250 251',
                '--mp-title': '17 24 39',
                '--mp-muted': '107 114 128'
            }[name] || '';
        }
    });
    globalThis.MutationObserver = undefined;
    globalThis.fetch = (...args) => {
        fetchCalls.push(args[0]);
        return fetchImpl(...args);
    };

    class FakeImage {
        constructor() {
            this.crossOrigin = null;
            this.decoding = null;
            this.onload = null;
            this.onerror = null;
            this._src = '';
            this._mode = 'ok';
            createdImages.push(this);
        }

        get src() {
            return this._src;
        }

        set src(value) {
            this._src = value;
            if (!value) return;
            this._mode = behavior(value);
            if (this._mode === 'hang') return;
            queueMicrotask(() => {
                if (this._src !== value) return; // 已被中止/替换
                if (this._mode === 'error') {
                    if (this.onerror) this.onerror();
                } else if (this.onload) {
                    this.onload();
                }
            });
        }

        decode() {
            return this._mode === 'decode-error'
                ? Promise.reject(new Error('decode boom'))
                : Promise.resolve();
        }
    }
    globalThis.Image = FakeImage;

    return () => {
        globalThis.document = original.document;
        globalThis.Image = original.Image;
        globalThis.getComputedStyle = original.getComputedStyle;
        globalThis.MutationObserver = original.MutationObserver;
        globalThis.fetch = original.fetch;
    };
}

async function waitFor(predicate, timeoutMs = 2000) {
    const start = Date.now();
    while (!predicate()) {
        if (Date.now() - start > timeoutMs) return predicate();
        await nextTick();
        await new Promise((resolve) => setTimeout(resolve, 5));
    }
    return predicate();
}

function mountPalette(primaryUrl, proxyUrl = '', options = {}) {
    const scope = effectScope();
    const primary = ref(primaryUrl);
    const fallback = ref(proxyUrl);
    const state = scope.run(() => useCoverPalette(primary, fallback, options));
    return { scope, primary, fallback, state };
}

function delay(ms) {
    return new Promise((resolve) => setTimeout(resolve, ms));
}

test('useCoverPalette: 缓存命中 decode reject 不得交付缓存 src，必须失败回退主题', async () => {
    const restore = installBrowserMocks();
    try {
        const url = uniqueUrl('cache-hit');

        // 1) 首次成功：采样一次并写入模块级缓存
        behavior = () => 'ok';
        const firstScope = effectScope();
        const first = firstScope.run(() => useCoverPalette(ref(url), ref(''), { autoRetryDelayMs: 10 }));
        assert.ok(await waitFor(() => first.status.value === 'ok'));
        assert.equal(first.src.value, url);
        assert.ok(first.scene.value);
        assert.ok(first.palette.value);
        assert.equal(drawCount, 1, '首次应采样一次');
        firstScope.stop();

        // 2) 同 URL 命中缓存，但 decode reject：必须失败，不得交付缓存 scene/src
        behavior = () => 'decode-error';
        const secondScope = effectScope();
        const second = secondScope.run(() => useCoverPalette(ref(url), ref(''), { autoRetryDelayMs: 10 }));
        assert.ok(await waitFor(() => second.status.value === 'failed'), '一次自动恢复后仍失败');
        assert.equal(second.src.value, '', '不得交付未成功 decode 的缓存 src');
        assert.equal(second.palette.value, null);
        assert.equal(second.scene.value.source, 'theme', '应回退主题默认场景');
        assert.equal(drawCount, 1, 'decode 失败不应重新采样');
        secondScope.stop();
    } finally {
        restore();
    }
});

test('useCoverPalette: 两来源失败仅一次自动恢复后 failed，手动刷新带 nonce 成功', async () => {
    const restore = installBrowserMocks();
    try {
        const primary = uniqueUrl('fail');
        const proxy = '/api/music/cover/netease/31001';
        behavior = () => 'error';
        const { scope, state } = mountPalette(primary, proxy, { autoRetryDelayMs: 15 });

        assert.equal(state.canRefresh.value, false, 'loading/刷新中必须禁用刷新');
        assert.ok(await waitFor(() => state.status.value === 'failed'), '自动恢复后应收敛 failed');
        assert.equal(state.canRefresh.value, true, '明确 failed 后提供手动入口');
        assert.equal(state.src.value, '');
        assert.equal(state.scene.value.source, 'theme');
        // 初次尝试 2 张（主源+代理），自动恢复再 2 张，且只恢复一次。
        assert.equal(createdImages.length, 4, '只允许一次有界自动恢复');
        assert.equal(fetchCalls.length, 2, '官方色请求按尝试各一次');
        assert.equal(fetchCalls[0], proxy);
        assert.ok(fetchCalls[1].startsWith(`${proxy}?__mp_refresh=`), '自动恢复也应为新请求');

        // 网络恢复后手动刷新：必须真发新请求，不能被旧缓存/旧 inflight 吃掉。
        behavior = () => 'ok';
        state.refresh();
        assert.ok(await waitFor(() => state.status.value === 'ok'), '手动刷新应成功恢复');
        assert.equal(createdImages.length, 5, '刷新只新增一次尝试的请求');
        assert.ok(state.src.value.startsWith(`${proxy}?__mp_refresh=`), '同源代理刷新使用 nonce');
        assert.ok(state.scene.value.right);
        const lastFetch = fetchCalls[fetchCalls.length - 1];
        assert.ok(lastFetch.startsWith(`${proxy}?__mp_refresh=`), '官方色也按刷新 nonce 重新请求');
        assert.equal(state.refreshError.value, false);

        // 同一页面内再次刷新：nonce 必须不同（不能复用旧浏览器缓存 URL）
        const firstSrc = state.src.value;
        const firstNonce = firstSrc.split('__mp_refresh=')[1];
        assert.match(firstNonce, /^[a-z0-9]+-[a-z0-9]+$/, 'nonce 为会话前缀-序号');
        state.refresh();
        assert.ok(await waitFor(() => state.status.value === 'ok' && state.src.value !== firstSrc));
        const secondNonce = state.src.value.split('__mp_refresh=')[1];
        assert.notEqual(secondNonce, firstNonce, '重复刷新 nonce 不重复');
        scope.stop();
    } finally {
        restore();
    }
});

test('useCoverPalette: 手动刷新绕过场景缓存并重新采样；连点不会重复发起', async () => {
    const restore = installBrowserMocks();
    try {
        const primary = uniqueUrl('resample');
        behavior = () => 'ok';
        const { scope, state } = mountPalette(primary, '', { autoRetryDelayMs: 10 });
        assert.ok(await waitFor(() => state.status.value === 'ok'));
        assert.equal(drawCount, 1);
        assert.equal(createdImages.length, 1);

        state.refresh();
        state.refresh(); // 刷新中再点应被 canRefresh/refreshing 拦住
        assert.ok(await waitFor(() => state.status.value === 'ok' && createdImages.length === 2));
        await delay(20);
        assert.equal(createdImages.length, 2, '刷新期间连点不应重复请求');
        assert.equal(drawCount, 2, 'force 刷新跳过场景缓存并重新采样');
        assert.equal(state.src.value, primary, '第三方/直链 URL 不追加 nonce');
        scope.stop();
    } finally {
        restore();
    }
});

test('useCoverPalette: 刷新失败保留当前封面与颜色并提示，不串上一首', async () => {
    const restore = installBrowserMocks();
    try {
        const primary = uniqueUrl('keep');
        behavior = () => 'ok';
        const { scope, state } = mountPalette(primary, '', { autoRetryDelayMs: 10 });
        assert.ok(await waitFor(() => state.status.value === 'ok'));
        const sceneBefore = state.scene.value;
        const srcBefore = state.src.value;

        behavior = () => 'error';
        state.refresh();
        assert.ok(await waitFor(() => state.refreshError.value === true));
        assert.equal(state.status.value, 'ok', '刷新失败不破坏已显示封面');
        assert.equal(state.src.value, srcBefore);
        assert.equal(state.scene.value, sceneBefore, '保留本曲已成功的颜色');
        assert.equal(state.scene.value.source, 'cover');
        scope.stop();
    } finally {
        restore();
    }
});

test('useCoverPalette: 官方 metadata 失败不是图片失败', async () => {
    const restore = installBrowserMocks();
    try {
        const primary = uniqueUrl('meta');
        const proxy = '/api/music/cover/netease/31002';
        behavior = () => 'ok';
        fetchImpl = async () => { throw new Error('metadata down'); };
        const { scope, state } = mountPalette(primary, proxy, { autoRetryDelayMs: 10 });
        assert.ok(await waitFor(() => state.status.value === 'ok'));
        assert.equal(state.scene.value.officialColors, undefined);
        assert.ok(state.scene.value.right);
        await delay(20);
        assert.equal(state.status.value, 'ok');
        assert.equal(state.refreshError.value, false);
        scope.stop();
    } finally {
        restore();
    }
});

test('useCoverPalette: 展示层失败只认当前 src，并进入一次有界恢复', async () => {
    const restore = installBrowserMocks();
    try {
        const primary = uniqueUrl('display');
        behavior = () => 'ok';
        const { scope, state } = mountPalette(primary, '', { autoRetryDelayMs: 10 });
        assert.ok(await waitFor(() => state.status.value === 'ok'));
        const currentSrc = state.src.value;

        // 过期/淡出旧层的失败不能影响当前封面
        state.notifyDisplayFailure('stale-layer.jpg');
        assert.equal(state.status.value, 'ok');
        assert.equal(state.src.value, currentSrc);

        // 当前层展示失败：进入一次恢复；恢复仍失败则明确 failed（不留空白 active 层）
        behavior = () => 'error';
        state.notifyDisplayFailure(currentSrc);
        assert.equal(state.src.value, '');
        assert.ok(await waitFor(() => state.status.value === 'failed'));
        assert.equal(createdImages.length, 2, '只做一次有界展示层恢复');
        assert.equal(state.scene.value.source, 'theme');
        scope.stop();
    } finally {
        restore();
    }
});

test('useCoverPalette: 切歌撤销旧自动恢复，迟到失败不覆盖新歌', async () => {
    const restore = installBrowserMocks();
    try {
        const urlA = uniqueUrl('a');
        const urlB = uniqueUrl('b');
        behavior = (url) => (url === urlA ? 'error' : 'ok');
        const { scope, primary, state } = mountPalette(urlA, '', { autoRetryDelayMs: 40 });
        assert.ok(await waitFor(() => createdImages.length === 1), '首个来源已开始请求');

        primary.value = urlB;
        assert.ok(await waitFor(() => state.status.value === 'ok' && state.src.value === urlB));
        await delay(80); // 超过旧自动恢复延迟，旧定时器必须已被撤销
        assert.equal(state.status.value, 'ok');
        assert.equal(state.src.value, urlB);
        assert.equal(createdImages.length, 2, '旧重试不得再发请求');
        scope.stop();
    } finally {
        restore();
    }
});

test('useCoverPalette: 转场可留旧封面，但不能把旧曲配色交给桌面歌词', async () => {
    const restore = installBrowserMocks();
    try {
        const first = uniqueUrl('old-tint');
        const next = uniqueUrl('new-tint');
        behavior = () => 'ok';
        const { scope, primary, state } = mountPalette(first, '');
        assert.ok(await waitFor(() => state.status.value === 'ok'));
        const oldScene = state.scene.value;
        primary.value = next;
        assert.equal(state.scene.value, oldScene, '页面可继续使用上一张作过渡');
        assert.equal(state.currentScene.value, null, '桌面歌词立即放弃旧曲颜色');
        assert.ok(await waitFor(() => state.currentScene.value && state.src.value === next));
        scope.stop();
    } finally {
        restore();
    }
});

test('useCoverPalette: 无曲/无图时不可刷新且保持 idle', async () => {
    const restore = installBrowserMocks();
    try {
        const { scope, state } = mountPalette('', '', { autoRetryDelayMs: 10 });
        await delay(20);
        assert.equal(state.status.value, 'idle');
        assert.equal(state.canRefresh.value, false);
        assert.equal(state.refreshing.value, false);
        state.refresh(); // 无源必须是 no-op，不发请求
        await delay(20);
        assert.equal(createdImages.length, 0);
        assert.equal(state.status.value, 'idle');
        scope.stop();
    } finally {
        restore();
    }
});

test('useCoverPalette: nonce 只用于本项目同源代理，第三方签名 URL 原样请求', async () => {
    const restore = installBrowserMocks();
    try {
        const primary = `${uniqueUrl('signed')}?sig=abc&expires=1`;
        const proxy = '/api/music/cover/netease/31003';
        behavior = (url) => (url.startsWith('/api/music/cover/') ? 'error' : 'ok');
        const { scope, state } = mountPalette(primary, proxy, { autoRetryDelayMs: 10 });
        assert.ok(await waitFor(() => state.status.value === 'ok'));
        assert.equal(state.src.value, primary, '首轮主源成功');

        state.refresh();
        assert.ok(await waitFor(() => state.status.value === 'ok' && createdImages.length === 3));
        // 刷新时先请求带 nonce 的同源代理，失败后回退原始签名 URL（绝不改参数）
        assert.ok(createdImages[1].src.startsWith(`${proxy}?__mp_refresh=`));
        assert.equal(createdImages[2].src, primary, '第三方签名 URL 不得追加参数');
        assert.equal(state.src.value, primary);
        scope.stop();
    } finally {
        restore();
    }
});
