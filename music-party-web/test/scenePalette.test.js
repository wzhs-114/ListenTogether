// test/scenePalette.test.js
//
// 场景取色纯算法测试（node:test，无需浏览器）。
// 运行：node --test test/scenePalette.test.js
//
// 覆盖重点：
//   - 右缘彩色簇优先于全图均色；白边/黑边/透明不污染彩色主色
//   - 主色相家族内的低明度分位带：复合暗暖边 + 亮橙高光时延续暗暖背景
//   - 蓝色保留接近原封面的饱和度与明度（不再被 0.4 饱和上限压灰/压成青蓝）
//   - 左侧大片白色时输出中性灰，不总回退整图蓝主色（蓝白图）
//   - 暖色按实际边缘深浅；灰/黑白图稳定中性回退；小面积高饱和噪点不能主导
//   - 文字对比度、CSS 变量格式、700ms 插值、LRU 缓存
import test from 'node:test';
import assert from 'node:assert/strict';

import {
    buildScene,
    standardRoomScene,
    mixRgb,
    contrastRatio,
    createSceneCache,
    interpolateScene,
    parseRgbTriplet,
    relativeLuminance,
    rgbToHsl,
    sampleCoverRegions,
    sceneFromTheme,
    sceneToCssVars,
    toCssRgb,
    toRgbTriplet
} from '../src/utils/scenePalette.js';

const W = 64;
const H = 64;

/** 生成 RGBA 像素缓冲：painter(x, y) -> [r, g, b, a?]。 */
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
    return rgbToHsl(color.r, color.g, color.b).h;
}

function saturationOf(color) {
    return rgbToHsl(color.r, color.g, color.b).s;
}

function assertReadableText(scene) {
    assert.ok(scene.contrast.title >= 4.5, `title contrast ${scene.contrast.title}`);
    assert.ok(scene.contrast.muted >= 4.0, `muted contrast ${scene.contrast.muted}`);
}

test('右缘彩色簇优先：白边占据右缘时回退右区，仍得到蓝色而不是全图灰均色', () => {
    const pixels = fill(W, H, (x) => {
        if (x < 21) return [30, 60, 110];
        if (x < 50) return [40, 110, 190];
        return [250, 250, 250]; // 右侧白边
    });
    const regions = sampleCoverRegions(pixels, W, H);

    assert.equal(regions.ok, true);
    assert.equal(regions.neutral, false);
    assert.equal(regions.edge.chromatic, false, '白边不应被当作彩色边缘');
    assert.equal(regions.right.chromatic, true, '右区应识别出蓝色簇');

    const scene = buildScene(regions);
    assert.equal(scene.source, 'cover');
    assert.equal(scene.regionSource.right, 'right');

    const hue = hueOf(scene.right);
    assert.ok(hue > 190 && hue < 240, `right hue=${hue}`);
    assert.ok(saturationOf(scene.right) >= 0.45, `right sat=${saturationOf(scene.right)}`);
    assert.ok(scene.right.b > scene.right.r + 50, '蓝色通道应明显占优');
    assert.ok(relativeLuminance(scene.right) <= 0.185, '右底色亮度应在可读上限内');

    // 全图均色会被白边拉亮；场景右底色应更暗、更蓝
    assert.ok(relativeLuminance(scene.right) < relativeLuminance(regions.average));
    assertReadableText(scene);
});

test('右缘彩色簇优先：边缘带直接决定右底色（regionSource=edge）', () => {
    const pixels = fill(W, H, (x) => (x < 56 ? [120, 60, 160] : [30, 90, 170]));
    const regions = sampleCoverRegions(pixels, W, H);
    const scene = buildScene(regions);

    assert.equal(regions.edge.chromatic, true);
    assert.equal(scene.regionSource.right, 'edge');
    const hue = hueOf(scene.right);
    assert.ok(hue > 195 && hue < 235, `right hue=${hue}`);
});

test('蓝色保留接近原封面的饱和度（不被 0.4 上限压灰）', () => {
    const pixels = fill(W, H, (x) => (x < 50 ? [20, 50, 90] : [30, 100, 210]));
    const regions = sampleCoverRegions(pixels, W, H);
    const scene = buildScene(regions);

    const sourceSaturation = rgbToHsl(30, 100, 210).s;
    const sceneSaturation = saturationOf(scene.right);
    assert.ok(sourceSaturation > 0.6, `source sat=${sourceSaturation}`);
    assert.ok(sceneSaturation >= 0.6, `scene sat=${sceneSaturation} 不应被压到 0.4`);
    assert.ok(hueOf(scene.right) > 205 && hueOf(scene.right) < 230);
    assert.ok(scene.right.b > 140, `blue=${scene.right.b}`);
    assert.ok(scene.right.b - scene.right.r > 100);
    assert.ok(relativeLuminance(scene.right) <= 0.185);
});

test('暖色按边缘实际深浅：深暖边更深、浅暖边更亮，且都保留暖色', () => {
    const deep = buildScene(sampleCoverRegions(
        fill(W, H, () => [55, 30, 18]),
        W, H
    ));
    const light = buildScene(sampleCoverRegions(
        fill(W, H, () => [210, 160, 110]),
        W, H
    ));

    for (const [name, scene] of [['deep', deep], ['light', light]]) {
        assert.equal(scene.neutral, false, `${name} 不应是中性`);
        assert.ok(scene.right.r > scene.right.g && scene.right.g > scene.right.b, `${name} 应保持暖色顺序`);
        const hue = hueOf(scene.right);
        assert.ok(hue > 10 && hue < 45, `${name} hue=${hue}`);
        assert.ok(saturationOf(scene.right) >= 0.3, `${name} sat=${saturationOf(scene.right)}`);
    }

    const deepLum = relativeLuminance(deep.right);
    const lightLum = relativeLuminance(light.right);
    assert.ok(deepLum < 0.06, `deep lum=${deepLum}`);
    assert.ok(lightLum > deepLum + 0.03, `light lum=${lightLum} 应明显亮于深暖边`);
    assert.ok(lightLum <= 0.185, `light lum=${lightLum} 仍应在可读上限内`);
    assertReadableText(deep);
    assertReadableText(light);
});

test('复合暗暖边 + 亮橙高光：分位带延续暗暖背景，不被亮叶片主导', () => {
    // 右缘 45% 暗棕背景 + 55% 亮橙高光（同一暖色相家族），其余区域暗棕
    const pixels = fill(W, H, (x, y) => {
        if (x >= 56) {
            const selector = (x * 7 + y * 13) % 100;
            return selector < 45 ? [60, 35, 22] : [240, 140, 40];
        }
        return [60, 35, 22];
    });
    const regions = sampleCoverRegions(pixels, W, H);
    const scene = buildScene(regions);

    assert.equal(regions.edge.chromatic, true);
    assert.ok(regions.edge.sceneMeta, '应输出分位带元数据');
    assert.ok(regions.edge.sceneMeta.valueQuantiles.q30 < 0.4, '低明度分位带应落在暗背景');
    assert.ok(regions.edge.sceneMeta.valueQuantiles.q50 > 0.7, '过半像素应是亮橙高光');
    assert.equal(scene.regionSource.right, 'edge');

    assert.ok(scene.right.r > scene.right.g && scene.right.g > scene.right.b);
    assert.ok(relativeLuminance(scene.right) < 0.06, '应延续暗暖背景而不是亮橙高光');
    assert.ok(
        relativeLuminance(scene.right) < relativeLuminance(regions.edge.average) * 0.5,
        '场景右底色应明显暗于边缘均色'
    );
    assertReadableText(scene);
});

test('蓝白图：左侧大片白色输出中性灰，右缘蓝色独立延续，不总回退整图蓝主色', () => {
    // 90% 白色 + 10% 蓝色右缘：整图彩色占比低于中性阈值，但右缘彩色簇仍然有效
    const pixels = fill(W, H, (x) => (x < 58 ? [250, 250, 250] : [60, 130, 200]));
    const regions = sampleCoverRegions(pixels, W, H);
    const scene = buildScene(regions);

    assert.equal(regions.neutral, true, '整图彩色占比低，应标记中性图');
    assert.equal(scene.neutral, false, '右缘蓝色仍应保留为彩色场景');
    assert.equal(scene.regionSource.left, 'left');
    assert.equal(scene.regionSource.right, 'edge');

    // 左侧白 → 中性灰，而不是整图蓝
    assert.equal(scene.left.r, scene.left.g);
    assert.equal(scene.left.g, scene.left.b);
    assert.ok(relativeLuminance(scene.left) <= 0.11, `left lum=${relativeLuminance(scene.left)}`);

    // 右侧蓝 → 蓝色延续
    const hue = hueOf(scene.right);
    assert.ok(hue > 195 && hue < 230, `right hue=${hue}`);
    assert.ok(scene.right.b > scene.right.r + 60, '右底色应保持蓝色');
    assertReadableText(scene);
});

test('灰图稳定中性回退，不产生彩色偏向', () => {
    const gray = buildScene(sampleCoverRegions(
        fill(W, H, (x, y) => {
            const v = 126 + ((x + y) % 5);
            return [v, v, v];
        }),
        W, H
    ));
    assert.equal(gray.source, 'neutral');
    assert.equal(gray.neutral, true);
    assert.equal(gray.right.r, gray.right.g);
    assert.equal(gray.right.g, gray.right.b);
    assert.equal(saturationOf(gray.right), 0);
    const lum = relativeLuminance(gray.right);
    assert.ok(lum >= 0.05 && lum <= 0.11, `neutral lum=${lum}`);
    assertReadableText(gray);

    const white = buildScene(sampleCoverRegions(fill(W, H, () => [250, 250, 250]), W, H));
    assert.equal(white.neutral, true);
    assert.ok(relativeLuminance(white.right) <= 0.11, '纯白封面也不应输出刺眼白底');

    const black = buildScene(sampleCoverRegions(fill(W, H, () => [8, 8, 8]), W, H));
    assert.equal(black.neutral, true);
    assert.ok(relativeLuminance(black.right) <= 0.03);
});

test('小面积高饱和噪点不能主导主色', () => {
    const pixels = fill(W, H, (x, y) => {
        if (x >= 50 && x < 56 && y >= 30 && y < 36) return [255, 0, 0]; // 36 像素霓虹红
        return [80, 110, 140];
    });
    const regions = sampleCoverRegions(pixels, W, H);
    const scene = buildScene(regions);

    const hue = hueOf(scene.right);
    assert.ok(hue > 190 && hue < 230, `right hue=${hue} 不应被红色小点带偏`);
    assert.ok(scene.right.b > scene.right.r, '蓝通道仍应占优');
});

test('透明像素不参与统计，不会把画面冲淡', () => {
    const pixels = fill(W, H, (x) => (x < 32 ? [250, 250, 250, 0] : [40, 120, 200]));
    const regions = sampleCoverRegions(pixels, W, H);

    assert.equal(regions.ok, true);
    assert.equal(regions.transparentPixels, 32 * H);
    assert.equal(regions.validPixels, 32 * H);
    assert.ok(regions.average.b > regions.average.r, '透明白区不应参与均色');

    const scene = buildScene(regions);
    assert.equal(scene.neutral, false);
    assert.ok(hueOf(scene.right) > 195 && hueOf(scene.right) < 230);
    assert.ok(scene.right.b > scene.right.r + 60);
});

test('全透明/非法输入返回 ok=false，buildScene 返回 null', () => {
    const transparent = fill(W, H, () => [255, 255, 255, 0]);
    const empty = sampleCoverRegions(transparent, W, H);
    assert.equal(empty.ok, false);
    assert.equal(empty.reason, 'no opaque pixels');
    assert.equal(buildScene(empty), null);
    assert.equal(buildScene(null), null);

    const tooSmall = sampleCoverRegions(new Uint8ClampedArray(10), W, H);
    assert.equal(tooSmall.ok, false);
});

test('缺图主题默认：sceneFromTheme 使用主题 token，文字对比达标', () => {
    const light = sceneFromTheme({
        bg: { r: 249, g: 250, b: 251 },
        title: { r: 17, g: 24, b: 39 },
        muted: { r: 107, g: 114, b: 128 }
    });
    assert.equal(light.source, 'theme');
    assert.deepEqual(light.right, { r: 249, g: 250, b: 251 });
    assert.deepEqual(light.title, { r: 17, g: 24, b: 39 });
    assert.deepEqual(light.muted, { r: 107, g: 114, b: 128 });
    assertReadableText(light);

    const dark = sceneFromTheme({
        bg: { r: 15, g: 17, b: 21 },
        title: { r: 240, g: 243, b: 247 },
        muted: { r: 152, g: 160, b: 171 }
    });
    assert.deepEqual(dark.right, { r: 15, g: 17, b: 21 });
    assertReadableText(dark);

    // 缺省 token 回退浅色主题，而不是 undefined
    const fallback = sceneFromTheme();
    assert.equal(fallback.source, 'theme');
    assert.ok(fallback.right.r > 200);
});

test('场景 CSS 变量：4 个 RGB 三元组 + --console-base 右底色', () => {
    const scene = buildScene(sampleCoverRegions(
        fill(W, H, () => [30, 100, 210]),
        W, H
    ));
    const vars = sceneToCssVars(scene);
    assert.deepEqual(
        Object.keys(vars).sort(),
        ['--console-base', '--mp-scene-left', '--mp-scene-muted', '--mp-scene-right', '--mp-scene-title'].sort()
    );
    for (const name of ['--mp-scene-left', '--mp-scene-right', '--mp-scene-title', '--mp-scene-muted']) {
        assert.match(vars[name], /^\d{1,3} \d{1,3} \d{1,3}$/, name);
    }
    assert.match(vars['--console-base'], /^rgb\(\d{1,3}, \d{1,3}, \d{1,3}\)$/);
    assert.equal(vars['--mp-scene-right'], toRgbTriplet(scene.right));
    assert.equal(vars['--console-base'], toCssRgb(scene.right));
    assert.deepEqual(sceneToCssVars(null), {});
});

test('700ms 颜色插值：端点与中点正确，null 侧安全', () => {
    const blue = buildScene(sampleCoverRegions(fill(W, H, () => [30, 100, 210]), W, H));
    const warm = buildScene(sampleCoverRegions(fill(W, H, () => [200, 120, 50]), W, H));

    const start = interpolateScene(blue, warm, 0);
    assert.deepEqual(start.right, blue.right);
    assert.deepEqual(start.title, blue.title);
    assert.deepEqual(start.muted, blue.muted);

    const end = interpolateScene(blue, warm, 1);
    assert.deepEqual(end.right, warm.right);

    const mid = interpolateScene(blue, warm, 0.5);
    assert.equal(mid.right.r, Math.round((blue.right.r + warm.right.r) / 2));
    assert.equal(mid.right.g, Math.round((blue.right.g + warm.right.g) / 2));
    assert.equal(mid.right.b, Math.round((blue.right.b + warm.right.b) / 2));

    assert.equal(interpolateScene(null, warm, 0.5).right.b, warm.right.b);
    assert.equal(interpolateScene(blue, null, 0.5).right.b, blue.right.b);
    assert.equal(interpolateScene(null, null, 0.5), null);
});

test('解析 CSS 三元组：空格/逗号/rgb() 三种写法，非法值返回 null', () => {
    assert.deepEqual(parseRgbTriplet('249 250 251'), { r: 249, g: 250, b: 251 });
    assert.deepEqual(parseRgbTriplet('249,250,251'), { r: 249, g: 250, b: 251 });
    assert.deepEqual(parseRgbTriplet('rgb(249, 250, 251)'), { r: 249, g: 250, b: 251 });
    assert.deepEqual(parseRgbTriplet(' 300 0 0 '), { r: 255, g: 0, b: 0 });
    assert.equal(parseRgbTriplet(''), null);
    assert.equal(parseRgbTriplet('not-a-color'), null);
    assert.equal(parseRgbTriplet(null), null);
});

test('LRU 缓存：超过上限淘汰最旧，get 提升最近使用', () => {
    const cache = createSceneCache(3);
    cache.set('a', { v: 1 });
    cache.set('b', { v: 2 });
    cache.set('c', { v: 3 });
    assert.equal(cache.size, 3);

    assert.equal(cache.get('a').v, 1); // 提升 a 为最新
    cache.set('d', { v: 4 });           // 淘汰 b
    assert.equal(cache.has('b'), false);
    assert.equal(cache.has('a'), true);
    assert.equal(cache.has('c'), true);
    assert.equal(cache.has('d'), true);
    assert.equal(cache.size, 3);

    cache.set('c', { v: 33 }); // 覆盖已有 key 不增长
    assert.equal(cache.get('c').v, 33);
    assert.equal(cache.size, 3);
    assert.equal(cache.get('missing'), undefined);
});

test('高饱和亮黄：限制亮度但不丢色相', () => {
    const scene = buildScene(sampleCoverRegions(fill(W, H, () => [255, 220, 0]), W, H));
    const hue = hueOf(scene.right);
    assert.ok(hue > 45 && hue < 60, `hue=${hue}`);
    assert.ok(saturationOf(scene.right) >= 0.6, `sat=${saturationOf(scene.right)}`);
    assert.ok(scene.right.r > scene.right.g && scene.right.g > scene.right.b);
    assert.ok(relativeLuminance(scene.right) <= 0.185);
});

test('左右分区：左红右蓝分别取样，不互相污染', () => {
    const pixels = fill(W, H, (x) => {
        if (x < 22) return [200, 40, 30];
        if (x >= 43) return [30, 80, 180];
        return [100, 60, 100];
    });
    const regions = sampleCoverRegions(pixels, W, H);
    const scene = buildScene(regions);

    const leftHue = hueOf(scene.left);
    const rightHue = hueOf(scene.right);
    assert.ok(leftHue < 20 || leftHue > 340, `left hue=${leftHue}`);
    assert.ok(rightHue > 200 && rightHue < 240, `right hue=${rightHue}`);
    assert.equal(scene.regionSource.left, 'left');
    assert.equal(scene.regionSource.right, 'edge');
});

test('亮底自动改用深色文字（对比度仍达标）', () => {
    const regions = sampleCoverRegions(fill(W, H, () => [210, 160, 110]), W, H);
    const scene = buildScene(regions, { maxSceneLuminance: 0.5 });
    assert.ok(relativeLuminance(scene.right) > 0.18, '该用例应落在浅色文字不适用的亮度区间');
    assert.ok(scene.title.r < 40 && scene.title.g < 40 && scene.title.b < 40, '应改用深色标题');
    assert.ok(contrastRatio(scene.right, scene.title) >= 4.5);
    assert.ok(contrastRatio(scene.right, scene.muted) >= 4.0);
});

test('useCoverPalette 模块可加载（浏览器 API 只在函数内部使用）', async () => {
    const module = await import('../src/composables/useCoverPalette.js');
    assert.equal(typeof module.useCoverPalette, 'function');
});

test('standard room keeps warm dark covers distinct without altering the shared scene', () => {
    const red = buildScene(sampleCoverRegions(fill(W,H,() => [94,25,28]), W,H));
    const gold = buildScene(sampleCoverRegions(fill(W,H,() => [221,202,179]), W,H));
    const before = structuredClone(red);
    const warm = standardRoomScene(red,true).left;
    const amber = standardRoomScene(gold,true).left;
    assert.ok(warm.r - warm.b > 45 && amber.g - warm.g > 20);
    assert.deepEqual(red,before);
    assert.equal(standardRoomScene(null,true),null);
    const fallback = sceneFromTheme();
    assert.equal(standardRoomScene(fallback,false),fallback);
});

test('standard gradient endpoints preserve contrast in both themes, including grayscale covers', () => {
    for (const rgb of [[0,0,0],[245,245,245],[220,0,0],[0,220,0],[0,0,220],[0,200,200],[220,0,200],[210,200,0]]) {
        const base = buildScene(sampleCoverRegions(fill(W,H,() => rgb), W,H));
        for (const dark of [true,false]) {
            const scene = standardRoomScene(base,dark);
            const background = dark ? {r:11,g:14,b:21} : {r:244,g:246,b:250};
            const title = dark ? {r:232,g:238,b:252} : {r:15,g:23,b:42};
            const secondary = dark ? {r:181,g:190,b:210} : {r:70,g:82,b:102};
            const canvas = mixRgb(mixRgb(background, scene.right, dark ? .46 : .44), scene.left, dark ? .68 : .72);
            assert.ok(contrastRatio(canvas,title) >= 7, JSON.stringify(canvas));
            assert.ok(contrastRatio(canvas,secondary) >= 4.5, JSON.stringify(canvas));
        }
    }
});
