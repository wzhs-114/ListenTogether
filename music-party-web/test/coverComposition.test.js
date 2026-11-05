import test from 'node:test';
import assert from 'node:assert/strict';
import {
    buildScene,
    sampleCoverRegions,
    sceneFromTheme,
    createImmersiveScene,
    relativeLuminance,
    rgbToHsl
} from '../src/utils/scenePalette.js';
import { parseOfficialCoverColors } from '../src/utils/officialCoverColors.js';
import { composeCoverScene, coverBlendMask, coverShadeGradient } from '../src/utils/coverComposition.js';

/** Uniform chromatic cover pixels -> a normal 'cover' scene (not neutral). */
function scene(color = [90, 150, 100]) {
    const pixels = new Uint8ClampedArray(64 * 64 * 4);
    for (let i = 0; i < pixels.length; i += 4) pixels.set([...color, 255], i);
    return buildScene(sampleCoverRegions(pixels, 64, 64));
}

/**
 * Uniform pixels cannot express "mean vs dominant cluster", so the metadata that
 * real covers carry is attached explicitly (values from the real covers used as
 * acceptance inputs; see .tools/qa/cover-correction-review-20261105b).
 */
function sceneWithMetadata({ average, representative } = {}) {
    const base = scene();
    return {
        ...base,
        ...(average ? { average } : {}),
        ...(representative
            ? { representative: { ...base.representative, color: representative } }
            : {})
    };
}

const FINDME = 'V:0.3|M:d8f0e8;d8f0e8|T:30a0d0;30a0d0|B:98d8c0;98d8c0|L:70c0d0;70c0d0|R:c8e8e0;c8e8e0';
const OBSERVING = 'V:0.3|M:d0e868;d0e868|T:d0e888;d0e888|B:d0e888;d0e888|L:e8f0c0;e8f0c0|R:f8f8f8;d0e880';
// Real CDN header for 《わらわを俗世へ連れてって！》 (3450889750): a near-white,
// faintly tinted edge domain (#f0f0e8) with a pale green custom (#d8e0c8).
const WARAWA = 'V:0.3|M:f0f0e0;8098a8|T:f0f8e8;8898a0|B:5088b0;5088b0|L:f0f8e8;d8e0d0|R:f0f0e8;d8e0c8';

// Real cover metadata (64x64 region sampling) for the acceptance images.
const FINDME_META = {
    average: { r: 155, g: 191, b: 187 },
    representative: { r: 84, g: 176, b: 206 }
};
const OBSERVING_META = {
    average: { r: 174, g: 178, b: 162 },
    representative: { r: 162, g: 174, b: 118 }
};
const WARAWA_META = {
    average: { r: 173, g: 182, b: 179 },
    representative: { r: 105, g: 137, b: 159 }
};

test('official regional input supplies a consistent cover and background shade', () => {
    const base = { ...sceneWithMetadata(FINDME_META), officialColors: parseOfficialCoverColors(FINDME) };
    const before = structuredClone(base);
    const out = composeCoverScene(base);
    assert.equal(out.coverComposition.dim, 0.16);
    assert.equal(out.coverComposition.colorSource, 'official-domain');
    assert.deepEqual(out.left, { r: 168, g: 195, b: 188 });
    // The far edge approaches the independently observed SDK pixel (135,157,151).
    for (const [key, expected] of Object.entries({ r: 135, g: 157, b: 151 })) {
        assert.ok(Math.abs(out.right[key] - expected) <= 2);
    }
    assert.deepEqual(base, before, 'normal mode scene and frozen metadata are unchanged');
});

test('near-white edge guard uses RGB chroma and blends custom with the cover mean', () => {
    const base = { ...sceneWithMetadata(WARAWA_META), officialColors: parseOfficialCoverColors(WARAWA) };
    const edge = base.officialColors.right.domain;
    // HSL saturation of this pale edge is 0.21 (> the old 0.08 threshold) purely
    // because the denominator collapses near white; chroma is only ~8/255.
    assert.ok(rgbToHsl(edge.r, edge.g, edge.b).s > 0.2);
    assert.ok((Math.max(edge.r, edge.g, edge.b) - Math.min(edge.r, edge.g, edge.b)) / 255 < 0.05);

    const out = composeCoverScene(base);
    assert.equal(out.coverComposition.dim, 0.16);
    assert.equal(out.coverComposition.colorSource, 'official-custom-fallback');
    const hue = rgbToHsl(out.right.r, out.right.g, out.right.b).h;
    // custom hue 80 + cover mean hue 160 -> circular blend ~120.
    assert.ok(hue >= 114 && hue <= 126, `soft background hue ${hue}`);
    assert.ok(Math.abs(out.right.r - out.right.b) <= 3, 'green background keeps r~b');
    assert.ok(out.right.g - out.right.b >= 22, 'soft green, not neutral gray');
    const luminance = relativeLuminance(out.right);
    assert.ok(luminance >= 0.1 && luminance <= 0.16, `soft luminance ${luminance}`);
    assert.equal(out.coverComposition.soft.hue, 120);
    assert.equal(out.coverComposition.soft.blendedWithAverage, true);
});

test('pale chromatic custom no longer turns a neutral edge into a tinted canvas', () => {
    const header = 'V:0.3|M:d8f0e8;d8f0e8|T:30a0d0;30a0d0|B:98d8c0;98d8c0|L:70c0d0;70c0d0|R:f8f8f8;f0f0e8';
    const base = { ...sceneWithMetadata(WARAWA_META), officialColors: parseOfficialCoverColors(header) };
    const out = composeCoverScene(base);
    // #f0f0e8 reports HSL S=0.21 but is effectively neutral; it must not be
    // treated as a chromatic custom color (the old code made it olive).
    assert.equal(out.coverComposition.colorSource, 'official-domain');
    assert.equal(out.right.r, out.right.g);
    assert.equal(out.right.g, out.right.b);
});

test('white-edge fallback keeps the image hue: blue stays blue, warm stays warm', () => {
    const blueHeader = 'V:0.3|M:d8e8f8;d8e8f8|T:d0e0f8;d0e0f8|B:c8dcf0;c8dcf0|L:e8f0f8;e8f0f8|R:e8f0f8;90b0d8';
    const blue = composeCoverScene({
        ...sceneWithMetadata({
            average: { r: 150, g: 170, b: 205 },
            representative: { r: 90, g: 130, b: 210 }
        }),
        officialColors: parseOfficialCoverColors(blueHeader)
    });
    const blueHue = rgbToHsl(blue.right.r, blue.right.g, blue.right.b).h;
    assert.equal(blue.coverComposition.colorSource, 'official-custom-fallback');
    assert.ok(blueHue >= 195 && blueHue <= 235, `blue hue ${blueHue}`);
    assert.ok(blue.right.b > blue.right.r && blue.right.b > blue.right.g);

    const warmHeader = 'V:0.3|M:f8f0e8;f8f0e8|T:f8f0e8;f8f0e8|B:f0e8d8;f0e8d8|L:f8f0e8;f8f0e8|R:f5efe8;d8b890';
    const warm = composeCoverScene({
        ...sceneWithMetadata({
            average: { r: 210, g: 190, b: 160 },
            representative: { r: 200, g: 160, b: 110 }
        }),
        officialColors: parseOfficialCoverColors(warmHeader)
    });
    const warmHue = rgbToHsl(warm.right.r, warm.right.g, warm.right.b).h;
    assert.equal(warm.coverComposition.colorSource, 'official-custom-fallback');
    assert.ok(warmHue >= 25 && warmHue <= 55, `warm hue ${warmHue}`);
    assert.ok(warm.right.r > warm.right.g && warm.right.g > warm.right.b);
});

test('gray or near-gray mean keeps the custom hue instead of blending toward hue 0', () => {
    // Regression: a gray mean reports HSV h=0, so blending it with a blue custom
    // rotated the canvas toward magenta/purple. Only a mean with real chroma may
    // contribute its hue.
    const header = 'V:0.3|M:d8e8f8;d8e8f8|T:d0e0f8;d0e0f8|B:c8dcf0;c8dcf0|L:e8f0f8;e8f0f8|R:f8f8f8;90b0d8';
    const custom = parseOfficialCoverColors(header).right.custom;
    const customHue = rgbToHsl(custom.r, custom.g, custom.b).h;
    const means = [
        { r: 127, g: 127, b: 127 }, // gray: chroma 0
        { r: 127, g: 128, b: 127 }  // 1-level rounding noise: chroma 1/255
    ];
    for (const average of means) {
        const out = composeCoverScene({
            ...sceneWithMetadata({ average, representative: { r: 90, g: 130, b: 210 } }),
            officialColors: parseOfficialCoverColors(header)
        });
        assert.equal(out.coverComposition.colorSource, 'official-custom-fallback');
        assert.equal(out.coverComposition.soft.blendedWithAverage, false);
        const hue = rgbToHsl(out.right.r, out.right.g, out.right.b).h;
        assert.ok(Math.abs(hue - customHue) <= 6, `hue ${hue} vs custom ${customHue}`);
        assert.ok(out.right.b > out.right.g && out.right.g > out.right.r, 'still blue, not magenta');
    }
});

test('white-edge fallback lowers the yellow cast of the previous Observing clamp', () => {
    const base = { ...sceneWithMetadata(OBSERVING_META), officialColors: parseOfficialCoverColors(OBSERVING) };
    const out = composeCoverScene(base);
    assert.equal(out.coverComposition.dim, 0.08);
    assert.equal(out.coverComposition.colorSource, 'official-custom-fallback');
    assert.ok(out.right.g > out.right.r && out.right.r > out.right.b);
    // This cover's own mean hue is ~75, so the hue is not pushed green; the
    // improvement is lower saturation / higher blue, i.e. a softer green canvas
    // instead of the previous olive (yellow index 43).
    const yellowIndex = (out.right.r + out.right.g) / 2 - out.right.b;
    assert.ok(yellowIndex <= 30, `yellow index ${yellowIndex}`);
    assert.ok(out.right.g - out.right.b >= 20, `green separation ${out.right.g - out.right.b}`);
    const luminance = relativeLuminance(out.right);
    assert.ok(luminance >= 0.12 && luminance <= 0.18, `soft luminance ${luminance}`);

    const gray = {
        ...base,
        officialColors: parseOfficialCoverColors(OBSERVING.replace('f8f8f8;d0e880', 'f8f8f8;f8f8f8'))
    };
    const neutral = composeCoverScene(gray);
    assert.equal(neutral.coverComposition.colorSource, 'official-domain');
    assert.equal(neutral.right.r, neutral.right.g);
    assert.equal(neutral.right.g, neutral.right.b);
});

test('missing header uses the local scene, and gray artwork and missing artwork stay neutral', () => {
    const base = scene();
    const previous = createImmersiveScene(base);
    const out = composeCoverScene(base);
    assert.equal(out.coverComposition.colorSource, 'local');
    assert.deepEqual(out.left, previous.left);
    const gray = composeCoverScene(scene([150, 150, 150]));
    assert.equal(gray.right.r, gray.right.g);
    assert.equal(gray.right.g, gray.right.b);
    const theme = sceneFromTheme();
    assert.deepEqual(composeCoverScene(theme), theme);
    assert.equal(composeCoverScene(null), null);
});

test('CSS blend stays opaque through half the cover and shade stays monotonic and bounded', () => {
    const mask = coverBlendMask();
    assert.ok(mask.includes('/ 1) 50%'));
    assert.ok(mask.includes('/ 0) 100%'));
    for (const [cover, width] of [[1032, 1920], [660, 1024], [360, 760]]) {
        const shade = coverShadeGradient(cover, width);
        const stops = [...shade.matchAll(/\/ ([\d.]+)\) ([\d.]+)%/g)].map(m => m.slice(1).map(Number));
        assert.ok(stops.length >= 10);
        assert.deepEqual(stops.at(-1), [0.2, 100]);
        for (let i = 1; i < stops.length; i++) {
            assert.ok(stops[i][0] >= stops[i - 1][0] && stops[i][0] <= 0.2);
            assert.ok(stops[i][1] >= stops[i - 1][1] && stops[i][1] <= 100);
        }
    }
});
