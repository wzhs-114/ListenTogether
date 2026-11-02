// test/sceneTransition.test.js
//
// useSceneTransition 图层回归测试（node:test，mock document/RAF/matchMedia/effectScope）。
// 重点：
//   - 新图 push 后必须真正 active（不得把 raw layer 与 Vue Proxy 做 identity 比较）
//   - A→B→A 复用 existing 时，A 必须重排为当前目标；减少动态时图片与颜色都收敛到 A
import test from 'node:test';
import assert from 'node:assert/strict';
import { effectScope, nextTick, ref } from 'vue';

import { useSceneTransition } from '../src/composables/useSceneTransition.js';
import { sceneFromTheme } from '../src/utils/scenePalette.js';

let rafs = new Map();
let rafSeq = 0;
let motionListener = null;
let mediaMatches = false;

function installBrowserMocks() {
    rafs = new Map();
    rafSeq = 0;
    motionListener = null;
    mediaMatches = false;

    const media = {
        get matches() {
            return mediaMatches;
        },
        addEventListener(type, callback) {
            if (type === 'change') motionListener = callback;
        },
        removeEventListener() {}
    };

    globalThis.window = { matchMedia: () => media };
    globalThis.document = {
        documentElement: {
            style: {
                setProperty() {},
                removeProperty() {}
            }
        }
    };
    globalThis.requestAnimationFrame = (callback) => {
        rafSeq += 1;
        rafs.set(rafSeq, callback);
        return rafSeq;
    };
    globalThis.cancelAnimationFrame = (id) => {
        rafs.delete(id);
    };
}

function flushRaf() {
    const pending = [...rafs.values()];
    rafs.clear();
    for (const callback of pending) callback(performance.now());
}

function themeScene(bg) {
    return sceneFromTheme({
        bg,
        title: { r: 240, g: 243, b: 247 },
        muted: { r: 152, g: 160, b: 171 }
    });
}

test('useSceneTransition: 新图 push 后必须真正 active（P0 回归）', async () => {
    installBrowserMocks();
    const sceneRef = ref(themeScene({ r: 10, g: 20, b: 30 }));
    const srcRef = ref('cover-a.jpg');
    const statusRef = ref('ok');
    const scope = effectScope();
    const api = scope.run(() => useSceneTransition(
        { scene: sceneRef, src: srcRef, status: statusRef },
        { duration: 10 }
    ));

    // 一次 nextTick 刷新 watch，再一次刷新 scheduleActivation 内部的 nextTick
    await nextTick();
    await nextTick();
    flushRaf();

    assert.equal(api.layers.value.length, 1);
    assert.equal(api.layers.value[0].src, 'cover-a.jpg');
    assert.equal(api.layers.value[0].active, true, '新图必须 active，否则封面永远透明');
    scope.stop();
});

test('useSceneTransition: A→B→A 复用 existing 时重排 A；减少动态收敛到 A', async () => {
    installBrowserMocks();
    const sceneA = themeScene({ r: 90, g: 138, b: 168 });
    const sceneB = themeScene({ r: 33, g: 22, b: 16 });
    const sceneRef = ref(sceneA);
    const srcRef = ref('cover-a.jpg');
    const statusRef = ref('ok');
    const scope = effectScope();
    const api = scope.run(() => useSceneTransition(
        { scene: sceneRef, src: srcRef, status: statusRef },
        { duration: 10 }
    ));

    await nextTick();
    await nextTick();
    flushRaf();

    // A → B
    sceneRef.value = sceneB;
    srcRef.value = 'cover-b.jpg';
    await nextTick();
    await nextTick();
    flushRaf();
    const lastAfterB = api.layers.value[api.layers.value.length - 1];
    assert.equal(lastAfterB.src, 'cover-b.jpg');
    assert.equal(lastAfterB.active, true);

    // B → A（A 仍在层数组里，应复用并重排到末尾）
    sceneRef.value = sceneA;
    srcRef.value = 'cover-a.jpg';
    await nextTick();
    await nextTick();
    flushRaf();
    const lastAfterA = api.layers.value[api.layers.value.length - 1];
    assert.equal(lastAfterA.src, 'cover-a.jpg');
    assert.equal(lastAfterA.active, true, 'A 应重排为当前目标并 active');

    // 减少动态：图片收敛到当前目标 A，颜色同时 snap 到 A（不能取数组尾的 B）
    mediaMatches = true;
    assert.equal(typeof motionListener, 'function');
    motionListener();
    assert.equal(api.layers.value.length, 1);
    assert.equal(api.layers.value[0].src, 'cover-a.jpg');
    assert.equal(api.layers.value[0].active, true);

    scope.stop();
});
