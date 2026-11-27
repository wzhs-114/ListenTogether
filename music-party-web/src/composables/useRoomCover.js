import { computed } from 'vue';
import { getCoverProxyUrl } from '../utils/cover.js';
import { useCoverPalette } from './useCoverPalette.js';
import { desktopLyricTint } from '../utils/desktopLyricTint.js';

export const roomCoverKey = Symbol('room-cover');

// The stage and optional native lyrics share one cover lifecycle. Hidden
// pages only load or sample a new cover if their desktop lyrics are enabled.
export function useRoomCover(player, active) {
    const primary = computed(() => active.value ? player.nowPlaying?.music?.coverUrl || '' : '');
    const proxy = computed(() => active.value ? getCoverProxyUrl(player.nowPlaying?.music) : '');
    const cover = useCoverPalette(primary, proxy);
    const hasCoverSource = computed(() => !!(primary.value || proxy.value));
    const lyricTint = computed(() => desktopLyricTint(cover.currentScene.value));
    return { ...cover, hasCoverSource, lyricTint };
}
