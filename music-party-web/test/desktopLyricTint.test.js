import test from 'node:test';
import assert from 'node:assert/strict';
import { desktopLyricTint } from '../src/utils/desktopLyricTint.js';

test('desktop lyrics use the same representative cover color as the renderer', () => {
    const scene = { source: 'cover', representative: { color: { r: 91, g: 139, b: 219 } },
        raw: { right: { r: 121, g: 30, b: 12 } } };
    assert.equal(desktopLyricTint(scene), 0x5b8bdb);
    delete scene.representative;
    assert.equal(desktopLyricTint(scene), 0x791e0c);
});

test('unavailable, neutral and invalid cover colors leave native fallback intact', () => {
    const cover = raw => ({ source: 'cover', raw: { right: raw } });
    for (const scene of [null, { source: 'theme' }, { source: 'neutral' },
        cover({ r: 205, g: 208, b: 210 }), cover({ r: 11, g: -5, b: 210 })]) {
        assert.equal(desktopLyricTint(scene), undefined);
    }
});
