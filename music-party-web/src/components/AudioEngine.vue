<template>
  <div class="hidden">
    <audio
        ref="audioRef"
        :src="player.nowPlaying?.music?.url"
        preload="auto"
        @error="handleError"
        @waiting="onWaiting"
        @stalled="onStalled"
        @loadstart="onLoadStart"
        @playing="onPlaying"
        @canplay="checkAutoPlay"
        @seeking="onSeeking"
        @seeked="handleSeeked"
        @ended="handleEnded"
        @suspend="onSuspended"
        referrerpolicy="no-referrer"
    ></audio>
  </div>
</template>

<script setup>
import { ref, watch } from 'vue';
import { usePlayerStore } from '../stores/player';
import { useUiStore } from '../stores/ui';
import { useAudio } from '../composables/useAudio';
import { useDesktopLyrics } from '../composables/useDesktopLyrics';

const player = usePlayerStore();
const ui = useUiStore();
const audioRef = ref(null);
const publishDesktopLyrics = useDesktopLyrics(player, audioRef);

const {
  isBuffering,
  isErrorState,
  handleError,
  checkAutoPlay,
  handleSeeked,
  handleEnded,
  onWaiting,
  onStalled,
  onLoadStart,
  onSeeking,
  onSuspended,
  onPlaying
} = useAudio(audioRef, player, () => ui.visualsSuspended, publishDesktopLyrics);

// 同步状态到 playerStore
watch(isBuffering, (val) => {
  player.isBuffering = val;
});
watch(isErrorState, (val) => {
  player.isErrorState = val;
});

// 监听音量
watch([audioRef, () => ui.volume], ([audio, volume]) => {
  if (audio) audio.volume = volume;
}, { flush: 'sync' });

</script>
