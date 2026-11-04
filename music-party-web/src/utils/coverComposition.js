// Independent CSS composition of a cover and its regional color.
// The white-edge color fallback is MusicParty policy, not a recovered CDN rule.
import { cloneScene, contrastRatio, createImmersiveScene, normalizeRgb } from './scenePalette.js';

const RAMP = Object.freeze([
    [0, 0], [1 / 15, 0.01], [2 / 15, 0.04], [3 / 15, 0.09],
    [4 / 15, 0.15], [11 / 15, 0.85], [12 / 15, 0.91],
    [13 / 15, 0.96], [14 / 15, 0.99], [1, 1]
]);
const scale = (c, amount) => Object.fromEntries(['r', 'g', 'b'].map(k => [k, Math.round(c[k] * amount)]));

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

function rgb({ h, s, l }) {
    const a = s * Math.min(l, 1 - l);
    const channel = n => {
        const k = (n + h / 30) % 12;
        return Math.round(255 * (l - a * Math.max(-1, Math.min(k - 3, 9 - k, 1))));
    };
    return { r: channel(0), g: channel(8), b: channel(4) };
}

/** Desktop immersive scene only; normal and compact callers keep their old scene. */
export function composeCoverScene(baseScene) {
    const previous = createImmersiveScene(baseScene);
    if (!previous || previous.source === 'theme') return previous;
    let left = normalizeRgb(previous.left);
    if (!left) return previous;
    let dim = 0.1;
    let colorSource = 'local';
    const official = baseScene?.officialColors;
    const edge = normalizeRgb(official?.right?.domain);
    const main = normalizeRgb(official?.dominant?.domain);
    if (edge && main && !baseScene.neutral) {
        let input = edge;
        colorSource = 'official-domain';
        const edgeHsl = hsl(edge);
        const custom = normalizeRgb(official?.right?.custom);
        if (custom && edgeHsl.l > 0.9 && edgeHsl.s < 0.08) {
            const alternative = hsl(custom);
            if (alternative.s > 0.1) {
                input = rgb({ ...alternative, s: Math.min(alternative.s, 0.26), l: Math.min(alternative.l, 0.5) });
                colorSource = 'official-custom-fallback';
            }
        }
        dim = hsl(main).l > 0.799 ? 0.16 : 0.08;
        left = scale(input, 1 - dim);
    }
    const right = scale(left, 0.8);
    const title = { ...previous.title }, muted = { ...previous.muted };
    return {
        ...cloneScene(previous), left, right, base: right, title, muted,
        coverComposition: Object.freeze({ dim, colorSource }),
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
