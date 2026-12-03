import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { parse } from 'vue/compiler-sfc';

const read = path => readFileSync(new URL(path, import.meta.url), 'utf8');

test('browser title and install manifest use the same brand', () => {
    assert.match(read('../index.html'), /<title>ListenTogether · 一起听<\/title>/);
    const manifest = JSON.parse(read('../public/manifest.webmanifest'));
    assert.equal(manifest.name, 'ListenTogether');
    assert.equal(manifest.short_name, 'ListenTogether');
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
