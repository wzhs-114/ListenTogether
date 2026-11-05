// test/officialCoverColors.test.js
//
// 官方封面分区颜色（X-MP-Cover-Colors）数据链路测试：
//   - 严格解析 domain/custom 完整五分区；缺失/重复/未知/坏值一律 null；
//   - 只读深拷贝，scene 挂载不改变普通 buildScene RGB；
//   - 仅同源网易云封面代理可读，B 站/任意 URL 不发起请求；
//   - loader：LRU、并发去重、失败/超时永不 reject、不同 URL 不串色；
//   - useCoverPalette：header 到达后附 scene.officialColors；迟到响应不覆盖新歌；
//     header 缺失/失败/超时不影响封面正常显示（用注入的 Image/canvas/fetch）。
import test from 'node:test';
import assert from 'node:assert/strict';
import { effectScope, nextTick, ref } from 'vue';

import {
    OFFICIAL_COLORS_HEADER,
    cloneOfficialColors,
    createOfficialCoverColorsLoader,
    isOfficialCoverColorsUrl,
    parseOfficialCoverColors
} from '../src/utils/officialCoverColors.js';
import {
    buildScene,
    cloneScene,
    sampleCoverRegions
} from '../src/utils/scenePalette.js';
import { useCoverPalette } from '../src/composables/useCoverPalette.js';

const FINDME = 'V:0.3|M:d8f0e8;d8f0e8|T:30a0d0;30a0d0|B:98d8c0;98d8c0|L:70c0d0;70c0d0|R:c8e8e0;c8e8e0';
const OBSERVING = 'V:0.3|M:d0e868;d0e868|T:d0e888;d0e888|B:d0e888;d0e888|L:e8f0c0;e8f0c0|R:f8f8f8;d0e880';

function fillScenePixels() {
    const W = 64;
    const H = 64;
    const pixels = new Uint8ClampedArray(W * H * 4);
    for (let i = 0; i < W * H; i += 1) {
        pixels[i * 4] = 200;
        pixels[i * 4 + 1] = 180;
        pixels[i * 4 + 2] = 160;
        pixels[i * 4 + 3] = 255;
    }
    return { pixels, W, H };
}

function parseOrThrow(raw) {
    const colors = parseOfficialCoverColors(raw);
    assert.ok(colors, `应能解析 ${raw}`);
    return colors;
}

test('解析 Find Me 官方头：五分区 domain/custom 完整且互不混淆', () => {
    const colors = parseOrThrow(FINDME);
    assert.equal(colors.version, '0.3');
    assert.deepEqual(colors.dominant, {
        domain: { r: 216, g: 240, b: 232 },
        custom: { r: 216, g: 240, b: 232 }
    });
    assert.deepEqual(colors.top, { domain: { r: 48, g: 160, b: 208 }, custom: { r: 48, g: 160, b: 208 } });
    assert.deepEqual(colors.bottom, { domain: { r: 152, g: 216, b: 192 }, custom: { r: 152, g: 216, b: 192 } });
    assert.deepEqual(colors.left, { domain: { r: 112, g: 192, b: 208 }, custom: { r: 112, g: 192, b: 208 } });
    assert.deepEqual(colors.right, { domain: { r: 200, g: 232, b: 224 }, custom: { r: 200, g: 232, b: 224 } });
    assert.ok(Object.isFrozen(colors));
    assert.ok(Object.isFrozen(colors.dominant.domain));
});

test('解析观察封面官方头：右缘 domain/custom 不同，两套都完整保留', () => {
    const colors = parseOrThrow(OBSERVING);
    assert.deepEqual(colors.dominant.custom, { r: 208, g: 232, b: 104 });
    assert.deepEqual(colors.right.domain, { r: 248, g: 248, b: 248 });
    assert.deepEqual(colors.right.custom, { r: 208, g: 232, b: 128 });
    assert.notDeepEqual(colors.right.domain, colors.right.custom);
    assert.deepEqual(colors.top.domain, colors.top.custom);
    assert.deepEqual(colors.bottom.domain, colors.bottom.custom);
});

test('严格拒绝缺失/重复/未知/坏值/空白/超长头', () => {
    const invalid = [
        null,
        undefined,
        123,
        '',
        'V:0.3',
        'V:0.2|M:d8f0e8;d8f0e8|T:30a0d0;30a0d0|B:98d8c0;98d8c0|L:70c0d0;70c0d0|R:c8e8e0;c8e8e0',
        FINDME.replace('|R:', '|S:'),
        FINDME + '|S:000000;000000',
        FINDME.replace('|R:c8e8e0;c8e8e0', ''),
        FINDME.replace('M:d8f0e8;d8f0e8', 'M:d8f0e8;d8f0e8|M:d8f0e8;d8f0e8'),
        FINDME.replace('M:d8f0e8;d8f0e8', 'M:d8f0e8'),
        FINDME.replace('M:d8f0e8;d8f0e8', 'M:d8f0e;d8f0e8'),
        FINDME.replace('M:d8f0e8;d8f0e8', 'M:d8f0e8;d8f0e'),
        FINDME.replace('M:d8f0e8;d8f0e8', 'M:d8f0g8;d8f0e8'),
        FINDME.replace('M:d8f0e8;d8f0e8', 'M:d8f0e8; d8f0e8'),
        FINDME + '\n',
        ' ' + FINDME,
        FINDME + '|',
        'V:0.3|M:' + 'A'.repeat(600) + '|T:30a0d0;30a0d0|B:98d8c0;98d8c0|L:70c0d0;70c0d0|R:c8e8e0;c8e8e0',
        'V:0.3.1|M:d8f0e8;d8f0e8|T:30a0d0;30a0d0|B:98d8c0;98d8c0|L:70c0d0;70c0d0|R:c8e8e0;c8e8e0'
    ];
    for (const raw of invalid) {
        assert.equal(parseOfficialCoverColors(raw), null, `应拒绝 ${String(raw).slice(0, 40)}`);
    }
});

test('只读深拷贝：修改 clone 不影响原对象与缓存值', () => {
    const colors = parseOrThrow(FINDME);
    const clone = cloneOfficialColors(colors);
    assert.deepEqual(clone, colors);
    assert.notEqual(clone, colors);
    assert.notEqual(clone.right, colors.right);
    assert.ok(Object.isFrozen(clone));
    assert.ok(Object.isFrozen(clone.right.custom));
    assert.deepEqual(colors.right.custom, { r: 200, g: 232, b: 224 });
});

test('仅同源网易云封面代理可读：B 站/绝对 URL/伪造路径全部拒绝', () => {
    assert.equal(isOfficialCoverColorsUrl('/api/music/cover/netease/3455088181'), true);
    assert.equal(isOfficialCoverColorsUrl('/api/music/cover/netease/abc_DEF-1'), true);
    for (const url of [
        '/api/music/cover/bilibili/123',
        '/api/music/cover/netease/',
        '/api/music/cover/netease/1/2',
        '/api/music/cover/netease/1?x=1',
        'https://evil.example/api/music/cover/netease/1',
        '//evil.example/api/music/cover/netease/1',
        'http://127.0.0.1/api/music/cover/netease/1',
        '/api/music/cover/netease/%2Fetc',
        ''
    ]) {
        assert.equal(isOfficialCoverColorsUrl(url), false, `应拒绝 ${url}`);
    }
});

test('loader：合法头解析、缺头/坏头/失败/超时都返回 null 且不 reject、默认同源 GET', async () => {
    const calls = [];
    const loader = createOfficialCoverColorsLoader({
        timeoutMs: 40,
        fetchImpl: async (url, init) => {
            calls.push({ url, init });
            return {
                ok: true,
                headers: { get: (name) => (name === OFFICIAL_COLORS_HEADER ? FINDME : null) }
            };
        }
    });
    const colors = await loader.request('/api/music/cover/netease/11001');
    assert.deepEqual(colors, parseOrThrow(FINDME));
    assert.equal(calls.length, 1);
    assert.equal(calls[0].init.method, 'GET');
    assert.equal(calls[0].init.credentials, 'same-origin');
    assert.equal(loader.get('/api/music/cover/netease/11001'), colors);

    const missing = createOfficialCoverColorsLoader({
        timeoutMs: 40,
        fetchImpl: async () => ({ ok: true, headers: { get: () => null } })
    });
    assert.equal(await missing.request('/api/music/cover/netease/11002'), null);

    const broken = createOfficialCoverColorsLoader({
        timeoutMs: 40,
        fetchImpl: async () => ({ ok: true, headers: { get: () => 'garbage' } })
    });
    assert.equal(await broken.request('/api/music/cover/netease/11003'), null);

    const failing = createOfficialCoverColorsLoader({
        timeoutMs: 40,
        fetchImpl: async () => { throw new Error('network down'); }
    });
    assert.equal(await failing.request('/api/music/cover/netease/11004'), null);

    const nonOk = createOfficialCoverColorsLoader({
        timeoutMs: 40,
        fetchImpl: async () => ({ ok: false, headers: { get: () => FINDME } })
    });
    assert.equal(await nonOk.request('/api/music/cover/netease/11005'), null);

    // 无 fetch 或非目标 URL 也不发请求、不报错
    const noFetch = createOfficialCoverColorsLoader({ fetchImpl: null });
    const originalFetch = globalThis.fetch;
    globalThis.fetch = undefined;
    try {
        assert.equal(await noFetch.request('/api/music/cover/netease/11006'), null);
    } finally {
        globalThis.fetch = originalFetch;
    }
    let bilibiliCalls = 0;
    const bilibili = createOfficialCoverColorsLoader({
        fetchImpl: async () => { bilibiliCalls += 1; return { ok: true, headers: { get: () => FINDME } }; }
    });
    assert.equal(await bilibili.request('/api/music/cover/bilibili/1'), null);
    assert.equal(await bilibili.request('https://evil.example/x'), null);
    assert.equal(bilibiliCalls, 0);
});

test('loader：超时不阻塞线程、并发去重、LRU<=2 淘汰最旧', async () => {
    let resolveSlow;
    const slow = createOfficialCoverColorsLoader({
        timeoutMs: 25,
        fetchImpl: () => new Promise((resolve) => { resolveSlow = resolve; })
    });
    const started = Date.now();
    const timedOut = await slow.request('/api/music/cover/netease/12001');
    assert.equal(timedOut, null);
    assert.ok(Date.now() - started < 500, '超时应有界返回');
    if (resolveSlow) resolveSlow({ ok: true, headers: { get: () => FINDME } });

    let fetchCount = 0;
    let release;
    const dedupe = createOfficialCoverColorsLoader({
        timeoutMs: 200,
        fetchImpl: () => {
            fetchCount += 1;
            return new Promise((resolve) => { release = resolve; });
        }
    });
    const p1 = dedupe.request('/api/music/cover/netease/12002');
    const p2 = dedupe.request('/api/music/cover/netease/12002');
    assert.equal(fetchCount, 1, '同 URL 并发只发一次请求');
    release({ ok: true, headers: { get: () => FINDME } });
    assert.deepEqual(await p1, await p2);

    let lruCalls = 0;
    const lru = createOfficialCoverColorsLoader({
        limit: 2,
        timeoutMs: 200,
        fetchImpl: async () => {
            lruCalls += 1;
            return { ok: true, headers: { get: () => FINDME } };
        }
    });
    await lru.request('/api/music/cover/netease/13001');
    await lru.request('/api/music/cover/netease/13002');
    await lru.request('/api/music/cover/netease/13003');
    assert.equal(lru.size, 2);
    await lru.request('/api/music/cover/netease/13001');
    assert.equal(lruCalls, 4, '最旧条目被淘汰后重新请求');
});

test('scene 挂载 officialColors 不改变普通 buildScene RGB，cloneScene 深拷贝保留', () => {
    const { pixels, W, H } = fillScenePixels();
    const scene = buildScene(sampleCoverRegions(pixels, W, H));
    assert.ok(scene);
    const before = {
        left: structuredClone(scene.left),
        right: structuredClone(scene.right),
        title: structuredClone(scene.title),
        muted: structuredClone(scene.muted),
        raw: structuredClone(scene.raw),
        contrast: structuredClone(scene.contrast)
    };
    scene.officialColors = parseOrThrow(FINDME);
    assert.deepEqual(scene.left, before.left);
    assert.deepEqual(scene.right, before.right);
    assert.deepEqual(scene.title, before.title);
    assert.deepEqual(scene.muted, before.muted);
    assert.deepEqual(scene.raw, before.raw);
    assert.deepEqual(scene.contrast, before.contrast);

    const cloned = cloneScene(scene);
    assert.deepEqual(cloned.officialColors, scene.officialColors);
    assert.notEqual(cloned.officialColors, scene.officialColors);
    assert.ok(Object.isFrozen(cloned.officialColors.right.custom));
});

// ---------------------------------------------------------------------------
// useCoverPalette 集成（注入 Image/canvas/fetch，无真实浏览器）
// ---------------------------------------------------------------------------

const HDR = { get: (name) => (name === OFFICIAL_COLORS_HEADER ? FINDME : null) };

function installBrowserStubs() {
    const original = {
        document: globalThis.document,
        Image: globalThis.Image,
        fetch: globalThis.fetch,
        MutationObserver: globalThis.MutationObserver
    };
    const pixels = new Uint8ClampedArray(64 * 64 * 4);
    for (let i = 0; i < 64 * 64; i += 1) {
        pixels[i * 4] = 200;
        pixels[i * 4 + 1] = 180;
        pixels[i * 4 + 2] = 160;
        pixels[i * 4 + 3] = 255;
    }
    const context = {
        clearRect() {},
        drawImage() {},
        getImageData: () => ({ data: pixels })
    };
    globalThis.document = {
        createElement: (tag) => (tag === 'canvas'
            ? { width: 0, height: 0, getContext: () => context }
            : {}),
        documentElement: {}
    };
    globalThis.MutationObserver = undefined;
    globalThis.Image = class {
        constructor() {
            this.naturalWidth = 3000;
            this.naturalHeight = 3000;
            this.complete = false;
        }
        set src(value) {
            this._src = value;
            this.complete = true;
            queueMicrotask(() => { if (this.onload) this.onload(); });
        }
        get src() { return this._src; }
        decode() { return Promise.resolve(); }
    };
    return () => {
        globalThis.document = original.document;
        globalThis.Image = original.Image;
        globalThis.fetch = original.fetch;
        globalThis.MutationObserver = original.MutationObserver;
    };
}

async function waitFor(predicate, timeoutMs = 1200) {
    const started = Date.now();
    while (Date.now() - started < timeoutMs) {
        if (predicate()) return true;
        await nextTick();
        await new Promise((resolve) => setTimeout(resolve, 5));
    }
    return predicate();
}

function mountPalette(proxyUrl, primaryUrl = '') {
    const scope = effectScope();
    const primary = ref(primaryUrl);
    const fallback = ref(proxyUrl);
    const state = scope.run(() => useCoverPalette(primary, fallback));
    return { scope, primary, fallback, state };
}

function deferred() {
    let resolve;
    const promise = new Promise((res) => { resolve = res; });
    return { promise, resolve };
}

test('useCoverPalette：网易云 header 到达后 scene.officialColors 挂载，普通 RGB 保留', async () => {
    const restore = installBrowserStubs();
    try {
        const calls = [];
        globalThis.fetch = async (url, init) => {
            calls.push({ url, init });
            return { ok: true, headers: HDR };
        };
        const proxy = '/api/music/cover/netease/21001';
        const { scope, state } = mountPalette(proxy);
        assert.ok(await waitFor(() => state.status.value === 'ok'), '封面应先正常显示');
        assert.ok(await waitFor(() => !!state.scene.value?.officialColors), '官方颜色应挂载到 scene');
        assert.deepEqual(state.scene.value.officialColors, parseOrThrow(FINDME));
        assert.equal(calls.length, 1);
        assert.equal(calls[0].url, proxy);
        assert.equal(calls[0].init.credentials, 'same-origin');
        assert.ok(state.scene.value.right, '普通 RGB 仍存在');
        scope.stop();
    } finally {
        restore();
    }
});

test('useCoverPalette：header 缺失/请求失败时封面照常显示，无 officialColors', async () => {
    const restore = installBrowserStubs();
    try {
        globalThis.fetch = async () => ({ ok: true, headers: { get: () => null } });
        const missing = mountPalette('/api/music/cover/netease/22001');
        assert.ok(await waitFor(() => missing.state.status.value === 'ok'));
        assert.equal(missing.state.scene.value.officialColors, undefined);
        missing.scope.stop();

        globalThis.fetch = async () => { throw new Error('network down'); };
        const failing = mountPalette('/api/music/cover/netease/22002');
        assert.ok(await waitFor(() => failing.state.status.value === 'ok'));
        assert.equal(failing.state.scene.value.officialColors, undefined);
        assert.ok(failing.state.scene.value.right);
        failing.scope.stop();
    } finally {
        restore();
    }
});

test('useCoverPalette：B 站/其他平台不请求官方头、不挂 officialColors', async () => {
    const restore = installBrowserStubs();
    try {
        let calls = 0;
        globalThis.fetch = async () => { calls += 1; return { ok: true, headers: HDR }; };
        const { scope, state } = mountPalette('/api/music/cover/bilibili/23001');
        assert.ok(await waitFor(() => state.status.value === 'ok'));
        assert.equal(calls, 0);
        assert.equal(state.scene.value.officialColors, undefined);
        scope.stop();
    } finally {
        restore();
    }
});

test('useCoverPalette：官方头迟到时补挂当前 scene（不阻塞封面）', async () => {
    const restore = installBrowserStubs();
    try {
        const pending = deferred();
        globalThis.fetch = () => pending.promise;
        const { scope, state } = mountPalette('/api/music/cover/netease/24001');
        assert.ok(await waitFor(() => state.status.value === 'ok'));
        assert.equal(state.scene.value.officialColors, undefined, '封面先显示，不等 header');
        pending.resolve({ ok: true, headers: HDR });
        assert.ok(await waitFor(() => !!state.scene.value?.officialColors));
        assert.deepEqual(state.scene.value.officialColors, parseOrThrow(FINDME));
        scope.stop();
    } finally {
        restore();
    }
});

test('useCoverPalette：上一首迟到的 header 不覆盖新歌 scene', async () => {
    const restore = installBrowserStubs();
    try {
        const requests = new Map();
        globalThis.fetch = (url) => {
            const pending = deferred();
            requests.set(url, pending);
            return pending.promise;
        };
        const firstUrl = '/api/music/cover/netease/25001';
        const secondUrl = '/api/music/cover/netease/25002';
        const { scope, fallback, state } = mountPalette(firstUrl);
        assert.ok(await waitFor(() => state.status.value === 'ok'), '第一首封面显示');

        fallback.value = secondUrl;
        assert.ok(await waitFor(() => state.status.value === 'ok' && requests.has(secondUrl)), '第二首封面显示');

        const secondHeader = OBSERVING;
        requests.get(secondUrl).resolve({ ok: true, headers: { get: () => secondHeader } });
        assert.ok(await waitFor(() => !!state.scene.value?.officialColors), '第二首官方色应挂载');
        const secondSceneAfterAttach = state.scene.value;
        const secondColors = state.scene.value.officialColors;

        requests.get(firstUrl).resolve({ ok: true, headers: HDR });
        await new Promise((resolve) => setTimeout(resolve, 60));
        await nextTick();
        assert.equal(state.scene.value, secondSceneAfterAttach, '旧歌迟到 header 不应替换当前 scene');
        assert.deepEqual(state.scene.value.officialColors, secondColors, '旧歌迟到 header 不能覆盖新歌');
        assert.notDeepEqual(state.scene.value.officialColors, parseOrThrow(FINDME));
        scope.stop();
    } finally {
        restore();
    }
});

test('loader：读取 header 后取消本次请求的 body，无 body / cancel 抛错均安全', async () => {
    let canceled = 0;
    const withBody = createOfficialCoverColorsLoader({
        timeoutMs: 50,
        fetchImpl: async () => ({
            ok: true,
            headers: { get: () => FINDME },
            body: { cancel() { canceled += 1; return Promise.resolve(); } }
        })
    });
    assert.deepEqual(await withBody.request('/api/music/cover/netease/26001'), parseOrThrow(FINDME));
    assert.equal(canceled, 1, '读 header 后应取消 body');

    const missingHeader = createOfficialCoverColorsLoader({
        timeoutMs: 50,
        fetchImpl: async () => ({
            ok: true,
            headers: { get: () => null },
            body: { cancel() { canceled += 1; } }
        })
    });
    assert.equal(await missingHeader.request('/api/music/cover/netease/26002'), null);
    assert.equal(canceled, 2, '无 header 也应取消 body');

    const throwingCancel = createOfficialCoverColorsLoader({
        timeoutMs: 50,
        fetchImpl: async () => ({
            ok: true,
            headers: { get: () => FINDME },
            body: { cancel() { throw new Error('body locked'); } }
        })
    });
    assert.deepEqual(await throwingCancel.request('/api/music/cover/netease/26003'), parseOrThrow(FINDME));

    const rejectingCancel = createOfficialCoverColorsLoader({
        timeoutMs: 50,
        fetchImpl: async () => ({
            ok: true,
            headers: { get: () => FINDME },
            body: { cancel() { return Promise.reject(new Error('already consumed')); } }
        })
    });
    assert.deepEqual(await rejectingCancel.request('/api/music/cover/netease/26004'), parseOrThrow(FINDME));

    const noBody = createOfficialCoverColorsLoader({
        timeoutMs: 50,
        fetchImpl: async () => ({ ok: true, headers: { get: () => FINDME } })
    });
    assert.deepEqual(await noBody.request('/api/music/cover/netease/26005'), parseOrThrow(FINDME));
});

test('useCoverPalette：同一 primary URL 被网易云/B站复用时不串官方色', async () => {
    const restore = installBrowserStubs();
    try {
        const sharedPrimary = 'https://cdn.example/shared-cover.jpg';
        const neteaseProxy = '/api/music/cover/netease/27001';
        const bilibiliProxy = '/api/music/cover/bilibili/27002';
        const calls = [];
        globalThis.fetch = async (url) => {
            calls.push(url);
            return { ok: true, headers: { get: () => (url === neteaseProxy ? FINDME : null) } };
        };
        const { scope, fallback, state } = mountPalette(neteaseProxy, sharedPrimary);
        assert.ok(await waitFor(() => state.status.value === 'ok'), '网易云封面显示');
        assert.ok(await waitFor(() => !!state.scene.value.officialColors), '网易云官方色挂载');
        assert.deepEqual(state.scene.value.officialColors, parseOrThrow(FINDME));

        fallback.value = bilibiliProxy;
        assert.ok(await waitFor(() => state.status.value === 'ok' && !state.scene.value?.officialColors),
            'B 站复用同一 primary 后不得继承网易云官方色');
        await new Promise((resolve) => setTimeout(resolve, 80));
        assert.equal(state.scene.value.officialColors, undefined);
        assert.ok(!calls.includes(bilibiliProxy), 'B 站不应请求官方色');
        assert.ok(state.scene.value.right, '普通 RGB 仍在');

        fallback.value = neteaseProxy;
        assert.ok(await waitFor(() => !!state.scene.value?.officialColors), '切回网易云后恢复自己的官方色');
        assert.deepEqual(state.scene.value.officialColors, parseOrThrow(FINDME));
        scope.stop();
    } finally {
        restore();
    }
});

test('useCoverPalette：不同网易云 proxy 共享 primary 时各自只带自己的官方色', async () => {
    const restore = installBrowserStubs();
    try {
        const sharedPrimary = 'https://cdn.example/shared-cover-2.jpg';
        const firstProxy = '/api/music/cover/netease/28001';
        const secondProxy = '/api/music/cover/netease/28002';
        const calls = { [firstProxy]: 0, [secondProxy]: 0 };
        globalThis.fetch = async (url) => {
            calls[url] += 1;
            return { ok: true, headers: { get: () => (url === firstProxy ? FINDME : OBSERVING) } };
        };
        const { scope, fallback, state } = mountPalette(firstProxy, sharedPrimary);
        assert.ok(await waitFor(() => !!state.scene.value?.officialColors));
        assert.deepEqual(state.scene.value.officialColors, parseOrThrow(FINDME));

        const observingColors = parseOrThrow(OBSERVING);
        const findmeColors = parseOrThrow(FINDME);
        fallback.value = secondProxy;
        assert.ok(await waitFor(() => JSON.stringify(state.scene.value?.officialColors) === JSON.stringify(observingColors)),
            '第二首 official 色应替换为 OBSERVING');
        assert.deepEqual(state.scene.value.officialColors, observingColors,
            '第二首不得沿用第一首官方色');
        assert.notDeepEqual(state.scene.value.officialColors, findmeColors);

        fallback.value = firstProxy;
        assert.ok(await waitFor(() => JSON.stringify(state.scene.value?.officialColors) === JSON.stringify(findmeColors)),
            '切回第一首后应恢复 FINDME 官方色');
        assert.deepEqual(state.scene.value.officialColors, findmeColors);
        assert.equal(calls[firstProxy], 1, '同一 proxy 的官方色命中 loader 缓存');
        scope.stop();
    } finally {
        restore();
    }
});

test('useCoverPalette：共享 primary 下旧歌迟到 header 不挂到新歌', async () => {
    const restore = installBrowserStubs();
    try {
        const sharedPrimary = 'https://cdn.example/shared-cover-3.jpg';
        const firstProxy = '/api/music/cover/netease/29001';
        const secondProxy = '/api/music/cover/netease/29002';
        const requests = new Map();
        globalThis.fetch = (url) => {
            const pending = deferred();
            requests.set(url, pending);
            return pending.promise;
        };
        const { scope, fallback, state } = mountPalette(firstProxy, sharedPrimary);
        assert.ok(await waitFor(() => state.status.value === 'ok'), '第一首封面显示');

        fallback.value = secondProxy;
        assert.ok(await waitFor(() => state.status.value === 'ok' && requests.has(secondProxy)), '第二首封面显示');
        const sceneBeforeLate = state.scene.value;

        requests.get(firstProxy).resolve({ ok: true, headers: { get: () => FINDME } });
        await new Promise((resolve) => setTimeout(resolve, 60));
        await nextTick();
        assert.equal(state.scene.value, sceneBeforeLate, '旧歌迟到响应不应替换当前 scene');
        assert.equal(state.scene.value.officialColors, undefined, '旧歌迟到 header 不能挂到新歌');

        requests.get(secondProxy).resolve({ ok: true, headers: { get: () => OBSERVING } });
        assert.ok(await waitFor(() => !!state.scene.value?.officialColors));
        assert.deepEqual(state.scene.value.officialColors, parseOrThrow(OBSERVING));
        scope.stop();
    } finally {
        restore();
    }
});

test('loader：手动刷新只失效单 URL、nonce 只进请求、迟到旧响应不覆盖新缓存', async () => {
    const calls = [];
    let releaseOld;
    const loader = createOfficialCoverColorsLoader({
        timeoutMs: 500,
        fetchImpl: (url) => {
            calls.push(url);
            if (calls.length === 1) {
                return new Promise((resolve) => { releaseOld = resolve; });
            }
            return Promise.resolve({ ok: true, headers: { get: () => OBSERVING } });
        }
    });
    const urlA = '/api/music/cover/netease/30001';
    const urlOther = '/api/music/cover/netease/30002';

    const oldPending = loader.request(urlA); // 第 1 次：挂起
    assert.deepEqual(await loader.request(urlOther), parseOrThrow(OBSERVING));

    const fresh = await loader.request(urlA, { refresh: true });
    assert.deepEqual(fresh, parseOrThrow(OBSERVING));
    assert.equal(calls[0], urlA, '规范 URL 首次请求不带参数');
    assert.ok(calls[2].startsWith(`${urlA}?__mp_refresh=`), '刷新只给请求 URL 加 nonce');
    assert.equal(isOfficialCoverColorsUrl(calls[2]), false, 'nonce URL 不是合法规范 URL');
    assert.equal(isOfficialCoverColorsUrl(calls[0]), true);
    assert.deepEqual(loader.get(urlA), parseOrThrow(OBSERVING));
    assert.deepEqual(loader.get(urlOther), parseOrThrow(OBSERVING), '其它曲目缓存不被清空');
    assert.equal(loader.size, 2);

    // 迟到旧响应不得把刷新后的缓存覆盖回旧值
    releaseOld({ ok: true, headers: { get: () => FINDME } });
    assert.deepEqual(await oldPending, parseOrThrow(FINDME));
    await new Promise((resolve) => setTimeout(resolve, 0));
    assert.deepEqual(loader.get(urlA), parseOrThrow(OBSERVING), '迟到旧响应不能覆盖刷新结果');

    // 再次刷新：不吃缓存/在途，发新请求且 nonce 不同
    await loader.request(urlA, { refresh: true });
    assert.equal(calls.length, 4, '刷新必须真发请求');
    assert.notEqual(calls[3], calls[2], '每次刷新 nonce 不同');
    const nonceOf = (requestUrl) => new URL(requestUrl, 'http://local').searchParams.get('__mp_refresh');
    const firstNonce = nonceOf(calls[2]);
    const secondNonce = nonceOf(calls[3]);
    assert.match(firstNonce, /^[a-z0-9]+-[a-z0-9]+$/, 'nonce 为会话前缀-序号，不是裸计数器');
    assert.notEqual(firstNonce, secondNonce);
    assert.equal(loader.pending, 0, '完成后最新令牌已清理');
});

test('loader：连续刷新后令牌清理、pending 不随刷新次数增长', async () => {
    let calls = 0;
    const loader = createOfficialCoverColorsLoader({
        limit: 2,
        timeoutMs: 200,
        fetchImpl: async () => {
            calls += 1;
            return { ok: true, headers: { get: () => FINDME } };
        }
    });
    for (let i = 0; i < 6; i += 1) {
        await loader.request(`/api/music/cover/netease/3100${i}`, { refresh: true });
    }
    assert.equal(calls, 6);
    assert.equal(loader.pending, 0, '令牌随完成清理，不随刷新次数无限增长');
    assert.ok(loader.size <= 2, '缓存仍受 LRU 上限约束');
});

test('loader：外部 AbortSignal 中止按 null 收敛并清理在途，后续可正常请求', async () => {
    let calls = 0;
    const loader = createOfficialCoverColorsLoader({
        timeoutMs: 500,
        fetchImpl: () => {
            calls += 1;
            if (calls === 1) return new Promise(() => {}); // 故意忽略 abort，验证不挂起
            return Promise.resolve({ ok: true, headers: { get: () => FINDME } });
        }
    });
    const url = '/api/music/cover/netease/30003';
    const controller = new AbortController();
    const pending = loader.request(url, { signal: controller.signal });
    controller.abort();
    assert.equal(await pending, null, '中止按 null 收敛，不挂起');
    assert.equal(loader.get(url), null, '中止不写缓存');

    const colors = await loader.request(url);
    assert.deepEqual(colors, parseOrThrow(FINDME), '在途已清理，后续请求正常');
    assert.equal(calls, 2);
});
