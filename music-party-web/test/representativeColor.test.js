// test/representativeColor.test.js
//
// 沉浸「全图代表色」纯算法测试（node:test，无浏览器）。
//
// 覆盖：
//   - 绿发封面：右缘灰蓝只占边缘时，代表色仍取全图占主导的绿色簇；
//   - 蓝封面：代表色保持蓝色，少量霓虹红噪点被占比阈值过滤；
//   - 暖封面：代表色落在深棕而不是亮橙高光；
//   - 代表色不是全图 RGB 平均（饱和度显著高于 average）；
//   - 灰图/缺图安全回退，不产生 representative，也不染色；
//   - buildScene 普通输出（left/right/title/muted/raw/source/regionSource）
//     与 0a2ae09 基线一致，新 metadata 不改变普通取色结果；
//   - sampleCoverRegions / createImmersiveScene 不修改输入。
import test from 'node:test';
import assert from 'node:assert/strict';

import {
    buildScene,
    contrastRatio,
    createImmersiveScene,
    relativeLuminance,
    rgbToHsv,
    sampleCoverRegions,
    sceneFromTheme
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
    return rgbToHsv(color.r, color.g, color.b).h;
}

function saturationOf(color) {
    return rgbToHsv(color.r, color.g, color.b).s;
}

test('绿发封面 + 灰蓝右缘：代表色取全图绿色簇，不走右缘灰蓝', () => {
    // 43% 绿色头发、44% 灰蓝背景（占据右缘）、13% 白色。灰蓝面积更大但饱和度低。
    const pixels = fill(W, H, (x, y) => {
        const selector = (x * 7 + y * 13) % 100;
        if (x >= 56) return selector < 30 ? [70, 150, 90] : [150, 160, 175];
        if (selector < 45) return [70, 150, 90];
        if (selector < 85) return [150, 160, 175];
        return [245, 245, 245];
    });
    const regions = sampleCoverRegions(pixels, W, H);
    const representative = regions.representative;

    assert.ok(representative, '应有代表色 metadata');
    const repHue = hueOf(representative.color);
    assert.ok(repHue > 90 && repHue < 160, `代表色应偏绿，实际 hue=${repHue}`);
    assert.ok(representative.color.g > representative.color.r, '绿通道应占优');
    assert.ok(representative.saturation >= 0.4, `代表色饱和度 ${representative.saturation}`);
    assert.ok(representative.edgeShare < 0.3, `代表色不应由右缘驱动 edgeShare=${representative.edgeShare}`);

    // 不是全图 RGB 平均：平均色被白/灰蓝稀释，饱和度明显更低
    assert.ok(
        representative.saturation > saturationOf(regions.average) + 0.25,
        `代表色饱和度 ${representative.saturation} 应显著高于全图平均 ${saturationOf(regions.average)}`
    );

    const scene = buildScene(regions);
    const immersive = createImmersiveScene(scene);

    // 普通输出仍按右缘灰蓝（保持不变），只有沉浸改用代表色
    assert.ok(scene.neutral === false);
    assert.ok(hueOf(scene.right) > 195 && hueOf(scene.right) < 240, `普通右底色仍应由右缘决定 hue=${hueOf(scene.right)}`);
    assert.ok(saturationOf(scene.right) < 0.2, '普通右底色仍是低饱和灰蓝');

    assert.ok(hueOf(immersive.right) > 90 && hueOf(immersive.right) < 160, `沉浸底色应偏绿 hue=${hueOf(immersive.right)}`);
    assert.ok(immersive.right.g > immersive.right.r, '沉浸底色绿通道应占优');
    assert.ok(immersive.right.g > immersive.right.b, '沉浸底色不应回到灰蓝');
    assert.ok(relativeLuminance(immersive.right) <= 0.17, '沉浸底色应足够深，保证浅色歌词可读');
    assert.ok(contrastRatio(immersive.right, immersive.title) >= 3.0);
});

test('蓝封面 + 霓虹红噪点：代表色仍蓝，噪点被占比阈值过滤', () => {
    // 85% 蓝、3% 霓虹红、6% 黑、6% 白。红色占比远低于 representativeMinShare。
    const pixels = fill(W, H, (x, y) => {
        const selector = (x * 11 + y * 17) % 100;
        if (selector < 3) return [255, 0, 0];
        if (selector < 9) return [8, 8, 8];
        if (selector < 15) return [250, 250, 250];
        return [30, 100, 210];
    });
    const regions = sampleCoverRegions(pixels, W, H);
    const rep = regions.representative;

    assert.ok(rep, '应有代表色');
    const repHue = hueOf(rep.color);
    assert.ok(repHue > 195 && repHue < 235, `代表色应保持蓝色 hue=${repHue}`);
    assert.ok(rep.color.b > rep.color.r + 80, `蓝通道应明显占优 ${JSON.stringify(rep.color)}`);
    assert.ok(rep.saturation >= 0.5, `蓝色不应被黑/白噪点冲灰 sat=${rep.saturation}`);

    const immersive = createImmersiveScene(buildScene(regions));
    assert.ok(hueOf(immersive.right) > 195 && hueOf(immersive.right) < 235, `沉浸底色仍蓝 hue=${hueOf(immersive.right)}`);
    assert.ok(immersive.right.b > immersive.right.r + 40, '沉浸底色蓝通道应明显占优');
    assert.ok(saturationOf(immersive.right) >= 0.35, '压暗后仍应保留蓝色饱和度');
});

test('暖封面：代表色落深棕，不被亮橙高光带跑', () => {
    // 55% 深棕、30% 亮橙（同一暖色相簇）、15% 白。
    const pixels = fill(W, H, (x, y) => {
        const selector = (x * 5 + y * 19) % 100;
        if (selector < 55) return [140, 85, 55];
        if (selector < 85) return [240, 140, 40];
        return [250, 250, 250];
    });
    const regions = sampleCoverRegions(pixels, W, H);
    const rep = regions.representative;

    assert.ok(rep);
    assert.ok(hueOf(rep.color) >= 10 && hueOf(rep.color) <= 35, `暖色相应在橙棕区间 hue=${hueOf(rep.color)}`);
    assert.ok(rep.color.r > rep.color.g && rep.color.g > rep.color.b, '暖色通道顺序应保持');

    const immersive = createImmersiveScene(buildScene(regions));
    assert.ok(immersive.right.r > immersive.right.g && immersive.right.g > immersive.right.b, '沉浸底色保持暖色关系');
    assert.ok(relativeLuminance(immersive.right) >= 0.05, `不应压成纯黑 lum=${relativeLuminance(immersive.right)}`);
    assert.ok(relativeLuminance(immersive.right) <= 0.12, `应为深棕而不是亮橙 lum=${relativeLuminance(immersive.right)}`);
    assert.ok(immersive.right.r < 150, `明度应低于亮橙高光 r=${immersive.right.r}`);
});

test('灰图/纯白/纯黑：没有代表色，沉浸安全回退不染色', () => {
    for (const painter of [() => [128, 128, 128], () => [250, 250, 250], () => [8, 8, 8]]) {
        const regions = sampleCoverRegions(fill(W, H, painter), W, H);
        assert.equal(regions.representative, null, '中性图不应产生代表色');
        const scene = buildScene(regions);
        assert.equal('representative' in scene, false, '中性场景不应挂代表色 metadata');
        const immersive = createImmersiveScene(scene);
        assert.deepEqual(immersive, scene, '中性场景应原样深拷贝');

        const theme = sceneFromTheme();
        assert.equal('representative' in theme, false);
        assert.deepEqual(createImmersiveScene(theme), theme);
    }
});

test('buildScene 普通输出保持 0a2ae09 基线（新增 metadata 不改变普通取色）', () => {
    // 90% 白 + 10% 蓝右缘：既有测试用例，基线数值取自 0a2ae09。
    const regions = sampleCoverRegions(
        fill(W, H, (x) => (x < 58 ? [250, 250, 250] : [60, 130, 200])),
        W, H
    );
    const scene = buildScene(regions);

    assert.deepEqual(scene.left, { r: 89, g: 89, b: 89 });
    assert.deepEqual(scene.right, { r: 45, g: 98, b: 150 });
    assert.deepEqual(scene.title, { r: 242, g: 246, b: 249 });
    assert.deepEqual(scene.muted, { r: 196, g: 211, b: 225 });
    assert.deepEqual(scene.base, scene.right);
    assert.deepEqual(scene.raw, {
        left: { r: 250, g: 250, b: 250 },
        right: { r: 60, g: 130, b: 200 }
    });
    assert.equal(scene.source, 'cover');
    assert.equal(scene.neutral, false);
    assert.deepEqual(scene.regionSource, { left: 'left', right: 'edge' });

    // 新增 metadata 只用于沉浸派生；普通输出里存在但不参与左右底色
    assert.ok(scene.representative, '应有可选代表色 metadata');
    assert.ok(hueOf(scene.representative.color) > 195 && hueOf(scene.representative.color) < 235);
});

test('采样与沉浸派生都不修改输入（像素缓冲 / 场景对象）', () => {
    const pixels = fill(W, H, (x, y) => {
        const selector = (x * 3 + y * 7) % 100;
        if (selector < 40) return [70, 150, 90];
        if (selector < 85) return [150, 160, 175];
        return [245, 245, 245];
    });
    const pixelsBefore = Uint8ClampedArray.from(pixels);
    const regions = sampleCoverRegions(pixels, W, H);
    assert.deepEqual(pixels, pixelsBefore, '采样不得修改像素缓冲');

    const scene = buildScene(regions);
    const sceneBefore = structuredClone(scene);
    const immersive = createImmersiveScene(scene);
    assert.deepEqual(scene, sceneBefore, '沉浸派生不得修改输入 scene');
    assert.notEqual(immersive, scene);
    assert.notEqual(immersive.right, scene.right);
    assert.deepEqual(immersive.representative, scene.representative);
});
