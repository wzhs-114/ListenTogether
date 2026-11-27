// Send only the shared renderer's actionable color, never a cover URL.
// Neutral and unavailable artwork use the native renderer's default palette.
export function desktopLyricTint(scene) {
    if (scene?.source !== 'cover') return;
    const color = scene.representative?.color || scene.raw?.right;
    if (!color) return;
    const channels = [color.r, color.g, color.b];
    if (!channels.every(v => Number.isFinite(v) && v >= 0 && v <= 255)) return;
    if (Math.max(...channels) - Math.min(...channels) < 14) return;
    return channels.reduce((packed, v) => (packed << 8) | Math.round(v), 0);
}
