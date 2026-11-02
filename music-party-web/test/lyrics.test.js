import test from 'node:test';
import assert from 'node:assert/strict';

import { parseLyrics, alignLyrics, buildLyricLines, MAX_TRANSLATION_DELTA_MS } from '../src/utils/parser.js';
import { createLatestRequest } from '../src/utils/latestRequest.js';

test('parseLyrics: 1/2/3 位小数按毫秒正确换算', () => {
    const lines = parseLyrics('[00:12.3]A\n[00:13.45]B\n[00:14.567]C');
    assert.deepEqual(lines.map((l) => l.time), [12300, 13450, 14567]);
    assert.deepEqual(lines.map((l) => l.text), ['A', 'B', 'C']);
});

test('parseLyrics: 一行多个时间标签生成多行并排序', () => {
    const lines = parseLyrics('[00:20.50][00:10.00]Repeat');
    assert.deepEqual(lines.map((l) => l.time), [10000, 20500]);
    assert.deepEqual(lines.map((l) => l.text), ['Repeat', 'Repeat']);
});

test('parseLyrics: 忽略元数据标签，只保留时间行', () => {
    const lines = parseLyrics('[ar:Artist]\n[ti:Title]\n[00:01.00]Hi');
    assert.equal(lines.length, 1);
    assert.deepEqual(lines[0], { time: 1000, text: 'Hi' });
});

test('parseLyrics: offset 正值提前、负值延后，且不产生负时间', () => {
    const ahead = parseLyrics('[offset:+500]\n[00:10.00]A');
    const behind = parseLyrics('[offset:-500]\n[00:10.00]A');
    const clamped = parseLyrics('[offset:+5000]\n[00:01.00]Early');
    assert.equal(ahead[0].time, 9500);
    assert.equal(behind[0].time, 10500);
    assert.equal(clamped[0].time, 0);
});

test('alignLyrics: 时间戳一致时正常对齐', () => {
    const original = parseLyrics('[00:10.00]原文');
    const translated = parseLyrics('[00:10.00]translated');
    const aligned = alignLyrics(original, translated);
    assert.equal(aligned[0].translation, 'translated');
});

test('alignLyrics: 缺译文时全部留空，不按行号硬拼', () => {
    const original = parseLyrics('[00:10.00]A\n[00:20.00]B');
    const aligned = alignLyrics(original, []);
    assert.deepEqual(aligned.map((l) => l.translation), ['', '']);
});

test('alignLyrics: 500ms 内取最近邻，超出则不匹配', () => {
    const original = parseLyrics('[00:10.00]A\n[00:20.00]B');
    const translated = parseLyrics('[00:10.40]A en\n[00:20.60]B en');
    const aligned = alignLyrics(original, translated);
    assert.equal(aligned[0].translation, 'A en'); // 400ms 内
    assert.equal(aligned[1].translation, '');     // 600ms 超出
    assert.equal(MAX_TRANSLATION_DELTA_MS, 500);
});

test('alignLyrics: 行数相同但时间错位时不按行号拼接', () => {
    const original = parseLyrics('[00:01.00]第一行\n[00:05.00]第二行');
    const translated = parseLyrics('[00:01.20]first\n[00:20.00]second');
    const aligned = alignLyrics(original, translated);
    assert.equal(aligned[0].translation, 'first');
    assert.equal(aligned[1].translation, '');
});

test('alignLyrics: 每条译文最多使用一次，避免重复匹配', () => {
    const original = parseLyrics('[00:10.00]A\n[00:10.40]B');
    const translated = parseLyrics('[00:10.20]shared');
    const aligned = alignLyrics(original, translated);
    const used = aligned.filter((l) => l.translation).length;
    assert.equal(used, 1);
});

test('buildLyricLines: 原文/译文文本合并', () => {
    const aligned = buildLyricLines(
        '[00:10.00]原文\n[00:20.00]第二句',
        '[00:10.10]translated\n[00:20.20]second'
    );
    assert.deepEqual(aligned.map((l) => l.translation), ['translated', 'second']);
});

test('createLatestRequest: 旧请求令牌在开启新请求后失效', () => {
    const guard = createLatestRequest();
    const first = guard.begin();
    assert.equal(guard.isCurrent(first), true);

    const second = guard.begin();
    assert.equal(guard.isCurrent(first), false);
    assert.equal(guard.isCurrent(second), true);

    guard.invalidate();
    assert.equal(guard.isCurrent(second), false);
});

test('createLatestRequest: 模拟旧响应晚到时不污染新状态', async () => {
    const guard = createLatestRequest();
    const state = { lyric: '' };

    const load = (token, value, delay) => new Promise((resolve) => {
        setTimeout(() => {
            if (guard.isCurrent(token)) state.lyric = value;
            resolve();
        }, delay);
    });

    const oldToken = guard.begin();
    const oldRequest = load(oldToken, 'old-song', 30);
    const newToken = guard.begin();
    const newRequest = load(newToken, 'new-song', 10);

    await Promise.all([oldRequest, newRequest]);
    assert.equal(state.lyric, 'new-song');
});
