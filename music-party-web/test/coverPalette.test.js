// test/coverPalette.test.js
//
// useCoverPalette 缓存命中 + decode 拒绝回归测试（node:test，mock document/Image/canvas）。
//
// 场景：
//   1. 首次加载成功 → 采样一次 → 场景写入模块级 LRU 缓存。
//   2. 第二次同 URL 命中缓存，但图片 decode reject。
// 契约：
//   - 缓存命中路径也必须 await decode；decode 失败 → status='failed'、src=''、回退主题默认；
//   - 绝不能把缓存里的 scene/src 当成功交付；
//   - 缓存命中不应重新采样（drawImage 次数保持 1）。
import test from 'node:test';
import assert from 'node:assert/strict';
import { effectScope, ref } from 'vue';

import { useCoverPalette } from '../src/composables/useCoverPalette.js';

let drawCount = 0;
let decodeImpl = () => Promise.resolve();

function installBrowserMocks() {
    drawCount = 0;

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
    const canvas = {
        width: 0,
        height: 0,
        getContext: () => context
    };

    globalThis.document = {
        documentElement: {},
        createElement: (tag) => (tag === 'canvas' ? canvas : {})
    };
    globalThis.getComputedStyle = () => ({
        getPropertyValue: (name) => ({
            '--mp-bg': '249 250 251',
            '--mp-title': '17 24 39',
            '--mp-muted': '107 114 128'
        }[name] || '')
    });
    if (typeof globalThis.MutationObserver !== 'undefined') {
        globalThis.MutationObserver = undefined;
    }

    class FakeImage {
        constructor() {
            this.crossOrigin = null;
            this.decoding = null;
            this.onload = null;
            this.onerror = null;
            this._src = '';
        }

        get src() {
            return this._src;
        }

        set src(value) {
            this._src = value;
            if (!value) return;
            queueMicrotask(() => {
                if (this.onload) this.onload();
            });
        }

        decode() {
            return decodeImpl();
        }
    }

    globalThis.Image = FakeImage;
}

async function waitFor(predicate, timeoutMs = 1000) {
    const start = Date.now();
    while (!predicate()) {
        if (Date.now() - start > timeoutMs) throw new Error('waitFor timeout');
        await new Promise((resolve) => setTimeout(resolve, 0));
    }
}

test('useCoverPalette: 缓存命中时 decode reject 不得交付缓存 src，必须失败回退主题', async () => {
    installBrowserMocks();
    const url = `cache-hit-decode-${Date.now()}-${Math.random().toString(36).slice(2)}.jpg`;

    // 1) 首次成功：采样一次并写入模块级缓存
    decodeImpl = () => Promise.resolve();
    const firstScope = effectScope();
    const first = firstScope.run(() => useCoverPalette(ref(url), ref('')));
    await waitFor(() => first.status.value === 'ok');

    assert.equal(first.status.value, 'ok');
    assert.equal(first.src.value, url);
    assert.ok(first.scene.value, '首次应交付场景');
    assert.ok(first.palette.value, '首次应交付右底色');
    assert.equal(drawCount, 1, '首次应采样一次');
    firstScope.stop();

    // 2) 同 URL 命中缓存，但 decode reject：必须失败，不得交付缓存 scene/src
    decodeImpl = () => Promise.reject(new Error('decode boom'));
    const secondScope = effectScope();
    const second = secondScope.run(() => useCoverPalette(ref(url), ref('')));
    await waitFor(() => second.status.value !== 'loading');

    assert.equal(second.status.value, 'failed', '缓存命中 decode 失败必须失败回退');
    assert.equal(second.src.value, '', '不得交付未成功 decode 的缓存 src');
    assert.equal(second.palette.value, null);
    assert.equal(second.scene.value.source, 'theme', '应回退主题默认场景');
    assert.equal(drawCount, 1, '缓存命中不应重新采样');
    secondScope.stop();
});
