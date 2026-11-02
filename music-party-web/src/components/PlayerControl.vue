<template>
  <div
      class="h-24 flex items-center px-4 md:px-8 relative z-50"
      :class="settings.isImmersive ? 'player-immersive' : 'bg-surface border-t border-medical-200 shadow-lg'"
  >
    <!-- 封面：轻微圆角缩略图，无硬边框/切角/扫描线 -->
    <div
        id="tutorial-source"
        @click="openSourcePage"
        class="w-16 h-16 -mt-6 md:mt-0 flex-shrink-0 relative z-10 bg-deep cursor-pointer group overflow-hidden rounded-md"
        title="打开歌曲来源页面"
        aria-label="打开歌曲来源页面"
    >
      <CoverImage
          :src="nowPlaying?.music.coverUrl"
          :fallback-src="coverProxyUrl"
          :scanline="false"
          class="w-full h-full transition-transform duration-300 group-hover:scale-105 group-hover:opacity-70"
      />

      <!-- 悬浮时的遮罩和图标 -->
      <div class="absolute inset-0 flex items-center justify-center opacity-0 group-hover:opacity-100 transition-opacity duration-300 bg-black/40">
        <ExternalLink class="w-5 h-5 text-white" :stroke-width="1.75" />
      </div>
    </div>

    <!-- 中间：信息与进度 -->
    <div class="flex-1 ml-4 mr-4 md:mr-8 flex flex-col justify-center min-w-0">
      <div class="flex justify-between items-end mb-1">
        <div class="overflow-hidden w-full">
          <!-- 标题显示逻辑与样式 -->
          <h2 class="text-lg font-bold truncate leading-tight transition-colors duration-300"
              :class="!player.connected ? 'text-orange-600 animate-pulse' : 'text-medical-900'"
          >
            {{
              !player.connected
                  ? '!CONNECTION LOST!'
                  : (nowPlaying ? nowPlaying.music.name : 'WAITING FOR SIGNAL...')
            }}
          </h2>

          <!-- 副标题显示逻辑与样式 -->
          <p class="text-xs font-sans truncate transition-colors duration-300"
             :class="!player.connected ? 'text-orange-500 animate-pulse' : 'text-medical-800/60'"
          >
            {{
              !player.connected
                  ? 'RECONNECT SERVER...'
                  : (nowPlaying ? nowPlaying.music.artists.join(' / ') : 'SYSTEM STANDBY')
            }}
          </p>
        </div>

        <!-- 时间显示 -->
        <div class="hidden md:block font-mono text-xs text-medical-800/60 flex-shrink-0 ml-2">
           <span v-if="player.isLoading" class="text-accent animate-pulse">SYNCING SERVER...</span>
           <span v-if="player.isBuffering" class="animate-pulse text-accent">BUFFERING...</span>
           <span v-else>{{ formatDuration(displayProgressMs) }} / {{ formatDuration(durationMs) }}</span>
        </div>
      </div>

      <!-- 可拖拽进度条（拖动只预览；pointerup / 键盘提交各只发一次） -->
      <div
          ref="progressTrackRef"
          class="group/progress relative -my-1.5 w-full select-none touch-none rounded py-2 outline-none focus-visible:ring-2 focus-visible:ring-accent/40"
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
        <div class="relative h-1.5 w-full rounded-full bg-medical-200">
          <!-- 点赞打点 -->
          <div
              v-for="(marker, index) in likeMarkers"
              :key="index"
              class="absolute z-20 transition-all duration-300 transform -translate-y-1/2 top-1/2"
              :style="{ left: (marker / (durationMs || 1)) * 100 + '%' }"
          >
            <Zap class="w-3 h-3 drop-shadow-md text-accent fill-accent" />
          </div>

          <!-- 进度填充 -->
          <div
              class="absolute inset-y-0 left-0 rounded-full transition-all duration-200 ease-linear"
              :class="player.isErrorState ? 'bg-red-500' : 'bg-accent'"
              :style="{ width: progressPercent + '%' }"
          ></div>
        </div>

        <!-- 可拖动时的滑块（悬停/聚焦/拖动显示） -->
        <div
            v-if="canSeek"
            class="pointer-events-none absolute top-1/2 h-3 w-3 -translate-y-1/2 rounded-full border-2 border-surface bg-accent shadow transition-opacity duration-150"
            :class="isDragging || isKeyboardAdjusting
              ? 'opacity-100'
              : 'opacity-0 group-hover/progress:opacity-100 group-focus-within/progress:opacity-100'"
            :style="{ left: `calc(${progressPercent}% - 6px)` }"
        ></div>

        <!-- 拖动/键盘预览时间 -->
        <div
            v-if="isDragging || isKeyboardAdjusting"
            class="pointer-events-none absolute -top-6 -translate-x-1/2 whitespace-nowrap rounded bg-deep px-1.5 py-0.5 font-mono text-[10px] text-on-deep shadow"
            :style="{ left: `${progressPercent}%` }"
        >
          {{ formatDuration(displayProgressMs) }}
        </div>
      </div>
      
      <!-- 移动端简易控制：圆形图标按钮 -->
      <div class="flex md:hidden items-center justify-end gap-2 mt-2">
        <button
            id="tutorial-download-mobile"
            @click="downloadCurrentMusic"
            class="ctl-btn ctl-btn-sm"
            title="下载当前歌曲"
            aria-label="下载当前歌曲"
        >
          <Download class="w-[18px] h-[18px]" :stroke-width="1.75" />
        </button>
        <button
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
             <!-- Badge -->
             <div v-if="player.isVoteSkipEnabled && canVote && player.currentVotes > 0" class="absolute -top-1 -right-1 bg-accent text-white text-[8px] font-bold px-1 min-w-[12px] h-3 flex items-center justify-center rounded-full shadow-sm">
                {{ player.currentVotes }}
             </div>
         </button>
      </div>
    </div>

    <!-- PC端：右侧控制区（圆形图标按钮，去掉方块与竖向分隔线） -->
    <div class="hidden md:flex items-center gap-4 flex-shrink-0">
      
      <!-- 播放控制 -->
      <div class="flex items-center gap-1.5">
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
            id="tutorial-random"
            @click="player.cyclePlayMode"
            :disabled="player.isPlayModeLocked"
            class="ctl-btn"
            :title="modeTitle"
            :aria-label="modeTitle"
        >
            <ListOrdered v-if="player.playMode === 'SEQUENTIAL'" class="w-5 h-5" :stroke-width="1.75" />
            <Shuffle v-else-if="player.playMode === 'SHUFFLE'" class="w-5 h-5" :stroke-width="1.75" />
            <Repeat1 v-else class="w-5 h-5" :stroke-width="1.75" />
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
            <!-- Badge -->
            <div v-if="player.isVoteSkipEnabled && canVote && player.currentVotes > 0" class="absolute -top-1 -right-1 bg-accent text-white text-[10px] font-bold px-1 min-w-[14px] h-3.5 flex items-center justify-center rounded-sm shadow-sm">
                {{ player.currentVotes }}
            </div>
            <!-- Wait Timer Hint -->
            <div v-if="player.isVoteSkipEnabled && canVote && waitTimeLeft > 0" class="absolute -bottom-6 left-1/2 -translate-x-1/2 bg-deep text-on-deep text-[8px] px-1 py-0.5 rounded-sm opacity-0 group-hover/skip:opacity-100 transition-opacity whitespace-nowrap">
                {{ waitTimeLeft }}s 后可投票
            </div>
        </button>
      </div>

      <!-- 音量控制 -->
      <div class="flex items-center gap-1.5">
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

        <!-- 滑块容器 -->
        <div
            ref="volumeTrackRef"
            class="w-24 h-6 flex items-center relative cursor-pointer touch-none group/volume"
            @mousedown="handleVolumeMouseDown"
        >
          <!-- 圆头轨道 -->
          <div class="w-full h-1 bg-medical-200 rounded-full relative">
            <!-- 橙色填充层与圆形小滑块 -->
            <div
                class="h-full bg-accent transition-colors relative rounded-full"
                :style="{ width: (ui.volume * 100) + '%' }"
            >
              <div class="absolute right-0 top-1/2 -translate-y-1/2 translate-x-1/2 w-2.5 h-2.5 rounded-full bg-accent border border-surface shadow-sm transition-transform group-hover/volume:scale-110"></div>
            </div>
          </div>
        </div>

        <div class="w-8 text-[10px] font-mono text-medical-400 text-right">
          {{ Math.round(ui.volume * 100) }}%
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, watch, onUnmounted } from 'vue';
import { usePlayerStore } from '../stores/player';
import { useUiStore } from '../stores/ui';
import { useUserStore } from '../stores/user';
import { useAdminStore } from '../stores/admin';
import { useSettingsStore } from '../stores/settings';
import { adminApi } from '../api/admin';
import { getCoverProxyUrl } from '../utils/cover';
import { formatDuration } from '../utils/format';
import { Download, ListOrdered, Repeat1, Shuffle, SkipForward, Play, Pause, Volume2, Volume1, VolumeX, ExternalLink, Zap, Lock } from 'lucide-vue-next';
import CoverImage from './CoverImage.vue';
import { useToast } from '../composables/useToast';

const player = usePlayerStore();
const ui = useUiStore();
const userStore = useUserStore();
const adminStore = useAdminStore();
const settings = useSettingsStore();
const volumeTrackRef = ref(null);
const progressTrackRef = ref(null);
const { info, error } = useToast();

const nowPlaying = computed(() => player.nowPlaying);
const likeMarkers = computed(() => nowPlaying.value?.likeMarkers || []);
const coverProxyUrl = computed(() => getCoverProxyUrl(nowPlaying.value?.music));
const durationMs = computed(() => Number(nowPlaying.value?.music?.duration) || 0);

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
    return 'Next';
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
const lastVolume = ref(0.5);
const isDraggingVolume = ref(false);

const toggleMute = () => {
  if (ui.volume > 0) {
    lastVolume.value = ui.volume;
    ui.setVolume(0);
  } else {
    ui.setVolume(lastVolume.value > 0 ? lastVolume.value : 0.5);
  }
};

// 音量拖拽
const updateVolumeByMouse = (e) => {
  if (!volumeTrackRef.value) return;
  const rect = volumeTrackRef.value.getBoundingClientRect();
  const x = e.clientX - rect.left;
  const percentage = Math.max(0, Math.min(1, x / rect.width));
  ui.setVolume(parseFloat(percentage.toFixed(2)));
};

const handleVolumeMouseDown = (e) => {
  isDraggingVolume.value = true;
  updateVolumeByMouse(e);
  window.addEventListener('mousemove', handleVolumeMouseMove);
  window.addEventListener('mouseup', handleVolumeMouseUp);
};
const handleVolumeMouseMove = (e) => { if (isDraggingVolume.value) updateVolumeByMouse(e); };
const handleVolumeMouseUp = () => {
  isDraggingVolume.value = false;
  window.removeEventListener('mousemove', handleVolumeMouseMove);
  window.removeEventListener('mouseup', handleVolumeMouseUp);
};

// --- 下载逻辑 ---
const downloadCurrentMusic = async () => {
  if (!nowPlaying.value) return;
  const music = nowPlaying.value.music;
  info(`Starting download: ${music.name}...`);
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
    error('Blob download failed, opening new tab.');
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
  window.removeEventListener('mousemove', handleVolumeMouseMove);
  window.removeEventListener('mouseup', handleVolumeMouseUp);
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

/* 沉浸播放：底栏半透明融入舞台取色底，不硬接白/黑块 */
.player-immersive {
  background-color: color-mix(in srgb, var(--console-base, rgb(var(--mp-bg))) 86%, transparent);
  border-top: 1px solid color-mix(in srgb, rgb(var(--mp-line)) 40%, transparent);
  box-shadow: none;
  backdrop-filter: blur(18px) saturate(1.05);
  -webkit-backdrop-filter: blur(18px) saturate(1.05);
}
</style>
