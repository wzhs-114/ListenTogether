<template>
  <div
      class="player-root h-16 items-center gap-3 px-4 md:px-6 pt-3 relative z-50"
      :class="metadataTarget ? 'player-standard with-caption' : settings.isImmersive ? 'player-immersive' : 'player-standard bg-surface/95 backdrop-blur-xl'"
  >
    <!-- 底栏上沿进度条：视觉线 2px，命中区 12px，键盘可达 -->
    <div
        ref="progressTrackRef"
        class="progress-hit group/progress absolute inset-x-0 top-0 z-30 h-3 select-none touch-none outline-none"
        :class="canSeek ? 'cursor-pointer' : 'cursor-not-allowed'"
        role="slider"
        :tabindex="canSeek ? 0 : -1"
        :aria-valuemin="0"
        :aria-valuemax="durationMs"
        :aria-valuenow="Math.round(displayProgressMs)"
        :aria-valuetext="`${formatDuration(displayProgressMs)} / ${formatDuration(durationMs)}`"
        :aria-disabled="!canSeek"
        :title="seekTitle"
        aria-label="播放进度"
        @pointerdown="handleProgressPointerDown"
        @keydown="handleProgressKeydown"
        @keyup="handleProgressKeyup"
        @blur="handleProgressBlur"
    >
      <div class="absolute inset-x-0 top-0 h-0.5 scene-track rounded-full">
        <span
            v-for="(marker, index) in likeMarkers"
            :key="index"
            class="absolute top-1/2 z-20 size-1.5 -translate-x-1/2 -translate-y-1/2 rounded-full bg-room-like"
            :style="{ left: (marker / (durationMs || 1)) * 100 + '%' }"
        ></span>

        <div
            class="absolute inset-y-0 left-0 rounded-full transition-all duration-200 ease-linear"
            :class="player.isErrorState ? 'bg-danger-ink' : 'bg-accent'"
            :style="{ width: progressPercent + '%' }"
        ></div>
      </div>

      <span v-if="roomLiveMs !== null" class="room-position absolute top-px z-30"
            :style="{ left: `clamp(5px, ${(roomLiveMs / durationMs) * 100}%, calc(100% - 5px))` }"
            :title="`房间 ${formatDuration(roomLiveMs)}`">
        <span class="room-position-label absolute bottom-2 left-1/2 -translate-x-1/2 whitespace-nowrap rounded-md bg-surface px-2 py-0.5 text-[11px] font-medium tabular-nums text-sync-ink shadow-sm">
          房间 {{ formatDuration(roomLiveMs) }}
        </span>
        <span class="block size-2.5 -translate-x-1/2 -translate-y-1/2 rotate-45 rounded-[2px] border border-surface bg-sync-ink"></span>
      </span>

      <div
          v-if="canSeek || roomLiveMs !== null"
          class="progress-thumb pointer-events-none absolute top-0 h-2.5 w-2.5 -translate-y-1/2 rounded-full border-2 border-surface bg-accent shadow transition-opacity duration-150"
          :class="isDragging || isKeyboardAdjusting || roomLiveMs !== null
            ? 'opacity-100'
            : 'opacity-0 group-hover/progress:opacity-100 group-focus-within/progress:opacity-100'"
          :style="{ left: `calc(${progressPercent}% - 5px)` }"
      ></div>

      <div
          v-if="isDragging || isKeyboardAdjusting"
          class="pointer-events-none absolute top-5 -translate-x-1/2 whitespace-nowrap rounded bg-deep px-2 py-0.5 font-mono text-xs text-on-deep shadow"
          :style="{ left: `${progressPercent}%` }"
      >
        {{ formatDuration(displayProgressMs) }}
      </div>
    </div>

    <!-- 左侧：歌名/歌手 + 房间点赞 / 个人网易云收藏 -->
    <Teleport :to="metadataTarget || 'body'" :disabled="!metadataTarget">
    <div :class="{ 'caption-info': metadataTarget }" class="player-left flex min-w-0 flex-1 items-center gap-2 md:pr-12">
      <div class="min-w-0 flex-1">
        <h2 class="min-w-0">
          <button
              id="tutorial-source"
              type="button"
              @click="openSourcePage"
              class="block max-w-full truncate border-0 bg-transparent p-0 text-left text-base font-semibold leading-tight transition-colors duration-300 cursor-pointer hover:text-accent scene-title"
              :disabled="!player.connected || !nowPlaying"
              title="打开歌曲来源页面"
              aria-label="打开歌曲来源页面"
          >
            {{
              !player.connected
                  ? '连接已断开，正在重连…'
                  : (nowPlaying ? nowPlaying.music.name : '等待点歌开场…')
            }}
          </button>
        </h2>

        <p v-if="nowPlaying" class="player-detail mt-0.5 flex min-w-0 items-center gap-2 text-xs leading-tight scene-muted">
          <span v-if="!settings.isImmersive && !metadataTarget" class="shrink-0 tabular-nums">
            {{ formatDuration(displayProgressMs) }} / {{ formatDuration(durationMs) }}
          </span>
          <span class="truncate">{{ nowPlaying.music.artists?.join(' / ') }}</span>
        </p>
      </div>

      <!-- 房间点赞（保留 sendLike / likedUserIds / likeMarkers 语义） -->
      <button
          class="ctl-btn"
          :class="[hasLiked ? 'is-active' : '', !settings.isImmersive && 'feedback-pill feedback-room']"
          :disabled="!nowPlaying || hasLiked"
          :aria-pressed="hasLiked"
          :title="hasLiked ? '已点赞当前歌曲' : '点赞当前歌曲'"
          :aria-label="settings.isImmersive ? (hasLiked ? '已点赞当前歌曲' : '点赞当前歌曲') : roomLikeLabel"
          @click="handleRoomLike"
      >
        <ThumbsUp class="w-5 h-5" :class="hasLiked ? 'fill-current' : ''" :stroke-width="1.75" />
        <span v-if="!settings.isImmersive" class="feedback-text hidden md:inline">{{ roomLikeLabel }}</span>
      </button>

      <!-- 个人网易云收藏（仅本人可见，是否可点由个人登录/平台决定） -->
      <button
          class="ctl-btn"
          :class="[personalLiked ? 'heart-active' : '', !settings.isImmersive && 'feedback-pill feedback-heart']"
          :disabled="personalButtonDisabled"
          :aria-pressed="personalLiked"
          :title="personalButtonTitle"
          :aria-label="settings.isImmersive ? personalButtonTitle : `个人红心：${personalButtonTitle}`"
          @click="handlePersonalLike"
      >
        <Heart class="w-5 h-5" :class="personalLiked ? 'fill-current' : ''" :stroke-width="1.75" />
        <span v-if="!settings.isImmersive" class="feedback-text hidden md:inline">个人红心</span>
      </button>

      <div v-if="settings.isImmersive" class="hidden xl:block font-mono text-xs flex-shrink-0 scene-muted">
         <span v-if="player.isLoading" class="text-accent animate-pulse">同步中…</span>
         <span v-else>{{ formatDuration(displayProgressMs) }} / {{ formatDuration(durationMs) }}</span>
      </div>
    </div>

    </Teleport>

    <div class="transport hidden md:flex flex-shrink-0 items-center relative">
      <button
          id="tutorial-random"
          @click="player.cyclePlayMode"
          :disabled="player.isPlayModeLocked"
          class="ctl-btn absolute right-full mr-1.5"
          :title="modeTitle"
          :aria-label="modeTitle"
      >
          <ListOrdered v-if="player.playMode === 'SEQUENTIAL'" class="w-5 h-5" :stroke-width="1.75" />
          <Shuffle v-else-if="player.playMode === 'SHUFFLE'" class="w-5 h-5" :stroke-width="1.75" />
          <Repeat1 v-else class="w-5 h-5" :stroke-width="1.75" />
      </button>

      <div class="flex items-center gap-1.5">
      <button
          class="ctl-btn relative"
          :disabled="isPreviousDisabled"
          :title="previousTitle"
          :aria-label="previousTitle"
          @click="player.playPrevious"
      >
          <SkipBack class="w-5 h-5" :stroke-width="1.75" />
          <div v-if="player.previousVotes > 0" class="absolute -top-1 -right-1 bg-accent text-on-accent text-[10px] font-bold px-1 min-w-[14px] h-3.5 flex items-center justify-center rounded-full shadow-sm">
              {{ player.previousVotes }}
          </div>
      </button>

      <button
          id="tutorial-pause"
          @click="player.togglePause"
          :disabled="player.isPauseLocked && !player.isPaused"
          class="play-circle"
          :title="player.isPauseLocked && !player.isPaused ? '暂停已锁定' : (player.isPaused ? '播放' : '暂停')"
          :aria-label="player.isPauseLocked && !player.isPaused ? '暂停已锁定' : (player.isPaused ? '播放' : '暂停')"
      >
          <Lock v-if="player.isPauseLocked && !player.isPaused" class="w-[18px] h-[18px]" :stroke-width="1.75" />
          <template v-else>
              <Play v-if="player.isPaused" class="w-5 h-5" :stroke-width="1.8" />
              <Pause v-else class="w-5 h-5" :stroke-width="1.8" />
          </template>
      </button>

      <button
          @click="player.playNext"
          :disabled="isSkipDisabled"
          class="ctl-btn relative group/skip"
          :title="skipBtnTitle"
          :aria-label="skipBtnTitle"
      >
          <SkipForward class="w-5 h-5" :stroke-width="1.75" />
          <div v-if="player.isVoteSkipEnabled && canVote && player.currentVotes > 0" class="absolute -top-1 -right-1 bg-accent text-on-accent text-[10px] font-bold px-1 min-w-[14px] h-3.5 flex items-center justify-center rounded-full shadow-sm">
              {{ player.currentVotes }}
          </div>
          <div v-if="player.isVoteSkipEnabled && canVote && waitTimeLeft > 0" class="absolute bottom-full left-1/2 -translate-x-1/2 bg-deep text-on-deep text-[11px] px-1.5 py-0.5 rounded opacity-0 group-hover/skip:opacity-100 transition-opacity whitespace-nowrap">
              {{ waitTimeLeft }}s 后可投票
          </div>
      </button>
      </div>
    </div>

    <span v-if="metadataTarget" class="elapsed text-xs tabular-nums scene-muted">{{ formatDuration(displayProgressMs) }}</span>
    <span v-if="metadataTarget" class="duration text-xs tabular-nums scene-muted">{{ formatDuration(durationMs) }}</span>
    <div class="player-right hidden md:flex flex-shrink-0 items-center gap-1.5">
      <button v-if="!settings.isImmersive && settings.desktopLyricsAvailable" type="button" class="ctl-btn lyrics-pill"
              title="桌面歌词" aria-label="桌面歌词" :aria-pressed="settings.desktopLyricsEnabled"
              @click="settings.desktopLyricsEnabled = !settings.desktopLyricsEnabled">
        <Captions class="size-[17px]" />
        <span class="hidden lg:inline">桌面歌词</span>
      </button>
      <!-- 队列入口：普通/沉浸都用同一临时抽屉 -->
      <button class="ctl-btn" title="播放队列" aria-label="播放队列" @click="ui.toggleDrawer('queue')">
        <ListMusic class="w-5 h-5" :stroke-width="1.75" />
      </button>
      <template v-if="settings.isImmersive">
        <button class="ctl-btn" :title="memberStatus" :aria-label="memberStatus" @click="ui.toggleDrawer('members')">
          <Loader2 v-if="userStore.reconnectingCount" class="size-5 motion-safe:animate-spin text-accent-ink" />
          <Users v-else class="w-5 h-5" :stroke-width="1.75" />
        </button>
        <button class="ctl-btn" title="搜索歌曲" aria-label="搜索歌曲" @click="ui.openSearch()">
          <Search class="w-5 h-5" :stroke-width="1.75" />
        </button>
        <button class="ctl-btn" title="设置" aria-label="设置" @click="settings.openSettings('personal')">
          <SettingsIcon class="w-5 h-5" :stroke-width="1.75" />
        </button>
        <button id="tutorial-immersive-exit" class="ctl-btn" title="退出沉浸播放" aria-label="退出沉浸播放" @click="settings.setImmersive(false)">
          <Minimize2 class="w-5 h-5" :stroke-width="1.75" />
        </button>
      </template>

      <button
          id="tutorial-download"
          @click="downloadCurrentMusic"
          class="ctl-btn"
          title="下载当前歌曲"
          aria-label="下载当前歌曲"
      >
        <Download class="w-5 h-5" :stroke-width="1.75" />
      </button>

      <button
          @click="toggleMute"
          class="ctl-btn"
          :title="ui.volume === 0 ? '取消静音' : '静音'"
          :aria-label="ui.volume === 0 ? '取消静音' : '静音'"
      >
        <VolumeX v-if="ui.volume === 0" class="w-5 h-5" :stroke-width="1.75" />
        <Volume1 v-else-if="ui.volume < 0.5" class="w-5 h-5" :stroke-width="1.75" />
        <Volume2 v-else class="w-5 h-5" :stroke-width="1.75" />
      </button>

      <div
          class="volume-track w-24 h-9 flex items-center relative rounded-md group/volume focus-within:ring-2 focus-within:ring-accent-ink"
          @wheel.prevent="adjustVolumeByWheel"
      >
        <div class="w-full h-1 scene-track rounded-full relative" aria-hidden="true">
          <div
              class="h-full bg-accent transition-colors relative rounded-full"
              :style="{ width: (ui.volume * 100) + '%' }"
          >
            <div class="absolute right-0 top-1/2 -translate-y-1/2 translate-x-1/2 w-2.5 h-2.5 rounded-full bg-accent border border-surface shadow-sm transition-transform group-hover/volume:scale-110"></div>
          </div>
        </div>
        <input type="range" min="0" max="1" step="0.01" :value="ui.volume" aria-label="音量"
               class="absolute inset-0 m-0 h-full w-full cursor-pointer opacity-0"
               @input="ui.setVolume($event.target.value)" />
      </div>

      <div class="volume-number w-8 text-xs tabular-nums scene-muted text-right">
        {{ Math.round(ui.volume * 100) }}%
      </div>
    </div>

    <div class="flex md:hidden flex-shrink-0 items-center gap-1">
      <button class="ctl-btn ctl-btn-sm" title="播放队列" aria-label="播放队列" @click="ui.toggleDrawer('queue')">
        <ListMusic class="w-[18px] h-[18px]" :stroke-width="1.75" />
      </button>
      <button
          v-if="settings.isImmersive"
          class="ctl-btn ctl-btn-sm"
          :disabled="isPreviousDisabled"
          :title="previousTitle"
          :aria-label="previousTitle"
          @click="player.playPrevious"
      >
        <SkipBack class="w-[18px] h-[18px]" :stroke-width="1.75" />
      </button>
      <button
          v-if="settings.isImmersive"
          id="tutorial-random-mobile"
          @click="player.cyclePlayMode"
          :disabled="!player.connected || player.isPlayModeLocked"
          class="ctl-btn ctl-btn-sm"
          :title="modeTitle"
          :aria-label="modeTitle"
      >
        <ListOrdered v-if="player.playMode === 'SEQUENTIAL'" class="w-[18px] h-[18px]" :stroke-width="1.75" />
        <Shuffle v-else-if="player.playMode === 'SHUFFLE'" class="w-[18px] h-[18px]" :stroke-width="1.75" />
        <Repeat1 v-else class="w-[18px] h-[18px]" :stroke-width="1.75" />
      </button>
      <button
          id="tutorial-pause-mobile"
          @click="player.togglePause"
          :disabled="player.isPauseLocked && !player.isPaused"
          class="play-circle play-circle-sm"
          :title="player.isPauseLocked && !player.isPaused ? '暂停已锁定' : (player.isPaused ? '播放' : '暂停')"
          :aria-label="player.isPauseLocked && !player.isPaused ? '暂停已锁定' : (player.isPaused ? '播放' : '暂停')"
      >
          <Lock v-if="player.isPauseLocked && !player.isPaused" class="w-[18px] h-[18px]" :stroke-width="1.75" />
          <template v-else>
              <Play v-if="player.isPaused" class="w-5 h-5" :stroke-width="1.8" />
              <Pause v-else class="w-5 h-5" :stroke-width="1.8" />
          </template>
      </button>
      <button
          @click="player.playNext"
          :disabled="isSkipDisabled"
          class="ctl-btn ctl-btn-sm relative"
          :title="skipBtnTitle"
          :aria-label="skipBtnTitle"
      >
          <SkipForward class="w-[18px] h-[18px]" :stroke-width="1.75" />
          <div v-if="player.isVoteSkipEnabled && canVote && player.currentVotes > 0" class="absolute -top-1 -right-1 bg-accent text-on-accent text-[10px] font-bold px-1 min-w-[12px] h-3 flex items-center justify-center rounded-full shadow-sm">
              {{ player.currentVotes }}
          </div>
      </button>
      <button
          v-if="settings.isImmersive"
          class="ctl-btn ctl-btn-sm"
          title="退出沉浸播放"
          aria-label="退出沉浸播放"
          @click="settings.setImmersive(false)"
      >
        <Minimize2 class="w-[18px] h-[18px]" :stroke-width="1.75" />
      </button>
      <div v-if="!settings.isImmersive" class="relative" @focusout="closeMobileTools" @keydown.esc.stop="dismissMobileTools">
        <button ref="mobileToolsButton" type="button" class="ctl-btn ctl-btn-sm" title="更多播放工具"
                aria-label="更多播放工具" :aria-expanded="mobileToolsOpen" @click="mobileToolsOpen = !mobileToolsOpen">
          <Ellipsis class="size-5" />
        </button>
        <div v-if="mobileToolsOpen" class="room-glass absolute bottom-12 right-0 z-40 w-44 rounded-2xl p-2 text-sm text-content">
          <button type="button" class="mobile-tool" :disabled="isPreviousDisabled" @click="player.playPrevious(); mobileToolsOpen = false">
            <SkipBack class="size-4" /> {{ previousTitle }}
          </button>
          <button id="tutorial-random-mobile" type="button" class="mobile-tool" :disabled="!player.connected || player.isPlayModeLocked" @click="player.cyclePlayMode">
            <ListOrdered v-if="player.playMode === 'SEQUENTIAL'" class="size-4" />
            <Shuffle v-else-if="player.playMode === 'SHUFFLE'" class="size-4" />
            <Repeat1 v-else class="size-4" />
            {{ modeTitle }}
          </button>
          <button id="tutorial-download-mobile" type="button" class="mobile-tool" @click="downloadCurrentMusic(); mobileToolsOpen = false">
            <Download class="size-4" /> 下载当前歌曲
          </button>
          <button v-if="settings.desktopLyricsAvailable" type="button" class="mobile-tool" :aria-pressed="settings.desktopLyricsEnabled"
                  @click="settings.desktopLyricsEnabled = !settings.desktopLyricsEnabled">
            <Captions class="size-4" /> 桌面歌词
          </button>
          <button type="button" class="mobile-tool" @click="toggleMute">
            <VolumeX v-if="ui.volume === 0" class="size-4" /><Volume2 v-else class="size-4" />
            {{ ui.volume === 0 ? '取消静音' : '静音' }}
          </button>
          <input type="range" min="0" max="1" step="0.01" :value="ui.volume" aria-label="音量"
                 class="mx-2 my-2 w-[calc(100%_-_1rem)] accent-accent-ink"
                 @input="ui.setVolume(Number($event.target.value))" />
        </div>
      </div>
    </div>
  </div>

  <div v-if="!settings.isOpen && nowPlaying && (player.localBufferHold || player.isBuffering || player.isErrorState)"
       class="buffer-notice pointer-events-none absolute inset-x-0 bottom-[74px] z-[55] flex justify-center px-3">
    <div class="room-glass pointer-events-auto flex max-w-full flex-wrap items-center justify-center gap-x-2 gap-y-1.5 rounded-2xl border-sync-ink/25 px-2.5 py-2 text-xs md:rounded-full">
      <span role="status" class="flex items-center gap-2 pl-1.5 font-medium" :class="player.isErrorState ? 'text-danger-ink' : 'text-sync-ink'">
        <CircleAlert v-if="player.isErrorState" class="size-4 shrink-0" />
        <Loader2 v-else class="size-4 shrink-0 motion-safe:animate-spin" />
        <span v-if="player.isErrorState">本机声音恢复失败</span>
        <span v-else-if="player.localBufferHold">本机等缓冲中<span v-if="!player.isPaused && player.connected" class="font-normal text-muted">（仅你暂缓，朋友仍在继续听）</span></span>
        <span v-else>本机缓冲中…</span>
      </span>
      <template v-if="player.localBufferHold && !player.isErrorState">
        <span class="inline-flex items-center gap-1 rounded-full bg-sync-ink/10 px-2 py-1 font-medium text-sync-ink"><Check class="size-3.5" />缓好自动追上</span>
        <button type="button" class="buffer-action" @click="player.localBufferHold = false">立即追上房间</button>
      </template>
      <template v-else>
        <button v-if="!player.isErrorState" type="button" class="buffer-action buffer-primary"
                @click="player.localBufferHold = true">本机等缓冲</button>
        <button type="button" class="buffer-action" :disabled="player.isPaused"
                :title="player.isPaused ? '房间已暂停，恢复播放后可重试' : '仅重试本机播放，不改变房间播放状态'"
                @click="retryAudio">重试本机播放</button>
        <button v-if="player.isErrorState" type="button" class="buffer-action" title="复制本机脱敏播放诊断"
                aria-label="复制播放诊断" @click="copyAudioDiagnostics">复制诊断</button>
      </template>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, watch, onMounted, onUnmounted } from 'vue';
import { useIntervalFn } from '@vueuse/core';
import { usePlayerStore } from '../stores/player';
import { useUiStore } from '../stores/ui';
import { useUserStore } from '../stores/user';
import { useAdminStore } from '../stores/admin';
import { useSettingsStore } from '../stores/settings';
import { usePersonalAccountStore } from '../stores/personalAccount';
import { adminApi } from '../api/admin';
import { formatDuration } from '../utils/format';
import { isPersonalLikeSupported, PERSONAL_UNAVAILABLE_MESSAGE } from '../utils/personal';
import { performPersonalLikeFlow } from '../utils/personalLikeFlow';
import { Download, ListOrdered, Repeat1, Shuffle, SkipForward, SkipBack, Play, Pause, Volume2, Volume1, VolumeX, Lock, ThumbsUp, Heart, Users, ListMusic, Search, Settings as SettingsIcon, Minimize2, Captions, Ellipsis, Loader2, Check, CircleAlert } from 'lucide-vue-next';
import { useLikedSongs } from '../composables/useLikedSongs';
import { useToast } from '../composables/useToast';
import { copyPlaybackDiagnostics } from '../utils/audioDiagnostics';

const player = usePlayerStore();
const ui = useUiStore();
const userStore = useUserStore();
const memberStatus = computed(() => userStore.reconnectingCount
    ? `在线成员，${userStore.reconnectingCount} 人正在重连` : '在线成员');
const adminStore = useAdminStore();
const settings = useSettingsStore();
const personal = usePersonalAccountStore();
const { addLikedSong } = useLikedSongs();
defineProps({ metadataTarget: { type: Object, default: null } });
const progressTrackRef = ref(null);
const { info, error } = useToast();
const mobileToolsOpen = ref(false);
const mobileToolsButton = ref(null);
function closeMobileTools(event) {
    if (!event.currentTarget.contains(event.relatedTarget)) mobileToolsOpen.value = false;
}
function dismissMobileTools() {
    mobileToolsOpen.value = false;
    mobileToolsButton.value?.focus();
}
watch(() => settings.isImmersive, () => { mobileToolsOpen.value = false; });

const retryAudio = () => {
  if (player.isPaused) return;
  info('正在重试本机播放…');
  player.requestAudioRetry();
};

const copyAudioDiagnostics = async () => {
  if (await copyPlaybackDiagnostics()) info('播放诊断已复制');
  else error('复制失败，请检查剪贴板权限后重试');
};

const nowPlaying = computed(() => player.nowPlaying);
const likeMarkers = computed(() => nowPlaying.value?.likeMarkers || []);
const durationMs = computed(() => Number(nowPlaying.value?.music?.duration) || 0);
const hasLiked = computed(() => !!nowPlaying.value?.likedUserIds?.includes(userStore.userToken));
const roomLikeLabel = computed(() => {
    const count = nowPlaying.value?.likedUserIds?.length || 0;
    return count > 0 ? `房间赞 ${count}` : '房间赞';
});
const personalLikeState = computed(() => personal.getLikeState(nowPlaying.value?.music));
const personalLiked = computed(() => !!personalLikeState.value.liked);
const personalButtonDisabled = computed(() =>
    !nowPlaying.value || !isPersonalLikeSupported(nowPlaying.value.music) || personalLikeState.value.loading
);
const personalButtonTitle = computed(() => {
    if (!nowPlaying.value) return '个人收藏';
    if (!isPersonalLikeSupported(nowPlaying.value.music)) return '仅网易云歌曲支持个人收藏';
    if (personalLikeState.value.loading) return '个人收藏处理中…';
    if (!personal.checked) return '正在读取网易云账号…';
    if (personal.available === false) return PERSONAL_UNAVAILABLE_MESSAGE;
    if (!personal.loggedIn) return '登录网易云账号后可个人收藏';
    return personalLiked.value ? '取消网易云收藏' : '收藏到网易云';
});
const isPreviousDisabled = computed(() =>
    !player.connected || !nowPlaying.value || !player.canPrevious || player.isSkipLocked
);
const previousTitle = computed(() => {
    if (!player.connected) return '未连接服务器';
    if (!nowPlaying.value) return '当前没有歌曲';
    if (!player.canPrevious) return '上一首暂不可用';
    if (player.isSkipLocked) return '切歌功能已被锁定';
    return `上一首${player.previousVotes > 0 ? ` (${player.previousVotes} 票)` : ''}`;
});

function handleRoomLike() {
    if (!nowPlaying.value || hasLiked.value) return;
    player.sendLike();
    addLikedSong(nowPlaying.value.music);
}

async function handlePersonalLike() {
    const music = nowPlaying.value?.music;
    if (!music || !isPersonalLikeSupported(music)) return;
    if (userStore.isGuest) {
        userStore.showNameModal = true;
        return;
    }

    // music 在此刻捕获；helper 会在 refresh/loadLike 后确认账号未切换
    const flow = await performPersonalLikeFlow(music, {
        account: personal,
        refreshStatus: () => personal.refreshStatus(),
        getLikeState: (target) => personal.getLikeState(target),
        loadLike: (target) => personal.loadLike(target),
        toggleLike: (target) => personal.toggleLike(target)
    });

    if (flow.status === 'unavailable') {
        error(PERSONAL_UNAVAILABLE_MESSAGE);
        return;
    }
    if (flow.status === 'not-logged-in') {
        info('请在设置中登录网易云账号');
        settings.openSettings('account');
        return;
    }
    if (flow.status === 'unknown') {
        error('个人收藏状态未知，请稍后重试');
        return;
    }
    if (flow.status === 'result' && !flow.result.ok && !flow.result.stale) {
        error(flow.result.message || '个人收藏失败');
    }
    // cancelled / busy / no-track：静默取消，不误报成功
}

onMounted(() => {
    personal.refreshStatus();
});

watch(
    () => [nowPlaying.value?.music?.platform, nowPlaying.value?.music?.id, personal.loggedIn],
    () => {
        const music = nowPlaying.value?.music;
        if (personal.loggedIn && isPersonalLikeSupported(music)) personal.loadLike(music);
    },
    { immediate: true }
);

const modeTitle = computed(() => {
    switch (player.playMode) {
        case 'SEQUENTIAL': return '顺序播放';
        case 'SHUFFLE': return '随机播放';
        case 'REPEAT_ONE': return '单曲循环';
        default: return '';
    }
});

// 投票切歌相关计算
const waitTimeLeft = computed(() => {
    if (!player.isVoteSkipEnabled || !nowPlaying.value) return 0;
    const elapsedSec = Math.floor(player.localProgress / 1000);
    return Math.max(0, player.voteSkipWaitTime - elapsedSec);
});

const isSkipDisabled = computed(() => {
    if (player.isSkipLocked) return true;
    if (player.isVoteSkipEnabled) {
        // 如果是点歌者（不可投票者），允许直接切歌，不受 15s 限制
        if (!canVote.value) return false;
        // 投票模式下：只有在等待时间结束后才能点击
        return waitTimeLeft.value > 0;
    }
    return false;
});

const canVote = computed(() => {
    // 只有非点歌者能投票
    return nowPlaying.value && nowPlaying.value.enqueuedById !== userStore.userToken;
});

const skipBtnTitle = computed(() => {
    if (player.isSkipLocked) return '切歌功能已被锁定';
    if (player.isVoteSkipEnabled) {
        if (!canVote.value) return '强制切歌';
        if (waitTimeLeft.value > 0) return `${waitTimeLeft.value}s 后可投票`;
        return `投票切歌 (${player.currentVotes}/${player.eligibleUsers})`;
    }
    return '下一首';
});

// === 进度与 seek 权限 ===
const displayProgressMs = computed(() => {
    if (player.seekPreviewMs != null) return player.seekPreviewMs;
    if (player.seekPending) return player.seekPending.positionMs;
    return player.localProgress;
});

const progressPercent = computed(() => {
    if (!durationMs.value) return 0;
    return Math.min(100, Math.max(0, (displayProgressMs.value / durationMs.value) * 100));
});

const roomClock = ref(Date.now());
const { pause: stopRoomClock, resume: startRoomClock } = useIntervalFn(() => {
    roomClock.value = Date.now();
}, 250, { immediate: false });
watch(() => !ui.visualsSuspended && player.localBufferHold && player.connected && !player.isPaused, (active) => {
    if (active) {
        roomClock.value = Date.now();
        startRoomClock();
    } else stopRoomClock();
}, { immediate: true });
const roomLiveMs = computed(() => {
    if (!player.localBufferHold || !player.connected || !durationMs.value) return null;
    // Unlike the local audio clock, the room's anchored position keeps advancing during a hold.
    void roomClock.value;
    const live = Math.min(durationMs.value, player.getCurrentProgress());
    return live > player.localProgress ? live : null;
});

const canSeek = computed(() => {
    if (!player.connected || !nowPlaying.value || durationMs.value <= 0 || player.isLoading) return false;
    if (adminStore.isVerified) return true; // 管理员独立密码权限，可越过 seek 锁
    if (userStore.isGuest) return false;    // 普通游客始终不可 seek
    return !player.isSeekLocked;            // 正式成员仅在解锁时允许
});

const seekTitle = computed(() => {
    if (!player.connected) return '未连接服务器';
    if (!nowPlaying.value) return '当前没有可调整的歌曲';
    if (durationMs.value <= 0) return '当前歌曲时长无效';
    if (player.isLoading) return '歌曲加载中，暂时无法调整进度';
    if (adminStore.isVerified) return '调整播放进度（管理员）';
    if (userStore.isGuest) return '游客不能调整播放进度';
    if (player.isSeekLocked) return '进度调整：仅管理员';
    return '调整播放进度';
});

// === 拖动 / 键盘交互 ===
const isDragging = ref(false);
const isKeyboardAdjusting = ref(false);
const dragPlaybackId = ref('');
let dragPointerId = null;

const clampPosition = (value) => Math.min(durationMs.value, Math.max(0, Math.round(value)));

function positionFromClientX(clientX) {
    const el = progressTrackRef.value;
    if (!el) return 0;
    const rect = el.getBoundingClientRect();
    const ratio = rect.width > 0 ? Math.min(1, Math.max(0, (clientX - rect.left) / rect.width)) : 0;
    return clampPosition(ratio * durationMs.value);
}

function updatePreviewFromClientX(clientX) {
    player.setSeekPreview(positionFromClientX(clientX));
}

function addDragListeners() {
    window.addEventListener('pointermove', handleWindowPointerMove);
    window.addEventListener('pointerup', handleWindowPointerUp);
    window.addEventListener('pointercancel', handleWindowPointerCancel);
}

function removeDragListeners() {
    window.removeEventListener('pointermove', handleWindowPointerMove);
    window.removeEventListener('pointerup', handleWindowPointerUp);
    window.removeEventListener('pointercancel', handleWindowPointerCancel);
}

// pointer capture 需要在结束时显式释放；丢失时浏览器会自动释放，这里都做兜底
function releaseDragPointerCapture() {
    if (dragPointerId == null) return;
    try {
        progressTrackRef.value?.releasePointerCapture?.(dragPointerId);
    } catch (e) {
        // 已由浏览器自动释放（例如 pointerup 后）时忽略
    }
    dragPointerId = null;
}

function cancelSeekInteraction() {
    isDragging.value = false;
    isKeyboardAdjusting.value = false;
    removeDragListeners();
    releaseDragPointerCapture();
    player.clearSeekPreview();
}

function handleProgressPointerDown(event) {
    if (!canSeek.value) return;
    if (event.button != null && event.button !== 0) return;
    event.preventDefault();
    isKeyboardAdjusting.value = false;
    isDragging.value = true;
    dragPlaybackId.value = player.playbackId; // 冻结拖动起始播放标识
    dragPointerId = event.pointerId;
    updatePreviewFromClientX(event.clientX);
    progressTrackRef.value?.focus?.();
    try {
        progressTrackRef.value?.setPointerCapture?.(event.pointerId);
    } catch (e) {
        // 不支持 pointer capture 时仍由 window 监听兜底
    }
    addDragListeners();
}

function handleWindowPointerMove(event) {
    if (!isDragging.value) return;
    if (dragPointerId != null && event.pointerId !== dragPointerId) return;
    updatePreviewFromClientX(event.clientX);
}

function handleWindowPointerUp(event) {
    if (!isDragging.value) return;
    if (dragPointerId != null && event.pointerId !== dragPointerId) return;
    const position = positionFromClientX(event.clientX);
    const frozenPlaybackId = dragPlaybackId.value;
    isDragging.value = false;
    removeDragListeners();
    releaseDragPointerCapture();
    player.clearSeekPreview();

    // 拖动期间换歌：直接丢弃旧位置，不给新曲发送
    if (!canSeek.value || player.playbackId !== frozenPlaybackId) return;
    submitSeek(frozenPlaybackId, position);
}

function handleWindowPointerCancel(event) {
    if (dragPointerId != null && event && event.pointerId !== dragPointerId) return;
    // pointercancel（系统手势/来电等）只取消，不提交
    cancelSeekInteraction();
}

const KEY_STEP_MS = 5000;
const KEY_PAGE_MS = 30000;

function handleProgressKeydown(event) {
    if (!canSeek.value) return;
    const base = player.seekPreviewMs != null ? player.seekPreviewMs : displayProgressMs.value;
    let next = null;
    switch (event.key) {
        case 'ArrowLeft': next = base - KEY_STEP_MS; break;
        case 'ArrowRight': next = base + KEY_STEP_MS; break;
        case 'PageDown': next = base - KEY_PAGE_MS; break;
        case 'PageUp': next = base + KEY_PAGE_MS; break;
        case 'Home': next = 0; break;
        case 'End': next = durationMs.value; break;
        default: return;
    }
    event.preventDefault();
    if (!isKeyboardAdjusting.value) {
        dragPlaybackId.value = player.playbackId;
    }
    isKeyboardAdjusting.value = true;
    player.setSeekPreview(clampPosition(next));
}

function commitKeyboardSeek() {
    if (!isKeyboardAdjusting.value) return;
    const frozenPlaybackId = dragPlaybackId.value;
    const position = player.seekPreviewMs;
    isKeyboardAdjusting.value = false;
    player.clearSeekPreview();

    if (position == null || !canSeek.value || player.playbackId !== frozenPlaybackId) return;
    submitSeek(frozenPlaybackId, position);
}

function handleProgressKeyup(event) {
    if (!isKeyboardAdjusting.value) return;
    if (!['ArrowLeft', 'ArrowRight', 'PageUp', 'PageDown', 'Home', 'End'].includes(event.key)) return;
    commitKeyboardSeek();
}

function handleProgressBlur() {
    if (isKeyboardAdjusting.value) commitKeyboardSeek();
}

async function submitSeek(frozenPlaybackId, positionMs) {
    if (frozenPlaybackId !== player.playbackId) return; // 切歌期间的旧请求
    const position = clampPosition(positionMs);
    player.beginSeekPending(frozenPlaybackId, position);

    if (adminStore.isVerified) {
        if (!adminStore.adminPassword) {
            player.clearSeekPending();
            settings.openSettings('room');
            error('请重新验证管理员密码');
            return;
        }
        try {
            await adminApi.playerAction(adminStore.adminPassword, 'SEEK', {
                playbackId: frozenPlaybackId,
                positionMs: position
            });
            // 成功后不动 isPaused；服务器广播会带新的 seekRevision 触发音频对齐
        } catch (e) {
            player.clearSeekPending();
            if (e?.response?.status === 403) {
                adminStore.logout();
                settings.openSettings('room');
                error('管理员验证已失效，请重新验证');
            } else {
                error(e?.response?.data?.message || '进度调整失败');
            }
            player.requestResync();
        }
        return;
    }

    if (userStore.isGuest || player.isSeekLocked) {
        player.clearSeekPending();
        return;
    }
    player.sendMemberSeek(frozenPlaybackId, position);
}

// 拖动/键盘调整中发生换歌：取消本次调整，不向新曲提交旧位置
watch(() => player.playbackId, () => {
    if (isDragging.value || isKeyboardAdjusting.value) cancelSeekInteraction();
});

// 权限在交互过程中变化（例如管理员重新锁定）：取消未提交的调整
watch(canSeek, (allowed) => {
    if (!allowed && (isDragging.value || isKeyboardAdjusting.value)) cancelSeekInteraction();
});

// --- 音量逻辑 ---
const toggleMute = ui.toggleMute;
const adjustVolumeByWheel = ({ deltaY }) => {
  if (deltaY) ui.setVolume(ui.volume - Math.sign(deltaY) * 0.02);
};

// --- 下载逻辑 ---
const downloadCurrentMusic = async () => {
  if (!nowPlaying.value) return;
  const music = nowPlaying.value.music;
  info(`正在下载《${music.name}》…`);
  try {
    const response = await fetch(music.url);
    if (!response.ok) throw new Error('Network error');
    const blob = await response.blob();
    const blobUrl = window.URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = blobUrl;
    link.download = `${music.name} - ${music.artists[0]}.mp3`;
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
    window.URL.revokeObjectURL(blobUrl);
  } catch (e) {
    window.open(music.url, '_blank');
    error('未能直接下载，已在新标签页打开音频。');
  }
};

// 跳转源页面
const openSourcePage = () => {
  if (!nowPlaying.value) return;
  const { platform, id } = nowPlaying.value.music;
  let url = platform === 'netease' ? `https://music.163.com/#/song?id=${id}` : `https://www.bilibili.com/video/${id}`;
  if (url) window.open(url, '_blank');
};

onUnmounted(() => {
  removeDragListeners();
  releaseDragPointerCapture();
});
</script>

<style scoped>
/* 圆形次级控制：默认透明，hover 轻微圆形底色，focus 主题色环 */
.ctl-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 36px;
  height: 36px;
  flex-shrink: 0;
  border-radius: 9999px;
  color: rgb(var(--mp-muted));
  transition: background-color 150ms ease, color 150ms ease;
}
.ctl-btn:hover {
  background-color: rgb(var(--mp-strong) / 0.10);
  color: rgb(var(--mp-title));
}
.ctl-btn:focus-visible {
  outline: none;
  box-shadow: 0 0 0 2px rgb(var(--mp-accent) / 0.45);
}
.ctl-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}
.ctl-btn:disabled:hover {
  background-color: transparent;
  color: rgb(var(--mp-muted));
}

.ctl-btn-sm {
  width: 32px;
  height: 32px;
}
.ctl-btn.is-active {
  color: rgb(var(--mp-accent));
}
.ctl-btn.is-active:hover {
  color: rgb(var(--mp-accent));
  background-color: rgb(var(--mp-accent) / 0.14);
}
.ctl-btn.heart-active {
  color: #ef4444;
}
.ctl-btn.heart-active:hover {
  color: #ef4444;
  background-color: rgb(239 68 68 / 0.12);
}

/* 主播放/暂停：42px 正圆，半透明柔和底 */
.play-circle {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 42px;
  height: 42px;
  flex-shrink: 0;
  border-radius: 9999px;
  background-color: rgb(var(--mp-strong) / 0.10);
  color: rgb(var(--mp-title));
  transition: background-color 150ms ease, color 150ms ease;
}
.play-circle:hover {
  background-color: rgb(var(--mp-accent) / 0.15);
  color: rgb(var(--mp-accent));
}
.play-circle:focus-visible {
  outline: none;
  box-shadow: 0 0 0 2px rgb(var(--mp-accent) / 0.45);
}
.play-circle:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}
.play-circle:disabled:hover {
  background-color: rgb(var(--mp-strong) / 0.10);
  color: rgb(var(--mp-title));
}

.play-circle-sm {
  width: 42px;
  height: 42px;
}

/* 桌面：三栏 grid，中间控制组严格居中，右侧功能组靠右 */
.player-root {
  display: flex;
}
@media (min-width: 768px) {
  .player-root {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr);
  }
  .player-right {
    justify-self: end;
  }
}

/* 场景文字/轨道：普通模式跟随主题 */
.scene-title {
  color: rgb(var(--mp-title));
}
.scene-muted {
  color: rgb(var(--mp-muted));
}
.scene-track {
  background-color: rgb(var(--mp-line));
}
.progress-hit:focus-visible {
  box-shadow: inset 0 0 0 2px rgb(var(--mp-accent) / 0.55);
}

/* 沉浸播放：较通透取色渐变 + 真实 backdrop 模糊，细节来自舞台延伸层 */
.player-immersive {
  background-image: linear-gradient(
    90deg,
    rgb(var(--mp-scene-left, var(--mp-bg)) / 0.40),
    rgb(var(--mp-scene-right, var(--mp-bg)) / 0.55)
  );
  border-top: 0;
  box-shadow: none;
  backdrop-filter: blur(20px) saturate(1.12);
  -webkit-backdrop-filter: blur(20px) saturate(1.12);
}

/* 沉浸模式文字/图标/轨道使用与封面一致的对比色，不跟随个人明暗主题 */
.player-immersive .scene-title {
  color: rgb(var(--mp-scene-title, var(--mp-title)));
}
.player-immersive .scene-muted {
  color: rgb(var(--mp-scene-muted, var(--mp-muted)));
}
.player-immersive .scene-track {
  background-color: rgb(var(--mp-scene-muted, var(--mp-line)) / 0.30);
}
.player-immersive .progress-thumb {
  border-color: rgb(var(--mp-scene-right, var(--mp-bg)));
}
.player-immersive .ctl-btn {
  color: rgb(var(--mp-scene-muted, var(--mp-muted)));
}
.player-immersive .ctl-btn:hover {
  background-color: rgb(var(--mp-scene-title, var(--mp-title)) / 0.12);
  color: rgb(var(--mp-scene-title, var(--mp-title)));
}
.player-immersive .ctl-btn.heart-active {
  color: #ef4444;
}
.player-immersive .ctl-btn.heart-active:hover {
  color: #ef4444;
  background-color: rgb(239 68 68 / 0.14);
}
.player-immersive .play-circle {
  background-color: rgb(var(--mp-scene-title, var(--mp-title)) / 0.14);
  color: rgb(var(--mp-scene-title, var(--mp-title)));
}
.player-immersive .play-circle:hover {
  background-color: rgb(var(--mp-accent) / 0.20);
  color: rgb(var(--mp-accent));
}
.player-standard { box-shadow: 0 -4px 22px rgb(var(--mp-scrim) / 0.08); }
.player-standard .scene-title { font-size: 14px; }
.player-standard .play-circle {
  background: rgb(var(--mp-strong));
  color: rgb(var(--mp-on-strong));
}
.player-standard .play-circle:hover:not(:disabled) {
  background: rgb(var(--mp-accent));
  color: rgb(var(--mp-on-accent));
}
.player-standard .feedback-pill {
  width: auto;
  min-width: 32px;
  height: 30px;
  gap: 5px;
  padding-inline: 7px;
  white-space: nowrap;
  font-size: 11px;
  font-weight: 600;
}
.player-standard .feedback-pill svg { width: 15px; height: 15px; }
.player-standard .feedback-room, .player-standard .feedback-room:hover {
  background: rgb(var(--mp-room-like) / 0.14);
  color: rgb(var(--mp-room-like-ink));
}
.player-standard .feedback-heart, .player-standard .feedback-heart:hover {
  background: rgb(var(--mp-heart) / 0.11);
  color: rgb(var(--mp-heart-ink));
}
.player-standard .feedback-pill:hover:not(:disabled), .player-standard .feedback-pill[aria-pressed="true"] {
  box-shadow: inset 0 0 0 1px currentColor;
}
.player-standard .feedback-pill[aria-pressed="true"] { opacity: 1; }
.player-standard .lyrics-pill { width: auto; gap: 5px; padding-inline: 8px; font-size: 11px; white-space: nowrap; }
.player-standard .lyrics-pill[aria-pressed="true"] {
  color: rgb(var(--mp-accent-ink));
  background: rgb(var(--mp-accent) / 0.12);
}
.room-position-label { opacity: 0; pointer-events: none; }
.progress-hit:hover .room-position-label, .progress-hit:focus-within .room-position-label { opacity: 1; }
.buffer-action {
  @apply rounded-full bg-surface-2 px-2.5 py-1.5 font-semibold text-content hover:bg-surface-3 disabled:cursor-not-allowed disabled:opacity-50;
}
.buffer-primary { @apply bg-sync-ink/10 text-sync-ink hover:bg-sync-ink/20; }
.mobile-tool {
  @apply flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left hover:bg-surface-2 disabled:opacity-50;
}
@media (max-width: 767px) {
  .player-standard { gap: 4px; padding-inline: 8px; }
  .player-standard .player-left { gap: 4px; }
  .player-standard .feedback-pill { min-width: 28px; padding-inline: 5px; }
  .room-position-label { opacity: 1; }
}
@media (min-width: 768px) and (max-width: 1023px) {
  .player-standard .volume-track { width: 3rem; }
  .player-standard .volume-number { display: none; }
}
.caption-info { width: 100%; padding: 0; gap: 6px; }
.caption-info .scene-title { font-size: clamp(20px, 2.05vw, 34px); font-weight: 700; letter-spacing: -.025em; }
.caption-info .player-detail { font-size: 14px; margin-top: 6px; }
.caption-info .feedback-pill { width: 34px; height: 38px; }
.caption-info .feedback-text { display: none; }
.caption-info .feedback-room { color: rgb(var(--mp-room-like-ink, var(--mp-content))); }
.caption-info .feedback-heart { color: rgb(var(--mp-heart-ink)); }
.player-standard.with-caption {
  margin: 0 var(--room-right-inset, 4vw) 0 4vw;
  padding: 0;
  grid-template-columns: auto auto minmax(80px,1fr) auto auto;
  grid-template-areas: "transport elapsed track duration tools";
  background: transparent;
  border-top: 1px solid rgb(var(--mp-title) / .12);
  box-shadow: none;
}
.with-caption .transport { grid-area: transport; margin-left: 44px; gap: 6px; }
.with-caption .elapsed { grid-area: elapsed; }
.with-caption .duration { grid-area: duration; }
.with-caption .progress-hit { grid-area: track; position: relative; top: 5px; }
.with-caption .progress-hit .scene-track { height: 4px; background-color: rgb(var(--mp-title) / .20); }
.with-caption .progress-thumb { top: 2px; opacity: 1; }
.with-caption .player-right { grid-area: tools; }
@media (max-width: 1100px) {
  .with-caption .player-right { gap: 0; }
  .with-caption .volume-number, .with-caption .lyrics-pill span { display: none; }
  .with-caption .volume-track { width: 54px; }
  .with-caption .transport { gap: 0; margin-left: 38px; }
}
@media (min-height: 675px) {
  .player-standard.with-caption { margin-bottom: 10px; }
  .with-caption .transport, .with-caption .elapsed, .with-caption .duration, .with-caption .player-right { padding-top: 8px; }
  .with-caption .progress-hit { top: 9px; }
}
</style>
