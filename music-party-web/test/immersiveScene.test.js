// test/immersiveScene.test.js
//
// createImmersiveScene 纯算法测试（node:test，无浏览器）。
//
// 覆盖：
//   - 不修改输入 scene，也不改变 buildScene 原输出
//   - 亮彩蓝：保留更多明度、色相不漂移、不过饱和；白底左保留一点明度
//   - 暗暖：继续压深、保持暖色关系，不把亮橙高光当背景
//   - theme/缺图/灰图：原样安全回退，不染色
//   - 文字：保持浅色，当前大字号歌词对比 >= 3:1，metadata 略低
//   - 输出字段与 sceneToCssVars / interpolateScene 兼容
import test from 'node:test';
import assert from 'node:assert/strict';

import {
    buildScene,
    createImmersiveScene,
    interpolateScene,
    relativeLuminance,
    rgbToHsv,
    sampleCoverRegions,
    sceneFromTheme,
    sceneToCssVars
} from '../src/utils/scenePalette.js';

const W = 64;
const H = 64;

function fill(width, height, painter) {
    const pixels = new Uint8ClampedArray(width * height * 4);
    for (let y = 0; y < height; y += 1) {
        for (let x = 0; x < width; x += 1) {
            const value = painter(x, y);
            const offset = (y * width + x) * 4;
            pixels[offset] = value[0];
            pixels[offset + 1] = value[1];
            pixels[offset + 2] = value[2];
            pixels[offset + 3] = value.length > 3 ? value[3] : 255;
        }
    }
    return pixels;
}

function hueOf(color) {
    return rgbToHsv(color.r, color.g, color.b).h;
}

function saturationOf(color) {
    return rgbToHsv(color.r, color.g, color.b).s;
}

// 与 .tools/qa probe 实际数据同量级的审查样本（不是按歌曲硬编码）
const blueBase = {
    left: { r: 89, g: 89, b: 89 },
    right: { r: 88, g: 120, b: 139 },
    base: { r: 88, g: 120, b: 139 },
    title: { r: 246, g: 247, b: 249 },
    muted: { r: 226, g: 233, b: 237 },
    source: 'cover',
    neutral: false,
    regionSource: { left: 'left', right: 'edge' },
    raw: { left: { r: 238, g: 240, b: 242 }, right: { r: 126, g: 193, b: 230 } },
    contrast: { title: 4.519, muted: 4.056 }
};

const warmBase = {
    left: { r: 80, g: 56, b: 44 },
    right: { r: 71, g: 51, b: 41 },
    base: { r: 71, g: 51, b: 41 },
    title: { r: 246, g: 246, b: 246 },
    muted: { r: 208, g: 204, b: 201 },
    source: 'cover',
    neutral: false,
    regionSource: { left: 'left', right: 'edge' },
    raw: { left: { r: 218, g: 156, b: 122 }, right: { r: 224, g: 103, b: 48 } },
    contrast: { title: 10.68, muted: 6.05 }
};

test('createImmersiveScene: 不修改输入，也不改变 buildScene 原输出', () => {
    const pixels = fill(W, H, (x) => (x < 58 ? [250, 250, 250] : [60, 130, 200]));
    const base = buildScene(sampleCoverRegions(pixels, W, H));
    const before = structuredClone(base);

    const derived = createImmersiveScene(base);
    assert.deepEqual(base, before, '输入 scene 不能被修改');
    assert.notEqual(derived, base);
    assert.notEqual(derived.right, base.right);

    const again = buildScene(sampleCoverRegions(pixels, W, H));
    assert.deepEqual(again, before, 'buildScene 默认输出不能被改变');

    assert.deepEqual(derived.base, derived.right);
    assert.equal(derived.source, 'cover');
    assert.equal(derived.neutral, false);
    assert.ok(derived.raw && derived.contrast);

    const vars = sceneToCssVars(derived);
    assert.deepEqual(
        Object.keys(vars).sort(),
        ['--console-base', '--mp-scene-left', '--mp-scene-muted', '--mp-scene-right', '--mp-scene-title'].sort()
    );

    const mid = interpolateScene(base, derived, 0.5);
    assert.ok(mid.left && mid.right && mid.title && mid.muted);
});

test('createImmersiveScene: 亮彩蓝更通透、保色相、白底左保留少量明度', () => {
    const before = structuredClone(blueBase);
    const derived = createImmersiveScene(blueBase);

    assert.deepEqual(blueBase, before, '输入不能被修改');

    const baseLum = relativeLuminance(blueBase.right);
    const derivedLum = relativeLuminance(derived.right);
    assert.ok(derivedLum > baseLum + 0.03, `blue lum ${derivedLum} 应高于 ${baseLum}`);
    assert.ok(derivedLum <= 0.25, `blue lum ${derivedLum} 不应过亮`);

    const hueDelta = Math.abs(hueOf(derived.right) - hueOf(blueBase.right));
    assert.ok(hueDelta < 8, `blue hue delta ${hueDelta}`);
    assert.ok(saturationOf(derived.right) <= 0.55, `blue sat ${saturationOf(derived.right)} 不应荧光`);

    assert.ok(
        relativeLuminance(derived.left) > relativeLuminance(blueBase.left),
        '白底左应保留一点来自白底的明度'
    );
    assert.ok(derived.left.b >= derived.left.r, '左底应轻微接右底色');

    assert.ok(derived.contrast.title >= 3.0, `title contrast ${derived.contrast.title}`);
    assert.ok(derived.contrast.muted >= 2.8, `muted contrast ${derived.contrast.muted}`);
    assert.ok(relativeLuminance(derived.title) > 0.5, '标题保持浅色');

    assert.deepEqual(derived.base, derived.right);
    assert.deepEqual(derived.raw, blueBase.raw);
});

test('createImmersiveScene: 暗暖更稳重、保持暖色关系、不把亮橙高光当背景', () => {
    const before = structuredClone(warmBase);
    const derived = createImmersiveScene(warmBase);

    assert.deepEqual(warmBase, before, '输入不能被修改');

    const baseLum = relativeLuminance(warmBase.right);
    const derivedLum = relativeLuminance(derived.right);
    assert.ok(derivedLum < baseLum * 0.6, `warm lum ${derivedLum} 应明显深于 ${baseLum}`);
    assert.ok(derived.right.r < 80, `warm r ${derived.right.r} 不应保留亮橙高光`);
    assert.ok(Math.abs(hueOf(derived.right) - hueOf(warmBase.right)) < 10, '暖色相应保持');

    assert.ok(
        derived.right.r > derived.right.g && derived.right.g > derived.right.b,
        '右底保持暖色关系'
    );
    assert.ok(
        derived.left.r > derived.left.g && derived.left.g > derived.left.b,
        '左底保持暖色关系'
    );
    assert.ok(derived.contrast.title >= 3.0);
    assert.ok(derived.contrast.muted >= 2.8);
});

test('createImmersiveScene: theme/缺图与灰图原样安全回退，不染色', () => {
    const theme = sceneFromTheme({
        bg: { r: 249, g: 250, b: 251 },
        title: { r: 17, g: 24, b: 39 },
        muted: { r: 107, g: 114, b: 128 }
    });
    const themeDerived = createImmersiveScene(theme);
    assert.deepEqual(themeDerived, theme);
    assert.equal(themeDerived.source, 'theme');
    assert.deepEqual(themeDerived.right, { r: 249, g: 250, b: 251 });
    assert.deepEqual(themeDerived.title, { r: 17, g: 24, b: 39 });

    const gray = buildScene(sampleCoverRegions(
        fill(W, H, () => [128, 128, 128]),
        W, H
    ));
    const grayDerived = createImmersiveScene(gray);
    assert.deepEqual(grayDerived, gray);
    assert.equal(grayDerived.source, 'neutral');
    assert.equal(grayDerived.neutral, true);
    assert.equal(grayDerived.right.r, grayDerived.right.g);
    assert.equal(grayDerived.right.g, grayDerived.right.b);

    assert.equal(createImmersiveScene(null), null);
});

test('createImmersiveScene: 浅色封面的暗标题在沉浸派生中仍输出干净浅色文字', () => {
    const lightCover = {
        left: { r: 200, g: 180, b: 160 },
        right: { r: 190, g: 170, b: 150 },
        base: { r: 190, g: 170, b: 150 },
        title: { r: 17, g: 24, b: 39 },
        muted: { r: 70, g: 80, b: 95 },
        source: 'cover',
        neutral: false,
        regionSource: { left: 'left', right: 'edge' },
        raw: { left: { r: 220, g: 200, b: 180 }, right: { r: 210, g: 190, b: 170 } },
        contrast: { title: 8, muted: 4 }
    };
    const derived = createImmersiveScene(lightCover);

    assert.ok(relativeLuminance(derived.title) > 0.5, '标题应保持浅色，不突然改黑');
    assert.ok(relativeLuminance(derived.muted) > 0.3, 'metadata 也应保持浅色');
    assert.ok(derived.contrast.title >= 3.0);
    assert.ok(derived.contrast.muted >= 2.8);
});
