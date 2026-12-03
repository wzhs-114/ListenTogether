import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { parse } from 'vue/compiler-sfc';

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8');
const readBytes = path => readFileSync(new URL(path, import.meta.url));

function assertPng(png, size, colorType) {
    assert.deepEqual(png.subarray(0, 8), Buffer.from('89504e470d0a1a0a', 'hex'));
    assert.equal(png.readUInt32BE(8), 13);
    assert.equal(png.toString('ascii', 12, 16), 'IHDR');
    assert.equal(png.readUInt32BE(16), size);
    assert.equal(png.readUInt32BE(20), size);
    assert.equal(png[24], 8);
    assert.equal(png[25], colorType);
}

test('browser title and install manifest use the same brand', () => {
    const html = read('../index.html');
    assert.match(html, /<title>ListenTogether · 一起听<\/title>/);
    assert.match(html, /rel="icon" type="image\/svg\+xml" href="\/icons\/listen-together\.svg"/);
    assert.match(html, /rel="apple-touch-icon" href="\/icons\/apple-touch-icon\.png"/);
    const manifest = JSON.parse(read('../public/manifest.webmanifest'));
    assert.equal(manifest.name, 'ListenTogether');
    assert.equal(manifest.short_name, 'ListenTogether');
    assert.equal(manifest.theme_color, '#E8654A');
    assert.deepEqual(manifest.icons, [192, 512].map(size => ({
        src: `/icons/icon-${size}.png`, sizes: `${size}x${size}`, type: 'image/png',
    })));
});

test('desktop and install PNGs have their intended size and alpha format', () => {
    assertPng(readBytes('../../launcher/build/appicon.png'), 1024, 6);
    assertPng(readBytes('../public/icons/apple-touch-icon.png'), 180, 2);
    for (const size of [192, 512]) {
        assertPng(readBytes(`../public/icons/icon-${size}.png`), size, 6);
    }
});

test('Windows icon embeds seven native-size branded PNG frames', () => {
    const ico = readBytes('../../launcher/build/windows/icon.ico');
    assert.notEqual(createHash('sha256').update(ico).digest('hex'),
        '5b629b903add3b0fe897bf7b94dd349593e86aea6cc6873dfc3a0081a55378b6');
    assert.equal(ico.readUInt16LE(0), 0);
    assert.equal(ico.readUInt16LE(2), 1);
    const sizes = [16, 24, 32, 48, 64, 128, 256];
    assert.equal(ico.readUInt16LE(4), sizes.length);

    const directoryEnd = 6 + sizes.length * 16;
    for (const [index, size] of sizes.entries()) {
        const entry = 6 + index * 16;
        assert.equal(ico[entry] || 256, size);
        assert.equal(ico[entry + 1] || 256, size);
        assert.equal(ico.readUInt16LE(entry + 4), 1);
        assert.equal(ico.readUInt16LE(entry + 6), 32);
        const length = ico.readUInt32LE(entry + 8);
        const start = ico.readUInt32LE(entry + 12);
        assert.ok(start >= directoryEnd && start + length <= ico.length, `invalid ${size}px frame span`);
        assertPng(ico.subarray(start, start + length), size, 6);
    }
});

test('the shell and browser favicons share the generated SVG', () => {
    const go = read('../../launcher/pkg/branding/favicon.go');
    const data = go.match(/data:image\/svg\+xml;base64,([A-Za-z0-9+/=]+)/)?.[1];
    assert.ok(data, 'shell favicon data URI is missing');
    assert.equal(Buffer.from(data, 'base64').toString('utf8'), read('../public/icons/listen-together.svg').replace(/\r\n/g, '\n'));
});

test('entry and room headers share the wordmark without attribution links', () => {
    const template = name => parse(read(`../src/components/${name}.vue`)).descriptor.template.content;
    const entry = template('AuthOverlay');
    const room = template('layout/MainLayout');
    const brand = template('RoomBrand');
    assert.match(entry, /<RoomBrand\s*\/>/);
    assert.match(room, /<RoomBrand\s*\/>/);
    assert.match(brand, />ListenTogether<\/span>/);
    for (const header of [entry, room, brand]) {
        assert.doesNotMatch(header, /music\s*party|listen together|pluviiter/i);
    }
});
