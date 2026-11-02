// src/utils/parser.js
//
// LRC 解析与双语对齐（纯函数，便于 node:test 覆盖）
//
// 支持：
//   - 1/2/3 位小数：[00:12.3] / [00:12.34] / [00:12.345]
//   - 一行多个时间标签：[00:10.00][00:20.50]同一句歌词
//   - [offset:+/-毫秒]：正值表示歌词整体提前（effective = raw - offset）
//   - 忽略 [ar:] / [ti:] / [al:] 等元数据标签
//
// 译文对齐：
//   按时间戳取最近的一行，最大偏差 500ms；超出偏差视为未翻译。
//   不使用“行数相同就按行号拼”的兜底，避免错位歌词。
const TIME_EXP = /\[(\d{1,3}):(\d{2})(?:[.:](\d{1,3}))?\]/g;
const OFFSET_EXP = /\[offset:\s*([+-]?\d+)\s*\]/i;

export const MAX_TRANSLATION_DELTA_MS = 500;

/** 把 1/2/3 位小数转换为毫秒（1 位 = 0.1s，2 位 = 0.01s，3 位 = 0.001s）。 */
function fractionToMs(rawFraction) {
    if (!rawFraction) return 0;
    return parseInt(rawFraction.padEnd(3, '0').slice(0, 3), 10) || 0;
}

/**
 * 解析 LRC 文本为按时间升序的行。
 * @param {string} lrcString
 * @returns {{time:number,text:string}[]}
 */
export function parseLyrics(lrcString) {
    if (typeof lrcString !== 'string' || lrcString.length === 0) return [];

    const text = lrcString.replace(/^\uFEFF/, '').replace(/\r\n?/g, '\n');
    const offsetMatch = OFFSET_EXP.exec(text);
    const offset = offsetMatch ? (parseInt(offsetMatch[1], 10) || 0) : 0;

    const result = [];
    for (const rawLine of text.split('\n')) {
        TIME_EXP.lastIndex = 0;
        const times = [];
        let match;
        while ((match = TIME_EXP.exec(rawLine)) !== null) {
            const minutes = parseInt(match[1], 10);
            const seconds = parseInt(match[2], 10);
            const ms = fractionToMs(match[3]);
            times.push(minutes * 60 * 1000 + seconds * 1000 + ms);
        }
        if (times.length === 0) continue;

        const body = rawLine.replace(TIME_EXP, '').trim();
        if (!body) continue;

        for (const rawTime of times) {
            result.push({
                time: Math.max(0, rawTime - offset),
                text: body
            });
        }
    }

    result.sort((a, b) => a.time - b.time);
    return result;
}

/**
 * 按时间戳（最近邻、最大 500ms、每行译文最多用一次）把译文对齐到原文。
 * @param {{time:number,text:string}[]} originalLines
 * @param {{time:number,text:string}[]} translatedLines
 * @param {number} maxDeltaMs
 * @returns {{time:number,text:string,translation:string}[]}
 */
export function alignLyrics(originalLines, translatedLines, maxDeltaMs = MAX_TRANSLATION_DELTA_MS) {
    const original = Array.isArray(originalLines) ? originalLines : [];
    const translated = Array.isArray(translatedLines) ? translatedLines : [];
    if (original.length === 0) return [];

    if (translated.length === 0) {
        return original.map((line) => ({ ...line, translation: '' }));
    }

    const used = new Array(translated.length).fill(false);
    return original.map((line) => {
        let bestIndex = -1;
        let bestDelta = Infinity;
        for (let i = 0; i < translated.length; i++) {
            if (used[i]) continue;
            const delta = Math.abs(translated[i].time - line.time);
            if (delta < bestDelta) {
                bestDelta = delta;
                bestIndex = i;
            }
        }
        if (bestIndex >= 0 && bestDelta <= maxDeltaMs) {
            used[bestIndex] = true;
            return { ...line, translation: translated[bestIndex].text };
        }
        return { ...line, translation: '' };
    });
}

/**
 * 便捷合并：原文/译文 LRC 文本 → 带 translation 的行数组。
 */
export function buildLyricLines(originalText, translatedText, maxDeltaMs = MAX_TRANSLATION_DELTA_MS) {
    return alignLyrics(parseLyrics(originalText), parseLyrics(translatedText), maxDeltaMs);
}
