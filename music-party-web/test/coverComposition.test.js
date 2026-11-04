import test from 'node:test';
import assert from 'node:assert/strict';
import { buildScene, sampleCoverRegions, sceneFromTheme, createImmersiveScene } from '../src/utils/scenePalette.js';
import { parseOfficialCoverColors } from '../src/utils/officialCoverColors.js';
import { composeCoverScene, coverBlendMask, coverShadeGradient } from '../src/utils/coverComposition.js';

function scene(color = [90, 150, 100]) {
    const pixels = new Uint8ClampedArray(64 * 64 * 4);
    for (let i = 0; i < pixels.length; i += 4) pixels.set([...color, 255], i);
    return buildScene(sampleCoverRegions(pixels, 64, 64));
}
const FINDME = 'V:0.3|M:d8f0e8;d8f0e8|T:30a0d0;30a0d0|B:98d8c0;98d8c0|L:70c0d0;70c0d0|R:c8e8e0;c8e8e0';
const OBSERVING = 'V:0.3|M:d0e868;d0e868|T:d0e888;d0e888|B:d0e888;d0e888|L:e8f0c0;e8f0c0|R:f8f8f8;d0e880';

test('official regional input supplies a consistent cover and background shade', () => {
    const base = { ...scene(), officialColors: parseOfficialCoverColors(FINDME) };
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

test('white-edge alternative is limited to a chromatic custom color and labels its policy', () => {
    const base = { ...scene(), officialColors: parseOfficialCoverColors(OBSERVING) };
    const out = composeCoverScene(base);
    assert.equal(out.coverComposition.dim, 0.08);
    assert.equal(out.coverComposition.colorSource, 'official-custom-fallback');
    assert.ok(out.right.g > out.right.r && out.right.r > out.right.b);
    assert.ok(out.right.g - out.right.b > 35, 'white edge retains the green album atmosphere');
    const gray = { ...base, officialColors: parseOfficialCoverColors(OBSERVING.replace('f8f8f8;d0e880', 'f8f8f8;f8f8f8')) };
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
