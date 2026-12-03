// Independent CSS composition of a cover and its regional color.
//
// The soft near-white-edge background below is ListenTogether visual policy, not a
// recovered CDN rule; it does not copy or reproduce Netease's hidden engine or
// shader. Policy rationale: a pale cover edge can have a nearly neutral "domain"
// color while its "custom" color still carries the artwork's atmosphere, so the
// edge needs a low-chroma-aware guard instead of raw HSL saturation (which is
// numerically unstable close to white).
import {
    clamp,
    cloneScene,
    contrastRatio,
    createImmersiveScene,
    normalizeRgb,
    relativeLuminance,
    rgbToHsv,
    scaleRgb
} from './scenePalette.js';

const RAMP = Object.freeze([
    [0, 0], [1 / 15, 0.01], [2 / 15, 0.04], [3 / 15, 0.09],
    [4 / 15, 0.15], [11 / 15, 0.85], [12 / 15, 0.91],
    [13 / 15, 0.96], [14 / 15, 0.99], [1, 1]
]);
const scale = (c, amount) => Object.fromEntries(['r', 'g', 'b'].map(k => [k, Math.round(c[k] * amount)]));

/**
 * Soft near-white edge policy. These are project constants, not per-song data:
 * no song/id/url/screenshot RGB is special-cased here.
 *
 * - Edge detection uses RGB chroma. HSL saturation divides by (1-|2L-1|), which
 *   explodes near white: #f0f0e8 (8/255 spread) reports S=0.21 and would be
 *   treated as chromatic, so the pale edge would keep its near-white domain.
 * - Hue is a circular blend of the official custom hue and the artwork mean hue,
 *   so a pastel custom color is read together with the whole cover instead of as
 *   an arbitrary tint.
 * - Saturation follows the artwork's dominant chromatic cluster, clamped to a
 *   soft band so the canvas stays atmosphere rather than a solid color.
 * - Lightness comes from the mean luminance, compressed into a readable band;
 *   the existing engine-style dim/right falloff is still applied afterwards.
 */
const SOFT_EDGE = Object.freeze({
    nearWhiteLightness: 0.9,
    edgeChromaMax: 0.08,
    customChromaMin: 0.05,
    // A mean color below this RGB chroma has no trustworthy hue (a gray mean or
    // 1-level rounding noise reports HSV h=0, which would pull the blend toward
    // red/magenta). Keep the custom hue instead. The real pale cover mean
    // 173/182/179 has chroma 9/255≈0.035, so it stays above the gate.
    averageChromaMin: 0.01,
    saturationMin: 0.2,
    saturationMax: 0.26,
    luminanceBase: 0.16,
    luminanceGain: 0.3,
    luminanceMin: 0.2,
    luminanceMax: 0.34
});

function hsl(c) {
    const [r, g, b] = [c.r, c.g, c.b].map(v => v / 255);
    const hi = Math.max(r, g, b), lo = Math.min(r, g, b), d = hi - lo;
    const l = (hi + lo) / 2;
    let h = 0;
    if (d) {
        h = hi === r ? ((g - b) / d + 6) % 6 : hi === g ? (b - r) / d + 2 : (r - g) / d + 4;
        h *= 60;
    }
    return { h, s: d ? d / (1 - Math.abs(2 * l - 1)) : 0, l };
}

/** RGB channel spread (0..1); stable for near-white colors, unlike HSL saturation. */
const chroma = (c) => (Math.max(c.r, c.g, c.b) - Math.min(c.r, c.g, c.b)) / 255;

/** Circular (shortest-arc) blend of two hues; equal weight keeps both anchors. */
function blendHue(a, b) {
    const ra = (a * Math.PI) / 180;
    const rb = (b * Math.PI) / 180;
    const x = Math.cos(ra) + Math.cos(rb);
    const y = Math.sin(ra) + Math.sin(rb);
    if (Math.abs(x) < 1e-9 && Math.abs(y) < 1e-9) return a; // opposite hues: keep the custom anchor
    return ((Math.atan2(y, x) * 180) / Math.PI + 360) % 360;
}

function hsvToRgb(h, s, v) {
    const c = v * s;
    const x = c * (1 - Math.abs(((h / 60) % 2) - 1));
    const m = v - c;
    let r = 0, g = 0, b = 0;
    if (h < 60) [r, g, b] = [c, x, 0];
    else if (h < 120) [r, g, b] = [x, c, 0];
    else if (h < 180) [r, g, b] = [0, c, x];
    else if (h < 240) [r, g, b] = [0, x, c];
    else if (h < 300) [r, g, b] = [x, 0, c];
    else [r, g, b] = [c, 0, x];
    return { r: Math.round((r + m) * 255), g: Math.round((g + m) * 255), b: Math.round((b + m) * 255) };
}

/** Keep hue/saturation, hit a target relative luminance by uniform RGB scaling. */
function scaleToLuminance(color, targetLuminance) {
    const source = normalizeRgb(color);
    if (!source) return null;
    const target = clamp(Number(targetLuminance) || 0, 0, 1);
    let low = 0;
    let high = 1;
    for (let i = 0; i < 26; i += 1) {
        const mid = (low + high) / 2;
        if (relativeLuminance(scaleRgb(source, mid)) <= target) low = mid;
        else high = mid;
    }
    return scaleRgb(source, low);
}

/**
 * Derive the soft canvas color for a pale edge from the official custom color
 * plus the cover's own mean/representative metadata.
 * Returns null when there is no usable chromatic custom color.
 */
function softEdgeColor(custom, average, representative) {
    if (!custom || chroma(custom) <= SOFT_EDGE.customChromaMin) return null;
    const customHsv = rgbToHsv(custom.r, custom.g, custom.b);
    const averageRgb = normalizeRgb(average);
    // Only a mean with a minimum real chroma has a meaningful hue; gray or
    // near-gray means keep the custom hue untouched (see averageChromaMin).
    const averageHsv = averageRgb && chroma(averageRgb) >= SOFT_EDGE.averageChromaMin
        ? rgbToHsv(averageRgb.r, averageRgb.g, averageRgb.b)
        : null;
    const representativeRgb = normalizeRgb(representative);
    const representativeHsv = representativeRgb
        ? rgbToHsv(representativeRgb.r, representativeRgb.g, representativeRgb.b)
        : null;

    const hue = averageHsv ? blendHue(customHsv.h, averageHsv.h) : customHsv.h;
    const saturation = clamp(
        representativeHsv ? representativeHsv.s : customHsv.s,
        SOFT_EDGE.saturationMin,
        SOFT_EDGE.saturationMax
    );
    const averageLuminance = averageRgb ? relativeLuminance(averageRgb) : relativeLuminance(custom);
    const inputLuminance = clamp(
        SOFT_EDGE.luminanceBase + averageLuminance * SOFT_EDGE.luminanceGain,
        SOFT_EDGE.luminanceMin,
        SOFT_EDGE.luminanceMax
    );
    return {
        input: scaleToLuminance(hsvToRgb(hue, saturation, 1), inputLuminance),
        hue,
        saturation,
        inputLuminance,
        blendedWithAverage: !!averageHsv
    };
}

/** Desktop immersive scene only; normal and compact callers keep their old scene. */
export function composeCoverScene(baseScene) {
    const previous = createImmersiveScene(baseScene);
    if (!previous || previous.source === 'theme') return previous;
    let left = normalizeRgb(previous.left);
    if (!left) return previous;
    let dim = 0.1;
    let colorSource = 'local';
    let soft = null;
    const official = baseScene?.officialColors;
    const edge = normalizeRgb(official?.right?.domain);
    const main = normalizeRgb(official?.dominant?.domain);
    if (edge && main && !baseScene.neutral) {
        dim = hsl(main).l > 0.799 ? 0.16 : 0.08;
        const edgeHsl = hsl(edge);
        const nearWhite = edgeHsl.l > SOFT_EDGE.nearWhiteLightness
            && chroma(edge) < SOFT_EDGE.edgeChromaMax;
        const derived = nearWhite
            ? softEdgeColor(
                normalizeRgb(official?.right?.custom),
                baseScene.average,
                baseScene.representative?.color
            )
            : null;
        if (derived) {
            left = scale(derived.input, 1 - dim);
            colorSource = 'official-custom-fallback';
            soft = Object.freeze({
                hue: Math.round(derived.hue),
                saturation: Math.round(derived.saturation * 1000) / 1000,
                inputLuminance: Math.round(derived.inputLuminance * 1000) / 1000,
                blendedWithAverage: derived.blendedWithAverage
            });
        } else {
            left = scale(edge, 1 - dim);
            colorSource = 'official-domain';
        }
    }
    const right = scale(left, 0.8);
    const title = { ...previous.title }, muted = { ...previous.muted };
    const composition = { dim, colorSource };
    if (soft) composition.soft = soft;
    return {
        ...cloneScene(previous), left, right, base: right, title, muted,
        coverComposition: Object.freeze(composition),
        contrast: { title: contrastRatio(right, title), muted: contrastRatio(right, muted) }
    };
}

/** Opaque through the first half; soften the remaining half without a blur layer. */
export function coverBlendMask() {
    const stops = ['#000 0%'];
    for (const [t, weight] of RAMP) stops.push(`rgb(0 0 0 / ${1 - weight}) ${50 + 50 * t}%`);
    return `linear-gradient(to right, ${stops.join(', ')})`;
}

/** Shade the picture and the color together; the text sits above this layer. */
export function coverShadeGradient(coverSize, width) {
    const w = Math.max(1, Number(width) || 1);
    const start = Math.min(w, Math.max(0, (Number(coverSize) || 0) / 2));
    const stops = ['rgb(0 0 0 / 0) 0%'];
    for (const [t, weight] of RAMP) {
        stops.push(`rgb(0 0 0 / ${0.2 * weight}) ${(start + (w - start) * t) / w * 100}%`);
    }
    return `linear-gradient(to right, ${stops.join(', ')})`;
}
