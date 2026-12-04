import { computed, inject, onMounted, onUnmounted, watch } from 'vue';
import { useSettingsStore } from '../stores/settings';
import { buildLyricLines } from '../utils/parser';
import { roomCoverKey } from './useRoomCover';
import { useToast } from './useToast';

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
    const { error } = useToast();
    const { lyricTint } = inject(roomCoverKey);
    const lines = computed(() => buildLyricLines(player.lyricText, player.translatedLyricText));
    let last = null;
    let pendingId = 0;
    let resultTimer;
    let retryTimer;
    let retried = false;
    let notifiedFailure = false;

    function clearTimers() {
        clearTimeout(resultTimer);
        clearTimeout(retryTimer);
        resultTimer = undefined;
        retryTimer = undefined;
        pendingId = 0;
    }

    function presentationFailed() {
        clearTimers();
        if (settings.desktopLyricsEnabled && !retried) {
            retried = true;
            retryTimer = setTimeout(() => publish(true), 250);
            return;
        }
        settings.desktopLyricsStatus = 'error';
        if (!notifiedFailure) {
            notifiedFailure = true;
            error('Windows 未能更新桌面歌词，可在个人设置里重试');
        }
    }

    function onPresentation({ detail }) {
        if (!pendingId || detail?.id !== pendingId) return;
        clearTimers();
        if (!detail.ok) {
            presentationFailed();
            return;
        }
        retried = false;
        settings.desktopLyricsStatus = last.visible ? 'visible' : 'off';
    }

    function publish(force = false) {
        const deliver = window.MusicPartyDesktopLyrics;
        if (!settings.desktopLyricsAvailable || typeof deliver !== 'function') return;
        const enabled = settings.desktopLyricsEnabled;
        if (!enabled && !last?.visible && !force) return;
        const frame = { visible: enabled };
        if (enabled) {
            const music = player.nowPlaying?.music;
            const audio = audioRef.value;
            const line = music && audio?.readyState >= 1 ? lyricAt(lines.value, audio.currentTime * 1000) : null;
            frame.locked = settings.desktopLyricsLocked;
            frame.tint = lyricTint.value;
            frame.text = String(line?.text || music?.name ||
                (player.isLoading ? '正在加载歌曲…' : '等待播放歌曲')).slice(0, 200);
            frame.translation = music ? String(line ? (settings.showTranslation ? line.translation : '') :
                { empty: '暂无歌词', instrumental: '纯音乐', error: '歌词加载失败', loading: '歌词加载中…' }[player.lyricStatus] || '').slice(0, 200) : '';
        }
        if (!force && last?.visible === frame.visible && last.text === frame.text && last.translation === frame.translation
            && last.locked === frame.locked && last.tint === frame.tint) return;
        if (!enabled) {
            clearTimers();
            retried = false;
            notifiedFailure = false;
            settings.desktopLyricsStatus = 'off';
        } else if (settings.desktopLyricsStatus === 'off') {
            settings.desktopLyricsStatus = 'pending';
        }
        last = frame;
        try {
            const receipt = deliver(frame);
            if (Number.isSafeInteger(receipt) && receipt > 0) {
                pendingId = receipt;
                resultTimer ??= setTimeout(presentationFailed, 2500);
            } else if (receipt === true) {
                // 旧版 Windows 播放器只确认消息已发送。
                settings.desktopLyricsStatus = enabled ? 'sent' : 'off';
            } else {
                presentationFailed();
            }
        } catch {
            presentationFailed();
        }
    }

    function onBridgeReady() {
        settings.desktopLyricsAvailable = typeof window.MusicPartyDesktopLyrics === 'function';
        clearTimers();
        last = null;
        publish();
    }
    watch(
        [() => settings.desktopLyricsEnabled, () => settings.desktopLyricsLocked, () => settings.showTranslation, () => player.lyricStatus, () => player.playbackId, () => player.isLoading, lyricTint],
        () => publish()
    );
    watch(() => settings.desktopLyricsRetry, () => {
        clearTimers();
        retried = false;
        notifiedFailure = false;
        settings.desktopLyricsStatus = 'pending';
        publish(true);
    });
    onMounted(() => {
        window.addEventListener('mp:desktop-lyrics-result', onPresentation);
        window.addEventListener('mp:desktop-lyrics-ready', onBridgeReady);
        onBridgeReady();
    });
    onUnmounted(() => {
        clearTimers();
        if (last?.visible) window.MusicPartyDesktopLyrics?.({ visible: false });
        window.removeEventListener('mp:desktop-lyrics-result', onPresentation);
        window.removeEventListener('mp:desktop-lyrics-ready', onBridgeReady);
    });
    return () => publish();
}
