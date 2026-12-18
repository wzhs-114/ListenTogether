// src/utils/scenePalette.js
//
// 封面「场景取色」纯算法（不依赖 DOM / Vue / 浏览器 API，可在 node:test 中直接验证）。
//
// 目标：从封面像素中抽取一套可用于「沉浸画布 + 底栏」的场景颜色，而不是全图等权均色。
//
// 采样策略：
//   1. 按像素网格扫描（浏览器侧固定 64×64 缩略采样，见 SCENE_SAMPLE_GRID），
//      透明像素（alpha < 128）不参与统计。
//   2. 彩色判定：HSV 饱和度 >= 0.12，且排除「接近纯白」与「接近纯黑」像素，
//      避免白底/黑边/透明区把主色冲淡成灰色。
//   3. 彩色像素先按色相聚类（30° 一档，取 ±30° 的主色相家族）；
//      再在主色相家族内按 HSV value 取「较低明度分位带」[q10, q30] 求加权均色。
//      这样暖色边缘会延续稳健的深色背景，而不是被亮橙叶片/高光带跑；
//      蓝色边缘则自然落在高明度带，不会被一律混黑。
//   4. 均色按 RGB 三通道等比压暗（默认 ×0.75），保留原始 RGB 色彩关系；
//      不使用 HSL 直接压 lightness（那会把蓝色推向鲜艳青色）。
//   5. 分区：左 1/3、右 1/3、右缘 12% 三条带分别统计；
//      右缘带再按「越靠右权重越高 + 垂直中线权重更高」加权，
//      因为画布是从封面右缘向右侧延续的。
//   6. 右底色优先级：右缘彩色簇 → 右区彩色簇 → 全图主簇 → 中性均值；
//      白边/黑边只会进入「中性均值」，不会污染彩色主色。
//      左侧独立取色：左侧大片白色时输出中性灰，不再回退成整图蓝主色。
//   7. 另算一个「全图代表色」（regions.representative）：按彩色簇占比 + 饱和度
//      + 少量边缘亲和打分，过滤小面积高饱和噪点，取簇内中低明度带均色。
//      连同整图均值（regions.average）一起作为可选 metadata 挂在 buildScene 输出上，
//      供 createImmersiveScene 合成浅柔灰青/灰绿：均值提供整幅图的色相倾向，
//      代表色补饱和度与明暗。普通输出不被 metadata 改变。
//
// 场景化（buildScene）：
//   - 彩色区域使用上面的「分位带均色 × RGB 压暗」，再按相对亮度上限做等比压暗，
//     保证浅色文字有对比，同时不改变色相/饱和度关系。
//   - 灰/黑白图输出稳定的中性灰场景；文字色按背景亮度自动选深/浅，并满足对比度目标。
//   - 缺图/失败场景使用主题 token（sceneFromTheme），与个人浅色/深色设置一致。
//
// 颜色统一用 { r, g, b }（0~255 整数）表示；对外 CSS 变量为 "r g b" 三元组。

import { cloneOfficialColors } from './officialCoverColors.js';

/** 浏览器侧推荐的缩略采样边长（64×64 = 4096 像素）。 */
export const SCENE_SAMPLE_GRID = 64;

/** 场景化默认参数：可在测试里通过 options 覆盖。 */
export const SCENE_DEFAULTS = Object.freeze({
    alphaThreshold: 128,
    minSaturation: 0.12,
    nearWhiteValue: 0.96,
    nearWhiteSaturation: 0.18,
    nearBlackValue: 0.10,
    // 整图彩色像素占比低于该值时，标记为中性图（仅元数据，不再强制左右都变灰）
    neutralChromaticRatio: 0.12,
    // 单分区内彩色簇占比低于该值时，该分区按中性均值处理
    regionChromaticRatio: 0.15,
    leftEndRatio: 1 / 3,
    rightStartRatio: 2 / 3,
    edgeStartRatio: 0.88,
    // 主色相家族容差：±30°（相邻两个 30° 色相档）
    hueToleranceDegrees: 30,
    // 低明度分位带：排除最暗 10%（微小黑点）与最亮 70%（高光/亮叶片）
    bandLowQuantile: 0.10,
    bandHighQuantile: 0.30,
    // 分位带面积不足时自动放宽
    bandMinShare: 0.08,
    // 边缘均色的 RGB 等比压暗系数（保留色彩关系，不做 HSL lightness 压缩）
    edgeRgbScale: 0.75,
    // 没有分位带时的兜底簇颜色压暗系数
    fallbackRgbScale: 0.85,
    // 场景底色相对亮度上限：保证浅色文字对比
    maxSceneLuminance: 0.175,
    // 中性回退的亮度区间：稳定、不过亮也不过黑
    minNeutralLuminance: 0.02,
    maxNeutralLuminance: 0.10,
    // 沉浸代表色：全图色簇内至少占彩色像素的比例（过滤小面积高饱和噪点）
    representativeMinShare: 0.06,
    // 代表簇打分：占比为主，饱和度其次，边缘亲和只作小幅修正（避免只追右缘）
    representativeShareWeight: 0.60,
    representativeSaturationWeight: 0.35,
    representativeEdgeWeight: 0.05,
    // 代表色取值带：排除极端暗部/高光，保留真正的大面积色
    representativeBandLowQuantile: 0.20,
    representativeBandHighQuantile: 0.55,
    // 背景亮度高于该阈值时改用深色文字
    darkTextThreshold: 0.18,
    titleContrastTarget: 4.5,
    mutedContrastTarget: 4.0
});

/** 缺图时使用的主题兜底（与 style.css 默认 token 保持一致）。 */
export const THEME_FALLBACK = Object.freeze({
    light: Object.freeze({
        bg: Object.freeze({ r: 249, g: 250, b: 251 }),
        title: Object.freeze({ r: 17, g: 24, b: 39 }),
        muted: Object.freeze({ r: 107, g: 114, b: 128 })
    }),
    dark: Object.freeze({
        bg: Object.freeze({ r: 15, g: 17, b: 21 }),
        title: Object.freeze({ r: 240, g: 243, b: 247 }),
        muted: Object.freeze({ r: 152, g: 160, b: 171 })
    })
});

// ---------------------------------------------------------------------------
// 基础颜色数学
// ---------------------------------------------------------------------------

export function clamp(value, min, max) {
    return Math.min(max, Math.max(min, value));
}

function clampByte(value) {
    return Number.isFinite(value) ? clamp(Math.round(value), 0, 255) : 0;
}

/** 规范化为 {r,g,b}；非法输入返回 null。 */
export function normalizeRgb(color) {
    if (!color || typeof color !== 'object') return null;
    return { r: clampByte(color.r), g: clampByte(color.g), b: clampByte(color.b) };
}

export function rgbToHsv(r, g, b) {
    const rn = clampByte(r) / 255;
    const gn = clampByte(g) / 255;
    const bn = clampByte(b) / 255;
    const max = Math.max(rn, gn, bn);
    const min = Math.min(rn, gn, bn);
    const delta = max - min;
    let h = 0;
    if (delta !== 0) {
        if (max === rn) h = ((gn - bn) / delta) % 6;
        else if (max === gn) h = (bn - rn) / delta + 2;
        else h = (rn - gn) / delta + 4;
        h *= 60;
        if (h < 0) h += 360;
    }
    return { h, s: max === 0 ? 0 : delta / max, v: max };
}

export function rgbToHsl(r, g, b) {
    const rn = clampByte(r) / 255;
    const gn = clampByte(g) / 255;
    const bn = clampByte(b) / 255;
    const max = Math.max(rn, gn, bn);
    const min = Math.min(rn, gn, bn);
    const l = (max + min) / 2;
    let h = 0;
    let s = 0;
    if (max !== min) {
        const delta = max - min;
        s = l > 0.5 ? delta / (2 - max - min) : delta / (max + min);
        if (max === rn) h = (gn - bn) / delta + (gn < bn ? 6 : 0);
        else if (max === gn) h = (bn - rn) / delta + 2;
        else h = (rn - gn) / delta + 4;
        h *= 60;
    }
    return { h, s, l };
}

/** WCAG 相对亮度（0~1）。 */
export function relativeLuminance(color) {
    const channel = (value) => {
        const c = clampByte(value) / 255;
        return c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4);
    };
    return 0.2126 * channel(color.r) + 0.7152 * channel(color.g) + 0.0722 * channel(color.b);
}

/** WCAG 对比度（1~21）。 */
export function contrastRatio(a, b) {
    const la = relativeLuminance(a);
    const lb = relativeLuminance(b);
    const lighter = Math.max(la, lb);
    const darker = Math.min(la, lb);
    return (lighter + 0.05) / (darker + 0.05);
}

export function mixRgb(a, b, t) {
    const k = clamp(Number(t) || 0, 0, 1);
    return {
        r: Math.round(a.r + (b.r - a.r) * k),
        g: Math.round(a.g + (b.g - a.g) * k),
        b: Math.round(a.b + (b.b - a.b) * k)
    };
}

/** RGB 三通道等比缩放：保留色彩关系，不做 HSL lightness 压缩。 */
export function scaleRgb(color, factor) {
    const k = Math.max(0, Number(factor) || 0);
    return {
        r: clampByte(color.r * k),
        g: clampByte(color.g * k),
        b: clampByte(color.b * k)
    };
}

function linearToSrgb(value) {
    const c = clamp(value, 0, 1);
    return c <= 0.0031308 ? 12.92 * c : 1.055 * Math.pow(c, 1 / 2.4) - 0.055;
}

/** 色相距离（度，处理 0/360 环绕）。 */
export function hueDistance(a, b) {
    const ha = ((Number(a) || 0) % 360 + 360) % 360;
    const hb = ((Number(b) || 0) % 360 + 360) % 360;
    const diff = Math.abs(ha - hb);
    return Math.min(diff, 360 - diff);
}

// ---------------------------------------------------------------------------
// 像素采样
// ---------------------------------------------------------------------------

function createAccumulator() {
    return {
        weight: 0,
        samples: 0,
        r: 0,
        g: 0,
        b: 0,
        chromaticWeight: 0,
        chromaticR: 0,
        chromaticG: 0,
        chromaticB: 0,
        clusters: new Map(),
        // 彩色像素样本：用于主色相家族 + 低明度分位带
        chromaticSamples: []
    };
}

/** HSV 量化聚类 key：色相 12 档（30°）× 饱和度 3 档 × 明度 3 档。 */
function clusterKey(hsv) {
    const hueBin = Math.min(11, Math.max(0, Math.floor(hsv.h / 30)));
    const satBin = hsv.s >= 0.6 ? 2 : hsv.s >= 0.32 ? 1 : 0;
    const valBin = hsv.v >= 0.65 ? 2 : hsv.v >= 0.3 ? 1 : 0;
    return hueBin * 9 + satBin * 3 + valBin;
}

function addSample(acc, r, g, b, weight, hsv, chromatic) {
    if (!(weight > 0)) return;
    acc.weight += weight;
    acc.samples += 1;
    acc.r += r * weight;
    acc.g += g * weight;
    acc.b += b * weight;
    if (!chromatic) return;
    acc.chromaticWeight += weight;
    acc.chromaticR += r * weight;
    acc.chromaticG += g * weight;
    acc.chromaticB += b * weight;
    acc.chromaticSamples.push({ r, g, b, weight, hue: hsv.h, v: hsv.v });
    const key = clusterKey(hsv);
    let cluster = acc.clusters.get(key);
    if (!cluster) {
        cluster = { weight: 0, r: 0, g: 0, b: 0 };
        acc.clusters.set(key, cluster);
    }
    cluster.weight += weight;
    cluster.r += r * weight;
    cluster.g += g * weight;
    cluster.b += b * weight;
}

function emptyRegion() {
    return {
        color: null,
        average: null,
        chromatic: false,
        chromaticRatio: 0,
        chromaticColor: null,
        sceneColor: null,
        sceneMeta: null,
        samples: 0,
        weight: 0
    };
}

// ---------------------------------------------------------------------------
// 沉浸代表色：全图彩色簇 → 占比 / 饱和度 / 边缘亲和综合打分
// ---------------------------------------------------------------------------
//
// 普通场景的右底色按「右缘 → 右区 → 全图主簇」优先级取色，这对延续封面右缘
// 很稳，但当封面主体色并不在右缘（例如绿发角色、右缘是灰蓝背景）时会只追到
// 右缘的灰蓝。沉浸场景因此额外计算一个「全图代表色」：
//   - 只统计通过彩色/非白/非黑过滤的像素，按 30° 色相簇聚合；
//   - 占比按彩色像素（而不是含白底的全部像素）计算，避免大块白底稀释主色；
//   - 小面积高饱和噪点因簇占比低于 representativeMinShare 被直接排除；
//   - 边缘亲和仅占 5% 权重，用来在同分簇之间偏向封面右缘，不会压过全图占比；
//   - 取代表簇内的中低明度带均色，而不是整簇或全图 RGB 平均。
// 该结果只作为额外 metadata 挂在 buildScene 输出上，供 createImmersiveScene
// 使用；buildScene 的 left/right/title/muted 等既有输出不变。

function createRepresentativeAccumulator() {
    return {
        validPixels: 0,
        chromaticPixels: 0,
        clusters: new Map()
    };
}

function addRepresentativeSample(acc, r, g, b, hsv, nearEdge) {
    const hueBin = Math.min(11, Math.max(0, Math.floor(hsv.h / 30)));
    let cluster = acc.clusters.get(hueBin);
    if (!cluster) {
        cluster = {
            hueCenter: hueBin * 30 + 15,
            weight: 0,
            saturationWeight: 0,
            edgeWeight: 0,
            samples: []
        };
        acc.clusters.set(hueBin, cluster);
    }
    cluster.weight += 1;
    cluster.saturationWeight += hsv.s;
    if (nearEdge) cluster.edgeWeight += 1;
    cluster.samples.push({ r, g, b, v: hsv.v, weight: 1 });
}

function finalizeRepresentative(acc, opts) {
    if (!acc || !(acc.chromaticPixels > 0)) return null;
    let best = null;
    for (const cluster of acc.clusters.values()) {
        const share = cluster.weight / acc.chromaticPixels;
        if (!(share >= opts.representativeMinShare)) continue;
        const saturation = cluster.saturationWeight / cluster.weight;
        const edgeShare = cluster.edgeWeight / cluster.weight;
        const score = opts.representativeShareWeight * share
            + opts.representativeSaturationWeight * saturation
            + opts.representativeEdgeWeight * edgeShare;
        if (!best || score > best.score) {
            best = { cluster, share, saturation, edgeShare, score };
        }
    }
    if (!best) return null;

    const totalWeight = sumWeights(best.cluster.samples);
    if (!(totalWeight > 0)) return null;
    const sorted = best.cluster.samples.slice().sort((a, b) => a.v - b.v);
    let band = selectValueBand(
        sorted,
        opts.representativeBandLowQuantile,
        opts.representativeBandHighQuantile,
        totalWeight
    );
    if (band.weight < totalWeight * opts.bandMinShare) {
        band = selectValueBand(
            sorted,
            Math.max(0, opts.representativeBandLowQuantile - 0.10),
            Math.min(1, opts.representativeBandHighQuantile + 0.15),
            totalWeight
        );
    }
    const color = weightedAverage(band.samples) || weightedAverage(best.cluster.samples);
    if (!color) return null;

    return {
        color,
        share: best.share,
        coverage: best.cluster.weight / acc.validPixels,
        saturation: best.saturation,
        edgeShare: best.edgeShare,
        hue: best.cluster.hueCenter,
        score: best.score
    };
}

function sumWeights(samples) {
    let total = 0;
    for (const sample of samples) total += sample.weight;
    return total;
}

function weightedAverage(samples) {
    const total = sumWeights(samples);
    if (!(total > 0)) return null;
    let r = 0;
    let g = 0;
    let b = 0;
    for (const sample of samples) {
        r += sample.r * sample.weight;
        g += sample.g * sample.weight;
        b += sample.b * sample.weight;
    }
    return {
        r: Math.round(r / total),
        g: Math.round(g / total),
        b: Math.round(b / total)
    };
}

/** 加权分位：samples 需按 v 升序。 */
function weightedQuantile(sorted, quantile, totalWeight) {
    if (!sorted.length) return 0;
    const target = clamp(quantile, 0, 1) * totalWeight;
    let accumulated = 0;
    for (const sample of sorted) {
        accumulated += sample.weight;
        if (accumulated >= target) return sample.v;
    }
    return sorted[sorted.length - 1].v;
}

/** 主色相家族：按色相 30° 档取权重最大的家族中心。 */
function dominantHueCenter(samples) {
    const bins = new Array(12).fill(0);
    for (const sample of samples) {
        const hue = ((sample.hue % 360) + 360) % 360;
        const bin = Math.min(11, Math.max(0, Math.floor(hue / 30)));
        bins[bin] += sample.weight;
    }
    let best = 0;
    for (let i = 1; i < 12; i += 1) {
        if (bins[i] > bins[best]) best = i;
    }
    return best * 30 + 15;
}

function selectValueBand(sorted, lowQuantile, highQuantile, totalWeight) {
    const low = weightedQuantile(sorted, lowQuantile, totalWeight);
    const high = weightedQuantile(sorted, highQuantile, totalWeight);
    const samples = sorted.filter((sample) => sample.v >= low && sample.v <= high);
    return { samples, weight: sumWeights(samples), low, high };
}

/**
 * 主色相家族内的低明度分位带均色：
 *   - 先按色相家族过滤（避免把不同色系混在一起）；
 *   - 取 [q10, q30] 的 value 带（排除微小黑点与高光/亮叶片）；
 *   - 分位带面积不足时自动放宽；
 *   - 最后按 RGB 等比压暗，保留色彩关系。
 */
function deriveSceneColor(samples, opts) {
    if (!samples || samples.length === 0) return { sceneColor: null, sceneMeta: null };
    const totalWeight = sumWeights(samples);
    if (!(totalWeight > 0)) return { sceneColor: null, sceneMeta: null };

    const hueCenter = dominantHueCenter(samples);
    const huePool = samples.filter((sample) => hueDistance(sample.hue, hueCenter) <= opts.hueToleranceDegrees);
    const pool = huePool.length > 0 ? huePool : samples;
    const poolWeight = sumWeights(pool);
    const sorted = pool.slice().sort((a, b) => a.v - b.v);

    let band = selectValueBand(sorted, opts.bandLowQuantile, opts.bandHighQuantile, poolWeight);
    if (band.weight < poolWeight * opts.bandMinShare) {
        band = selectValueBand(
            sorted,
            Math.max(0, opts.bandLowQuantile - 0.05),
            Math.min(1, opts.bandHighQuantile + 0.10),
            poolWeight
        );
    }

    const bandColor = weightedAverage(band.samples);
    if (!bandColor) return { sceneColor: null, sceneMeta: null };

    return {
        sceneColor: scaleRgb(bandColor, opts.edgeRgbScale),
        sceneMeta: {
            dominantHue: hueCenter,
            hueShare: poolWeight / totalWeight,
            valueQuantiles: {
                q05: weightedQuantile(sorted, 0.05, poolWeight),
                q10: weightedQuantile(sorted, 0.10, poolWeight),
                q20: weightedQuantile(sorted, 0.20, poolWeight),
                q30: weightedQuantile(sorted, 0.30, poolWeight),
                q50: weightedQuantile(sorted, 0.50, poolWeight)
            },
            bandLow: band.low,
            bandHigh: band.high,
            bandShare: band.weight / totalWeight,
            rgbScale: opts.edgeRgbScale,
            bandColor
        }
    };
}

function finalizeRegion(acc, chromaticThreshold, opts) {
    if (!acc || !(acc.weight > 0)) return emptyRegion();
    const average = {
        r: Math.round(acc.r / acc.weight),
        g: Math.round(acc.g / acc.weight),
        b: Math.round(acc.b / acc.weight)
    };
    const chromaticRatio = acc.chromaticWeight / acc.weight;
    let top = null;
    for (const cluster of acc.clusters.values()) {
        if (!top || cluster.weight > top.weight) top = cluster;
    }
    const chromaticColor = top && top.weight > 0
        ? {
            r: Math.round(top.r / top.weight),
            g: Math.round(top.g / top.weight),
            b: Math.round(top.b / top.weight)
        }
        : null;
    const chromatic = !!chromaticColor && chromaticRatio >= chromaticThreshold;
    const derived = chromatic
        ? deriveSceneColor(acc.chromaticSamples, opts)
        : { sceneColor: null, sceneMeta: null };
    return {
        color: chromatic ? chromaticColor : average,
        average,
        chromatic,
        chromaticRatio,
        chromaticColor,
        sceneColor: chromatic
            ? (derived.sceneColor || scaleRgb(chromaticColor, opts.edgeRgbScale))
            : null,
        sceneMeta: derived.sceneMeta,
        samples: acc.samples,
        weight: acc.weight
    };
}

function emptyResult(reason) {
    return {
        ok: false,
        reason,
        width: 0,
        height: 0,
        validPixels: 0,
        transparentPixels: 0,
        chromaticRatio: 0,
        neutral: true,
        average: null,
        dominant: emptyRegion(),
        left: emptyRegion(),
        right: emptyRegion(),
        edge: emptyRegion(),
        representative: null
    };
}

/**
 * 从 RGBA 像素缓冲采样主色与左/右/边缘分区色。
 *
 * 除既有分区外，还会返回 `representative`（全图代表色 metadata | null）：
 * { color, share, coverage, saturation, edgeShare, hue, score }。
 * 该字段不参与 buildScene 的普通颜色输出。
 *
 * @param {Uint8ClampedArray|Uint8Array|number[]} pixels RGBA 排列的像素
 * @param {number} width
 * @param {number} height
 * @param {Partial<typeof SCENE_DEFAULTS>} [options]
 */
export function sampleCoverRegions(pixels, width, height, options = {}) {
    const opts = { ...SCENE_DEFAULTS, ...options };
    if (!pixels || !Number.isFinite(width) || !Number.isFinite(height) || width <= 0 || height <= 0) {
        return emptyResult('invalid input');
    }
    const w = Math.floor(width);
    const h = Math.floor(height);
    if (pixels.length < w * h * 4) return emptyResult('pixel buffer too small');

    const total = createAccumulator();
    const left = createAccumulator();
    const right = createAccumulator();
    const edge = createAccumulator();
    const representativeAcc = createRepresentativeAccumulator();

    const leftEnd = w * opts.leftEndRatio;
    const rightStart = w * opts.rightStartRatio;
    const edgeStart = Math.floor(w * opts.edgeStartRatio);
    const centerY = (h - 1) / 2;
    const edgeSpan = Math.max(1, w - 1 - edgeStart);

    let validPixels = 0;
    let transparentPixels = 0;
    let chromaticPixels = 0;

    for (let y = 0; y < h; y += 1) {
        for (let x = 0; x < w; x += 1) {
            const offset = (y * w + x) * 4;
            const alpha = pixels[offset + 3];
            if (alpha < opts.alphaThreshold) {
                transparentPixels += 1;
                continue;
            }
            validPixels += 1;
            representativeAcc.validPixels += 1;
            const r = pixels[offset];
            const g = pixels[offset + 1];
            const b = pixels[offset + 2];
            const hsv = rgbToHsv(r, g, b);
            const nearWhite = hsv.v >= opts.nearWhiteValue && hsv.s <= opts.nearWhiteSaturation;
            const nearBlack = hsv.v <= opts.nearBlackValue;
            const chromatic = hsv.s >= opts.minSaturation && !nearWhite && !nearBlack;
            if (chromatic) {
                chromaticPixels += 1;
                representativeAcc.chromaticPixels += 1;
                addRepresentativeSample(representativeAcc, r, g, b, hsv, x >= edgeStart);
            }

            addSample(total, r, g, b, 1, hsv, chromatic);
            if (x < leftEnd) addSample(left, r, g, b, 1, hsv, chromatic);
            if (x >= rightStart) addSample(right, r, g, b, 1, hsv, chromatic);
            if (x >= edgeStart) {
                // 越靠右、越靠垂直中线，权重越高：画布从右缘中线向右侧延续
                const xWeight = 0.5 + 0.5 * ((x - edgeStart) / edgeSpan);
                const yWeight = centerY > 0 ? 1 - 0.5 * (Math.abs(y - centerY) / centerY) : 1;
                addSample(edge, r, g, b, xWeight * yWeight, hsv, chromatic);
            }
        }
    }

    if (validPixels === 0) return emptyResult('no opaque pixels');

    const chromaticRatio = chromaticPixels / validPixels;
    return {
        ok: true,
        width: w,
        height: h,
        validPixels,
        transparentPixels,
        chromaticRatio,
        neutral: chromaticRatio < opts.neutralChromaticRatio,
        average: {
            r: Math.round(total.r / total.weight),
            g: Math.round(total.g / total.weight),
            b: Math.round(total.b / total.weight)
        },
        dominant: finalizeRegion(total, opts.neutralChromaticRatio, opts),
        left: finalizeRegion(left, opts.regionChromaticRatio, opts),
        right: finalizeRegion(right, opts.regionChromaticRatio, opts),
        edge: finalizeRegion(edge, opts.regionChromaticRatio, opts),
        representative: finalizeRepresentative(representativeAcc, opts)
    };
}

// ---------------------------------------------------------------------------
// 场景化
// ---------------------------------------------------------------------------

/** 在保持 RGB 比例的前提下，把相对亮度压到上限以内。 */
function capLuminanceByScale(color, maxLuminance) {
    if (relativeLuminance(color) <= maxLuminance) return color;
    let low = 0;
    let high = 1;
    for (let i = 0; i < 26; i += 1) {
        const mid = (low + high) / 2;
        if (relativeLuminance(scaleRgb(color, mid)) <= maxLuminance) low = mid;
        else high = mid;
    }
    return scaleRgb(color, low);
}

/**
 * 把单个区域色转成场景底色：
 *   - 彩色：使用已按 RGB 压暗的分位带均色，再按亮度上限等比压暗；
 *   - 中性：按原始亮度给一个稳定中性灰，限制在可读区间。
 */
function toSceneColor(color, chromatic, opts, preScaled) {
    if (!color) return { r: 0, g: 0, b: 0 };
    if (!chromatic) {
        const luminance = clamp(
            relativeLuminance(color),
            opts.minNeutralLuminance,
            opts.maxNeutralLuminance
        );
        const value = Math.round(linearToSrgb(luminance) * 255);
        return { r: value, g: value, b: value };
    }
    const base = preScaled ? color : scaleRgb(color, opts.fallbackRgbScale);
    return capLuminanceByScale(base, opts.maxSceneLuminance);
}

/** 依据背景亮度选择浅色/深色文字，并保证标题与次级文字对比度。 */
function buildTextColors(base, opts) {
    const bgLuminance = relativeLuminance(base);
    const useLightText = bgLuminance <= opts.darkTextThreshold;
    const extreme = useLightText ? { r: 255, g: 255, b: 255 } : { r: 0, g: 0, b: 0 };
    const titleStart = mixRgb(extreme, base, 0.06);
    const mutedStart = mixRgb(extreme, base, 0.35);
    const title = ensureContrast(base, titleStart, opts.titleContrastTarget, extreme);
    const muted = ensureContrast(base, mutedStart, opts.mutedContrastTarget, extreme);
    return {
        title,
        muted,
        contrast: {
            title: contrastRatio(base, title),
            muted: contrastRatio(base, muted)
        }
    };
}

function ensureContrast(base, foreground, target, extreme) {
    let out = foreground;
    for (let i = 0; i < 80; i += 1) {
        if (contrastRatio(base, out) >= target) break;
        out = mixRgb(out, extreme, 0.1);
    }
    return out;
}

function pickRightSource(regions) {
    if (regions.edge && regions.edge.chromatic) {
        return {
            color: regions.edge.sceneColor || regions.edge.color,
            chromatic: true,
            region: 'edge',
            preScaled: !!regions.edge.sceneColor
        };
    }
    if (regions.right && regions.right.chromatic) {
        return {
            color: regions.right.sceneColor || regions.right.color,
            chromatic: true,
            region: 'right',
            preScaled: !!regions.right.sceneColor
        };
    }
    if (regions.dominant && regions.dominant.chromatic) {
        return {
            color: regions.dominant.sceneColor || regions.dominant.color,
            chromatic: true,
            region: 'dominant',
            preScaled: !!regions.dominant.sceneColor
        };
    }
    return { color: regions.average, chromatic: false, region: 'average', preScaled: false };
}

/**
 * 左侧独立取色：左侧中性（大片白/灰）时输出中性灰，不总回退到全图蓝主色。
 * 只有左侧区域完全没有样本时才用全图主簇兜底。
 */
function pickLeftSource(regions) {
    if (regions.left && regions.left.color) {
        return {
            color: regions.left.sceneColor || regions.left.color,
            chromatic: regions.left.chromatic,
            region: 'left',
            preScaled: !!regions.left.sceneColor
        };
    }
    if (regions.dominant && regions.dominant.chromatic) {
        return {
            color: regions.dominant.sceneColor || regions.dominant.color,
            chromatic: true,
            region: 'dominant',
            preScaled: !!regions.dominant.sceneColor
        };
    }
    return { color: regions.average, chromatic: false, region: 'average', preScaled: false };
}

/**
 * 把采样结果场景化为可直接渲染的颜色集合。
 *
 * @param {ReturnType<typeof sampleCoverRegions>} regions
 * @param {Partial<typeof SCENE_DEFAULTS>} [options]
 */
export function buildScene(regions, options = {}) {
    if (!regions || !regions.ok || !regions.average) return null;
    const opts = { ...SCENE_DEFAULTS, ...options };
    const rightPick = pickRightSource(regions);
    const leftPick = pickLeftSource(regions);

    const right = toSceneColor(rightPick.color, rightPick.chromatic, opts, rightPick.preScaled);
    const left = toSceneColor(leftPick.color, leftPick.chromatic, opts, leftPick.preScaled);
    const text = buildTextColors(right, opts);
    const neutral = !rightPick.chromatic && !leftPick.chromatic;

    const rawRight = regions.edge?.color
        || regions.right?.color
        || regions.dominant?.color
        || regions.average;

    const scene = {
        left,
        right,
        base: right,
        title: text.title,
        muted: text.muted,
        source: neutral ? 'neutral' : 'cover',
        neutral,
        regionSource: { left: leftPick.region, right: rightPick.region },
        raw: {
            left: regions.left?.color || leftPick.color,
            right: rawRight
        },
        contrast: text.contrast
    };

    // 可选 metadata：代表色 + 整图均值，只给 createImmersiveScene 合成柔和综合色。
    // buildScene 的 left/right/title/muted 等既有普通输出保持不变。
    if (regions.average) {
        scene.average = cloneColor(regions.average);
    }
    if (regions.representative && regions.representative.color) {
        scene.representative = {
            ...regions.representative,
            color: cloneColor(regions.representative.color)
        };
    }
    return scene;
}

/**
 * 缺图/失败/无封面时的主题默认场景（跟随个人浅色/深色主题）。
 * 这里不压缩主题色：主题 token 本身已经过对比度设计。
 *
 * @param {{bg?:object,title?:object,muted?:object}} [theme]
 */
export function sceneFromTheme(theme = {}) {
    const bg = normalizeRgb(theme.bg) || { ...THEME_FALLBACK.light.bg };
    const title = normalizeRgb(theme.title) || { ...THEME_FALLBACK.light.title };
    const muted = normalizeRgb(theme.muted) || { ...THEME_FALLBACK.light.muted };
    return {
        left: { ...bg },
        right: { ...bg },
        base: { ...bg },
        title: { ...title },
        muted: { ...muted },
        source: 'theme',
        neutral: true,
        regionSource: { left: 'theme', right: 'theme' },
        raw: { left: { ...bg }, right: { ...bg } },
        contrast: {
            title: contrastRatio(bg, title),
            muted: contrastRatio(bg, muted)
        }
    };
}

function cloneColor(color) {
    return color ? { r: color.r, g: color.g, b: color.b } : { r: 0, g: 0, b: 0 };
}

/** 深拷贝场景，避免动画/调用方修改缓存对象。 */
export function cloneScene(scene) {
    if (!scene) return null;
    return {
        ...scene,
        left: cloneColor(scene.left),
        right: cloneColor(scene.right),
        base: cloneColor(scene.base || scene.right),
        title: cloneColor(scene.title),
        muted: cloneColor(scene.muted),
        regionSource: scene.regionSource ? { ...scene.regionSource } : scene.regionSource,
        raw: scene.raw
            ? { left: cloneColor(scene.raw.left), right: cloneColor(scene.raw.right) }
            : scene.raw,
        ...(scene.average
            ? { average: cloneColor(scene.average) }
            : {}),
        ...(scene.representative
            ? { representative: { ...scene.representative, color: cloneColor(scene.representative.color) } }
            : {}),
        ...(scene.officialColors
            ? { officialColors: cloneOfficialColors(scene.officialColors) }
            : {}),
        contrast: scene.contrast ? { ...scene.contrast } : scene.contrast
    };
}

// ---------------------------------------------------------------------------
// 沉浸派生场景
// ---------------------------------------------------------------------------

function smoothstep(edge0, edge1, value) {
    const t = clamp((value - edge0) / (edge1 - edge0), 0, 1);
    return t * t * (3 - 2 * t);
}

/** 保持色相/饱和关系，用 RGB 等比缩放把颜色亮度调到目标附近。 */
function scaleToLuminance(color, targetLuminance) {
    const source = normalizeRgb(color);
    if (!source) return null;
    const current = relativeLuminance(source);
    if (!(targetLuminance > 0) || current <= 0) return { ...source };
    let low = 0;
    let high = 2.5;
    for (let i = 0; i < 30; i += 1) {
        const mid = (low + high) / 2;
        if (relativeLuminance(scaleRgb(source, mid)) <= targetLuminance) low = mid;
        else high = mid;
    }
    return scaleRgb(source, low);
}

/** 只向白色提亮，不反向压黑：用于保持沉浸场景的浅色标题/次级文字。 */
function ensureLightContrast(background, foreground, target) {
    let out = normalizeRgb(foreground) || { r: 255, g: 255, b: 255 };
    for (let i = 0; i < 40; i += 1) {
        if (contrastRatio(background, out) >= target) break;
        out = mixRgb(out, { r: 255, g: 255, b: 255 }, 0.08);
    }
    return out;
}

/**
 * 沉浸「浅柔灰青/灰绿」派生（用户实图反馈后的第二版）：
 *   - 整图均值提供整幅图的色相倾向（偏绿），代表色补充饱和度与明暗，避免只追蓝簇；
 *   - 中段（封面右缘衔接处）柔亮、远右略深，形成连续的宽范围过渡而不是两块拼接；
 *   - 明暗随封面自适应，但限制在可读区间，不做全局灰雾压暗。
 */
function hsvToRgb(h, s, v) {
    const hue = ((Number(h) || 0) % 360 + 360) % 360;
    const sat = clamp(Number(s) || 0, 0, 1);
    const val = clamp(Number(v) || 0, 0, 1);
    const c = val * sat;
    const x = c * (1 - Math.abs(((hue / 60) % 2) - 1));
    const m = val - c;
    let r = 0;
    let g = 0;
    let b = 0;
    if (hue < 60) [r, g, b] = [c, x, 0];
    else if (hue < 120) [r, g, b] = [x, c, 0];
    else if (hue < 180) [r, g, b] = [0, c, x];
    else if (hue < 240) [r, g, b] = [0, x, c];
    else if (hue < 300) [r, g, b] = [x, 0, c];
    else [r, g, b] = [c, 0, x];
    return {
        r: clampByte((r + m) * 255),
        g: clampByte((g + m) * 255),
        b: clampByte((b + m) * 255)
    };
}

// Standard playback composites translucent gradients over the user's own theme.
// Use the original cover hues here. The low-value colors for a full-bleed
// immersive background would be darkened twice under these gradients.
export function standardRoomScene(scene, dark) {
    if (!scene || scene.source === 'theme') return scene;
    const representative = scene.representative?.color;
    function tint(raw, fallback) {
        const sample = raw || fallback;
        const { h, s } = rgbToHsv(sample.r, sample.g, sample.b);
        if (scene.neutral || s < 0.09) return dark ? { r: 52, g: 55, b: 62 } : { r: 220, g: 224, b: 230 };
        const saturation = clamp(s * 1.25 + 0.14, 0.26, 0.78);
        if (!dark) return hsvToRgb(h, saturation * 0.32, 0.97);
        return capLuminanceByScale(hsvToRgb(h, saturation, 0.45), 0.084);
    }
    const left = tint(scene.raw?.left, representative || scene.left);
    const right = tint(scene.raw?.right, representative || scene.right);
    return { ...scene, left, right, base: right, roomTheme: dark ? 'dark' : 'light' };
}

function deriveSoftWash(hue, saturation, targetLuminance) {
    const sat = clamp(Number(saturation) || 0, 0, 0.3);
    const target = clamp(Number(targetLuminance) || 0, 0.12, 0.5);
    let low = 0;
    let high = 1;
    for (let i = 0; i < 24; i += 1) {
        const mid = (low + high) / 2;
        if (relativeLuminance(hsvToRgb(hue, sat, mid)) <= target) low = mid;
        else high = mid;
    }
    return hsvToRgb(hue, sat, (low + high) / 2);
}

/**
 * 从现有封面 scene 派生「沉浸场景」。
 *
 * 只调整背景明度/色彩延展，不修改输入、不改变 buildScene / 采样 / 缓存 /
 * sceneFromTheme 的默认输出。theme / 缺图 / 中性灰场景原样深拷贝，避免把无图弄成彩色。
 *
 * 取色（优先整图均值 + 代表色，老 scene 无 metadata 时退回原右缘曲线）：
 *   - 有 representative 与 average：色相取整图均值的绿青倾向，代表色补充饱和度与
 *     明暗；中段（封面右缘衔接）柔亮、远右略深，整幅画布是同一灰青/灰绿氛围的连续
 *     过渡，不再只追蓝簇或退回右缘。明暗随封面自适应，不做全局灰雾压暗。
 *   - 无 representative（主题/旧缓存/手写 scene）：沿用原 right 低分位 + raw 曲线。
 *   - 文字：保持浅色并尽力提亮；浅柔亮背景下只做最佳努力，不保证大字号歌词一定 >= 3:1。
 *
 * 输出保留 left/right/base/title/muted/source/neutral/raw/contrast 及 regionSource，
 * 可直接用于 sceneToCssVars / interpolateScene。
 *
 * @param {object|null} baseScene useCoverPalette 的 scene（buildScene / sceneFromTheme）
 * @returns {object|null}
 */
export function createImmersiveScene(baseScene) {
    if (!baseScene) return null;
    // theme / 缺图 / 中性灰：安全原样回退，绝不染色
    if (baseScene.source !== 'cover' || baseScene.neutral) return cloneScene(baseScene);

    const right = normalizeRgb(baseScene.right);
    if (!right) return cloneScene(baseScene);
    const left = normalizeRgb(baseScene.left) || right;
    const rawRight = normalizeRgb(baseScene.raw?.right) || right;
    const rawLeft = normalizeRgb(baseScene.raw?.left) || left;
    const representative = normalizeRgb(baseScene.representative?.color);
    const average = normalizeRgb(baseScene.average) || rawRight;

    let derivedLeft;
    let derivedRight;
    if (representative) {
        // 综合整图均值与代表色：均值提供整幅图的色相，代表色补一点饱和度与明暗，
        // 不再只追某个蓝色簇；中段柔亮、远右略深，保持同一低饱和灰青/灰绿氛围。
        const avgHsv = rgbToHsv(average.r, average.g, average.b);
        const repHsv = rgbToHsv(representative.r, representative.g, representative.b);
        const avgLum = relativeLuminance(average);
        const repLum = relativeLuminance(representative);
        // 色相取整图均值的绿/青倾向；代表色只补饱和度与明暗，避免只追蓝簇。
        const hue = avgHsv.h;
        const saturation = clamp((avgHsv.s * 0.72 + repHsv.s * 0.28) * 0.46, 0.05, 0.16);
        const combinedLum = avgLum * 0.55 + repLum * 0.45;
        const midLum = clamp(0.15 + combinedLum * 0.70, 0.31, 0.47);
        const deepLum = clamp(midLum - 0.12, 0.20, 0.37);
        derivedLeft = deriveSoftWash(hue, saturation, midLum);
        derivedRight = deriveSoftWash(hue, saturation, deepLum);
    } else {
        const baseLum = relativeLuminance(right);
        const rawLum = relativeLuminance(rawRight);
        const lift = smoothstep(0.06, 0.15, baseLum);
        const liftedLum = Math.min(0.24, baseLum + Math.max(0, rawLum - baseLum) * 0.22);
        const deepenedLum = baseLum * 0.30;
        const targetLum = deepenedLum + (liftedLum - deepenedLum) * lift;

        // 保留 base 低分位色调，只做 RGB 等比明度调整 + 少量 raw 色彩混合
        const baseTarget = scaleToLuminance(right, targetLum) || right;
        const rawTarget = scaleToLuminance(rawRight, targetLum) || rawRight;
        const rawWeight = 0.10 + 0.30 * lift;
        derivedRight = mixRgb(baseTarget, rawTarget, rawWeight);

        // 左底：中性白底保留一点明度并轻微接色；暗/彩色左底继续深色延展
        const leftHsv = rgbToHsv(left.r, left.g, left.b);
        const leftLum = relativeLuminance(left);
        const rawLeftLum = relativeLuminance(rawLeft);
        if (leftHsv.s < 0.12 && rawLeftLum > 0.5) {
            const leftTargetLum = Math.min(0.13, leftLum + (rawLeftLum - leftLum) * 0.08);
            const liftedLeft = scaleToLuminance(left, leftTargetLum) || left;
            derivedLeft = mixRgb(liftedLeft, derivedRight, 0.15);
        } else if (leftLum < 0.05) {
            derivedLeft = scaleToLuminance(left, leftLum * 0.8) || left;
        } else {
            derivedLeft = { ...left };
        }
    }

    // 保持浅色文字并尽力提亮：亮柔背景下只做最佳努力，不宣称一定满足 3:1；只提亮不压黑
    const baseTitle = normalizeRgb(baseScene.title);
    const baseMuted = normalizeRgb(baseScene.muted);
    const titleSource = baseTitle && relativeLuminance(baseTitle) >= 0.35
        ? baseTitle
        : { r: 246, g: 248, b: 251 };
    const mutedSource = baseMuted && relativeLuminance(baseMuted) >= 0.30
        ? baseMuted
        : { r: 214, g: 224, b: 233 };
    const title = ensureLightContrast(derivedRight, titleSource, 3.0);
    const muted = ensureLightContrast(derivedRight, mutedSource, 2.8);

    return {
        ...baseScene,
        left: derivedLeft,
        right: derivedRight,
        base: derivedRight,
        title,
        muted,
        source: 'cover',
        neutral: false,
        regionSource: baseScene.regionSource
            ? { ...baseScene.regionSource }
            : baseScene.regionSource,
        raw: { left: { ...rawLeft }, right: { ...rawRight } },
        contrast: {
            title: contrastRatio(derivedRight, title),
            muted: contrastRatio(derivedRight, muted)
        }
    };
}

/**
 * 场景颜色插值（供 700ms 颜色过渡逐帧调用）。
 * 任一场景为 null 时返回另一侧的拷贝；t 会被夹在 0~1。
 */
export function interpolateScene(from, to, t) {
    if (!from && !to) return null;
    if (!from) return cloneScene(to);
    if (!to) return cloneScene(from);
    const k = clamp(Number(t) || 0, 0, 1);
    const left = mixRgb(from.left, to.left, k);
    const right = mixRgb(from.right, to.right, k);
    const title = mixRgb(from.title, to.title, k);
    const muted = mixRgb(from.muted, to.muted, k);
    return {
        left,
        right,
        base: right,
        title,
        muted,
        source: k < 0.5 ? from.source : to.source,
        neutral: k < 0.5 ? from.neutral : to.neutral,
        regionSource: k < 0.5 ? from.regionSource : to.regionSource,
        raw: k < 0.5 ? from.raw : to.raw,
        contrast: {
            title: contrastRatio(right, title),
            muted: contrastRatio(right, muted)
        }
    };
}

// ---------------------------------------------------------------------------
// CSS 变量输出
// ---------------------------------------------------------------------------

/** "r g b" 三元组（供 rgb(var(--x)) 消费）。 */
export function toRgbTriplet(color) {
    const rgb = normalizeRgb(color) || { r: 0, g: 0, b: 0 };
    return `${rgb.r} ${rgb.g} ${rgb.b}`;
}

/** 完整 CSS 颜色（供 --console-base 等旧变量兼容消费）。 */
export function toCssRgb(color) {
    const rgb = normalizeRgb(color) || { r: 0, g: 0, b: 0 };
    return `rgb(${rgb.r}, ${rgb.g}, ${rgb.b})`;
}

/**
 * 场景 → document 根变量（公共契约）：
 *   --mp-scene-left / right / title / muted 均为 "r g b"
 *   --console-base 为完整 rgb()（旧底栏兼容，等于右底色）
 */
export function sceneToCssVars(scene) {
    if (!scene) return {};
    return {
        '--mp-scene-left': toRgbTriplet(scene.left),
        '--mp-scene-right': toRgbTriplet(scene.right),
        '--mp-scene-title': toRgbTriplet(scene.title),
        '--mp-scene-muted': toRgbTriplet(scene.muted),
        '--console-base': toCssRgb(scene.right)
    };
}

/** 解析 "249 250 251" / "249,250,251" / "rgb(249, 250, 251)"；失败返回 null。 */
export function parseRgbTriplet(value) {
    if (typeof value !== 'string') return null;
    const match = value.trim().match(/^(?:rgb\()?\s*(\d{1,3})[\s,]+(\d{1,3})[\s,]+(\d{1,3})\s*\)?$/i);
    if (!match) return null;
    return {
        r: clamp(parseInt(match[1], 10), 0, 255),
        g: clamp(parseInt(match[2], 10), 0, 255),
        b: clamp(parseInt(match[3], 10), 0, 255)
    };
}

// ---------------------------------------------------------------------------
// 小型 LRU（场景缓存，纯数据，可单测）
// ---------------------------------------------------------------------------

/**
 * 创建 LRU 缓存。get 命中会提升为最新；set 超过上限时淘汰最旧条目。
 * @param {number} [limit]
 */
export function createSceneCache(limit = 64) {
    const max = Math.max(1, Math.floor(limit) || 1);
    const entries = new Map();
    return {
        get size() {
            return entries.size;
        },
        get(key) {
            if (!entries.has(key)) return undefined;
            const value = entries.get(key);
            entries.delete(key);
            entries.set(key, value);
            return value;
        },
        has(key) {
            return entries.has(key);
        },
        set(key, value) {
            if (entries.has(key)) entries.delete(key);
            entries.set(key, value);
            while (entries.size > max) {
                const oldest = entries.keys().next().value;
                entries.delete(oldest);
            }
        },
        delete(key) {
            return entries.delete(key);
        },
        clear() {
            entries.clear();
        }
    };
}
