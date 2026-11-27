import { computed, inject, onMounted, onUnmounted, watch } from 'vue';
import { useSettingsStore } from '../stores/settings';
import { buildLyricLines } from '../utils/parser';
import { roomCoverKey } from './useRoomCover';

export function lyricAt(lines, timeMs) {
    let left = 0, right = lines.length;
    while (left < right) {
        const middle = (left + right) >>> 1;
        if (lines[middle].time <= timeMs) left = middle + 1;
        else right = middle;
    }
    return left > 0 ? lines[left - 1] : null;
}

export function useDesktopLyrics(player, audioRef) {
    const settings = useSettingsStore();
    const { lyricTint } = inject(roomCoverKey);
    const lines = computed(() => buildLyricLines(player.lyricText, player.translatedLyricText));
    let last = null;
    let wasVisible = false;

    function publish() {
        const deliver = window.MusicPartyDesktopLyrics;
        if (!settings.desktopLyricsAvailable || typeof deliver !== 'function') return;
        const music = player.nowPlaying?.music;
        if (!settings.desktopLyricsEnabled || !music) {
            if (wasVisible) deliver({ visible: false });
            wasVisible = false;
            last = null;
            return;
        }
        const audio = audioRef.value;
        const line = audio?.readyState >= 1 ? lyricAt(lines.value, audio.currentTime * 1000) : null;
        const frame = {
            visible: true,
            locked: settings.desktopLyricsLocked,
            tint: lyricTint.value,
            text: String(line?.text || music.name || '正在播放').slice(0, 200),
            translation: String(line ? (settings.showTranslation ? line.translation : '') :
                { empty: '暂无歌词', instrumental: '纯音乐', error: '歌词加载失败', loading: '歌词加载中…' }[player.lyricStatus] || '').slice(0, 200)
        };
        if (last?.text === frame.text && last.translation === frame.translation
            && last.locked === frame.locked && last.tint === frame.tint) return;
        if (deliver(frame)) {
            last = frame;
            wasVisible = true;
        }
    }

    function onBridgeReady() {
        settings.desktopLyricsAvailable = typeof window.MusicPartyDesktopLyrics === 'function';
        last = null;
        publish();
    }
    watch(
        [() => settings.desktopLyricsEnabled, () => settings.desktopLyricsLocked, () => settings.showTranslation, () => player.lyricStatus, () => player.playbackId, lyricTint],
        publish
    );
    onMounted(() => {
        window.addEventListener('mp:desktop-lyrics-ready', onBridgeReady);
        onBridgeReady();
    });
    onUnmounted(() => {
        if (wasVisible) window.MusicPartyDesktopLyrics?.({ visible: false });
        window.removeEventListener('mp:desktop-lyrics-ready', onBridgeReady);
    });
    return publish;
}
