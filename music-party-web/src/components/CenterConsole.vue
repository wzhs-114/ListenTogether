<template>
  <div
      ref="consoleRef"
      class="console-stage relative h-full w-full overflow-hidden"
      :class="{ 'is-immersive': isImmersive, 'is-compact': isCompact, 'is-browsing': isImmersive && !isFollowing }"
      :style="consoleStyle"
  >
    <div class="console-content relative h-full w-full">
      <!-- ===== 桌面/沉浸：完整 contain 方形封面贴左，右缘单层羽化融入取色底 ===== -->
      <div class="console-hero">
        <div class="relative h-full w-full select-none overflow-hidden">
          <!-- 图片/占位层共用一层 mask：只羽化封面自身右缘，不做全画布二次蒙灰 -->
          <div class="scene-stack absolute inset-0">
            <div
                v-if="showPlaceholder"
                class="scene-placeholder absolute inset-0"
            >
              <div
                  v-if="showPlaceholderContent"
                  class="flex h-full w-full flex-col items-center justify-center gap-3"
              >
                <ImageOff class="h-10 w-10 opacity-60" :stroke-width="1.4" />
                <span class="font-mono text-[10px] tracking-[0.22em]">{{ placeholderLabel }}</span>
                <button
                    v-if="status === 'failed' && hasCoverSource"
                    type="button"
                    class="cover-retry"
                    :disabled="!coverCanRefresh"
                    :aria-busy="coverRefreshing"
                    @click="refreshCover"
                >{{ coverRefreshing ? '重试中…' : '重试封面' }}</button>
              </div>
            </div>

            <img
                v-for="(layer, index) in layers"
                :key="layer.id"
                :src="layer.src"
                alt=""
                draggable="false"
                class="scene-layer absolute inset-0 h-full w-full object-contain"
                :class="{ 'is-active': layer.active }"
                :style="{ zIndex: index + 1 }"
                @error="onCoverLayerError(layer)"
            />
          </div>

          <!-- 首次载入提示：切歌旧图保留时不遮挡 -->
          <div
              v-if="showLoading"
              class="pointer-events-none absolute inset-x-0 bottom-3 z-20 flex justify-center"
          >
            <span class="flex items-center gap-2 rounded-full px-3 py-1 font-mono text-[10px] tracking-[0.18em] backdrop-blur"
                  :class="isImmersive ? 'bg-scrim/45 text-on-deep' : 'bg-surface/95 text-content'">
              <Loader2 class="h-3 w-3 motion-safe:animate-spin" />
              载入中
            </span>
          </div>

        </div>
      </div>

      <div v-if="showCaption" ref="metadataTarget" class="cover-caption" />
      <div v-if="isImmersive && !isCompact && layers.length"
           class="scene-cover-shade" aria-hidden="true" />

      <!-- ===== 右侧：标题 + 聚焦歌词 ===== -->
      <div class="console-right">
        <div class="console-right-inner">
          <div ref="metaRef" class="console-meta">
          <div class="console-meta-flags mb-3 flex flex-wrap items-center gap-1.5 px-1 text-xs font-medium">
            <span v-if="requesterDisplay" class="inline-flex max-w-full items-center gap-1.5 rounded-full bg-accent/15 py-1 pl-1 pr-2.5 text-accent-ink">
              <MemberAvatar v-if="requesterName" :name="requesterName" class="size-5 bg-accent/15 text-[10px] text-accent-ink" />
              <Radio v-else class="size-4" aria-hidden="true" />
              <span class="truncate">{{ requesterDisplay }}</span>
            </span>
            <span v-if="player.nowPlaying" class="inline-flex items-center gap-1.5 rounded-full bg-surface-3 px-2.5 py-1 text-content">
              {{ playbackMode }}<template v-if="trackSourceLabel"> · {{ trackSourceLabel }}</template>
            </span>
            <span v-if="player.nowPlaying && player.connected && !player.isPaused && (player.localBufferHold || player.isBuffering)"
                  class="inline-flex items-center gap-1.5 rounded-full bg-live/10 px-2.5 py-1 text-live-ink">
              <span class="size-1.5 shrink-0 rounded-full bg-live" aria-hidden="true"></span>
              房间正在播放（{{ userStore.onlineUsers.length }} 人同步收听中）
            </span>
          </div>

          <!-- 当前曲目：长标题自然换行，不挤垮歌词区 -->
          <div v-if="!showCaption" class="console-meta-track mb-3 px-1">
            <h2 class="console-track-title line-clamp-2 break-words text-[20px] font-semibold leading-tight text-title md:text-[26px]">
              {{ trackTitle }}
            </h2>
            <p v-if="isImmersive || player.nowPlaying" class="console-meta-artists mt-1 truncate text-[12px] text-muted md:text-[13px]">{{ trackArtists }}</p>
            <p
                v-if="isImmersive && immersiveMetaLine"
                class="console-meta-line"
            >{{ immersiveMetaLine }}</p>
          </div>
          </div>

          <div class="console-lyrics-panel">
          <div v-if="!isFollowing && lines.length > 0" class="lyrics-resume mb-2 flex justify-end px-1">
            <button
                class="text-[13px] font-medium text-accent transition-colors hover:text-accent-hover"
                @click="resumeFollow"
            >
              回到当前行
            </button>
          </div>

          <!-- 聚焦歌词：固定高度 + 首末半视口留白，滚轮只暂停跟随、不 seek -->
          <div
              ref="lyricsScrollRef"
              class="lyrics-scroll relative overflow-y-auto overscroll-contain pr-2"
              @wheel.passive="pauseFollow"
              @touchmove.passive="pauseFollow"
              @pointerdown="pauseFollow"
          >
            <div v-if="lyricView === 'loading'" class="flex h-full items-center">
              <span class="font-mono text-[11px] tracking-[0.18em] text-muted">歌词加载中…</span>
            </div>
            <div v-else-if="lyricView === 'error'" class="flex h-full items-center">
              <button type="button" @click="player.retryLyrics()"
                      class="rounded px-2 py-2 text-sm font-medium underline underline-offset-4 focus-visible:ring-2 focus-visible:ring-accent">
                歌词加载失败 · 重试歌词
              </button>
            </div>
            <div v-else-if="lyricView === 'instrumental'" class="flex h-full items-center">
              <span class="font-mono text-[11px] tracking-[0.18em] text-muted">纯音乐，请欣赏</span>
            </div>
            <div v-else-if="lyricView === 'empty'" class="flex h-full items-center">
              <span class="font-mono text-[11px] tracking-[0.18em] text-muted">暂无歌词</span>
            </div>
            <div v-else-if="lyricView === 'idle'" class="flex h-full items-center">
              <span class="font-mono text-[11px] tracking-[0.18em] text-muted">等待播放…</span>
            </div>

            <ul v-else :style="{ paddingTop: `${lyricsPad}px`, paddingBottom: `${lyricsPad}px` }">
              <li
                  v-for="(line, i) in lines"
                  :key="`${line.time}-${i}`"
                  :ref="el => setLineRef(el, i)"
                  class="lyric-line border-l-2 py-1.5 pl-3.5 md:pl-5"
                  :class="i === activeIndex ? 'is-active border-accent/70' : 'border-transparent'"
                  :style="lineStyle(i)"
              >
                <p class="lyric-original text-[18px] leading-[1.55] md:text-[20px]">{{ line.text }}</p>
                <p
                    v-if="settings.showTranslation && line.translation"
                    class="lyric-translation mt-1 text-[12px] leading-[1.5] md:text-[15px]"
                >{{ line.translation }}</p>
              </li>
            </ul>
          </div>
        </div>
      </div>
    </div>
  </div>

    <!-- 手动刷新封面：固定在舞台可见区（底栏上方），hover/focus/touch 均可达 -->
    <button
        type="button"
        class="cover-refresh"
        :class="{ 'is-error': status === 'failed' || coverRefreshError }"
        :disabled="!coverCanRefresh"
        :aria-label="coverRefreshLabel"
        :aria-busy="coverRefreshing"
        :title="coverRefreshLabel"
        @click="refreshCover"
    >
      <Loader2 v-if="coverRefreshing" class="h-3.5 w-3.5 motion-safe:animate-spin" />
      <RefreshCw v-else class="h-3.5 w-3.5" />
      <span>{{ coverRefreshLabel }}</span>
    </button>

    <!-- 窄布局保留镜像取景；桌面封面本身已延伸至底栏下方 -->
    <div v-if="isImmersive && isCompact" class="scene-extension" aria-hidden="true">
      <img
          v-for="(layer, index) in layers"
          :key="`ext-${layer.id}`"
          :src="layer.src"
          alt=""
          class="scene-extension-layer"
          :class="{ 'is-active': layer.active }"
          :style="{ zIndex: index }"
      />
    </div>
  </div>
</template>

<script setup>
import { computed, inject, nextTick, onMounted, onUnmounted, ref, watch } from 'vue';
import { useElementSize, useWindowSize } from '@vueuse/core';
import { usePlayerStore } from '../stores/player';
import { useUserStore } from '../stores/user';
import { useSettingsStore } from '../stores/settings';
import { buildLyricLines } from '../utils/parser';
import { createImmersiveScene, standardRoomScene, contrastRatio, mixRgb } from '../utils/scenePalette';
import { composeCoverScene, coverBlendMask, coverShadeGradient } from '../utils/coverComposition';
import { roomCoverKey } from '../composables/useRoomCover';
import { useSceneTransition } from '../composables/useSceneTransition';
import { ImageOff, Loader2, Radio, RefreshCw } from 'lucide-vue-next';

import MemberAvatar from './MemberAvatar.vue';

const player = usePlayerStore();
const userStore = useUserStore();
const settings = useSettingsStore();
const { width: viewportWidth, height: viewportHeight } = useWindowSize();

// === 布局：基于中央容器实测宽高（而不是固定 56%W） ===
const consoleRef = ref(null);
const { width: consoleWidth, height: consoleHeight } = useElementSize(consoleRef);
const isImmersive = computed(() => settings.isImmersive);
const stageWidth = computed(() => consoleWidth.value || viewportWidth.value || 1366);
const stageHeight = computed(() => consoleHeight.value || viewportHeight.value || 768);
const isCompact = computed(() => stageWidth.value < (isImmersive.value ? 760 : 680));
const barReserve = computed(() => (isImmersive.value ? 64 : 0));
const availableHeight = computed(() => Math.max(240, stageHeight.value - barReserve.value));

// 沉浸布局：metadata（右上标题）真实高度 + 当前行垂直位置 + 歌词窗口占比
const IMMERSIVE_LYRICS_CENTER = 0.60; // 当前行落在可用高约 60%（要求 58~62%）
const IMMERSIVE_LYRICS_RATIO = 0.61;  // 窗口约占可用高 58~64%
// 顶部约 100px 起标题（随窗口高度收敛），同时避开原生透明窗口控件顶部约 48px 区域
// 顶部固定 48px 留给原生透明窗口控件区（网页不实现 min/max/close）；
// 参考标题约 y106、下方 metadata 约 y150，随窗口高度收敛但始终在 48px 之下。
const immersiveMetaTop = computed(() => Math.round(clamp(stageHeight.value * 0.103, 78, 106)));
const metaRef = ref(null);
const { height: metaHeight } = useElementSize(metaRef);

const metadataTarget = ref(null);
defineExpose({ metadataTarget });
const showCaption = computed(() => !isImmersive.value && !isCompact.value && viewportWidth.value >= 768 && availableHeight.value >= 400 && !!player.nowPlaying);

const coverSize = computed(() => {
  if (isCompact.value) {
    return Math.round(clamp(Math.min(stageWidth.value * 0.56, availableHeight.value * 0.34), 120, 260));
  }
  if (!isImmersive.value) return Math.round(Math.min(availableHeight.value * (showCaption.value ? 0.65 : 0.72), stageWidth.value * 0.42, 480));
  // 桌面优先「贴左大封面铺满半边」：铺满实际可用高度，最多占容器宽 65%；
  // 不设 980 等硬上限，宽矮窗口仍由 object-contain 完整显示、不裁切。
  return Math.round(Math.min(isImmersive.value ? stageHeight.value : availableHeight.value, stageWidth.value * 0.65));
});
// 保持原歌词对齐轴；桌面沉浸封面新增底栏覆盖区时不推动文字列。
const textLeft = computed(() => Math.round(
  (isImmersive.value && !isCompact.value
    ? Math.min(availableHeight.value, stageWidth.value * 0.65)
    : coverSize.value) * 0.95
));
const coverFade = computed(() => Math.max(32, Math.round(coverSize.value * 0.28)));
const lyricsHeight = computed(() => {
  const available = availableHeight.value;
  if (isCompact.value) return Math.round(clamp(available * 0.3, 150, 260));
  if (showCaption.value) return Math.round(clamp(available * 0.65, 210, 510));
  if (!isImmersive.value) return Math.round(clamp(available * 0.42, 200, 420));

  // 沉浸：目标约可用高 61%，但先让位给 metadata 真实底边与底栏边界，
  // 避免窗口增高后压住右上标题；短窗口自动收缩而不是裁切歌词。
  const center = available * IMMERSIVE_LYRICS_CENTER;
  const titleBottom = immersiveMetaTop.value + (metaHeight.value || 0) + 16;
  const maxByTitle = Math.max(0, (center - titleBottom) * 2);
  const maxByBottom = Math.max(0, (available - 16 - center) * 2);
  const max = Math.max(180, Math.min(640, maxByTitle, maxByBottom));
  const min = Math.min(260, max);
  return Math.round(clamp(available * IMMERSIVE_LYRICS_RATIO, min, max));
});
const lyricsPad = computed(() => Math.round(lyricsHeight.value / 2));
const consoleStyle = computed(() => ({
  '--cover-size': `${coverSize.value}px`,
  '--text-left': `${textLeft.value}px`,
  '--cover-fade': `${coverFade.value}px`,
  '--lyrics-height': `${lyricsHeight.value}px`,
  '--lyrics-center': `${IMMERSIVE_LYRICS_CENTER * 100}%`,
  '--meta-top': `${immersiveMetaTop.value}px`,
  '--bar-reserve': `${barReserve.value}px`,
  '--cover-blend-mask': coverBlendMask(),
  '--cover-shade': coverShadeGradient(coverSize.value, stageWidth.value),
  '--cover-brightness': String(1 - (scene.value?.coverComposition?.dim ?? 0.1)),
  '--mp-browse-ink': browseInk.value
    ? `${browseInk.value.r} ${browseInk.value.g} ${browseInk.value.b}`
    : '242 245 244'
}));

function clamp(value, min, max) {
  return Math.min(max, Math.max(min, value));
}

// === 封面场景：加载/取色 + 交叉淡入 + 根变量 700ms 过渡 ===
const {
  scene: coverScene, src, status,
  refreshing: coverRefreshing, refreshError: coverRefreshError, canRefresh: coverCanRefresh,
  refresh: refreshCover, notifyDisplayFailure, hasCoverSource
} = inject(roomCoverKey);
// 普通模式单独调配半透明底色，沉浸与桌面歌词继续使用原始场景。
const scene = computed(() => !isImmersive.value ? standardRoomScene(coverScene.value, settings.resolvedTheme === 'dark')
  : isCompact.value ? createImmersiveScene(coverScene.value) : composeCoverScene(coverScene.value));
const { layers, reducedMotion, hasSettledLayer } = useSceneTransition({ scene, src, status });

// 手动浏览阅读色：亮柔背景用深灰墨色、暗背景用浅色；按画布左右两端（最差端）的
// 最小对比选择，只影响 isFollowing=false 的浏览状态，跟随恢复后自动失效。
const BROWSE_OPACITY = 0.88;
const BROWSE_DARK_INK = { r: 26, g: 32, b: 31 };
const BROWSE_LIGHT_INK = { r: 247, g: 249, b: 248 };
const browseInk = computed(() => {
  if (!isImmersive.value) return null;
  const base = scene.value;
  if (!base?.left || !base?.right) return null;
  const worstContrast = (ink) => Math.min(
    contrastRatio(mixRgb(base.left, ink, BROWSE_OPACITY), base.left),
    contrastRatio(mixRgb(base.right, ink, BROWSE_OPACITY), base.right)
  );
  return worstContrast(BROWSE_DARK_INK) >= worstContrast(BROWSE_LIGHT_INK)
    ? BROWSE_DARK_INK
    : BROWSE_LIGHT_INK;
});

const showPlaceholder = computed(() => !hasSettledLayer.value);
// 图标/文案只在「还没有任何图片层」时显示；淡入期间保留纯渐变底，避免字透在封面下
const showPlaceholderContent = computed(() => layers.value.length === 0);
const showLoading = computed(() => status.value === 'loading' && layers.value.length === 0);
const placeholderLabel = computed(() => {
  if (!player.nowPlaying) return '等待播放';
  if (status.value === 'failed') return '封面不可用';
  if (status.value === 'loading') return '封面载入中…';
  return '暂无封面';
});

// 手动刷新入口：有封面源（直链或同源代理）才可用；刷新中禁用防连点。
const coverRefreshLabel = computed(() => {
  if (coverRefreshing.value) return '刷新中…';
  if (status.value === 'failed') return '重试封面';
  if (coverRefreshError.value) return '刷新失败，重试';
  return '刷新封面';
});

/**
 * 展示层 <img> 失败：只处理当前目标层。预 decode 成功后 DOM 再次失败时，
 * 交给 useCoverPalette 做一次有界恢复；淡出/过期旧层失败直接忽略。
 */
function onCoverLayerError(layer) {
  const target = layers.value.length ? layers.value[layers.value.length - 1] : null;
  if (!target || !layer || layer.id !== target.id) return;
  notifyDisplayFailure(layer.src);
}

// === 业务文字：始终对应当前歌曲 ===
const trackTitle = computed(() => player.nowPlaying?.music?.name || (isImmersive.value ? '等待播放' : '等待点歌开场…'));
const trackArtists = computed(() => {
  const artists = player.nowPlaying?.music?.artists;
  return Array.isArray(artists) && artists.length > 0 ? artists.join(' / ') : '—';
});
// 沉浸歌曲信息：只用服务端已有 metadata；album 目前真实数据可能缺失，缺失就整段省略。
const PLATFORM_LABELS = Object.freeze({
  netease: '网易云音乐',
  bilibili: '哔哩哔哩'
});
const trackAlbum = computed(() => {
  const album = player.nowPlaying?.music?.album;
  return typeof album === 'string' ? album.trim() : '';
});
const trackSourceLabel = computed(() => {
  const platform = player.nowPlaying?.music?.platform;
  return typeof platform === 'string' ? (PLATFORM_LABELS[platform] || '') : '';
});
const immersiveMetaLine = computed(() => {
  const parts = [];
  if (trackAlbum.value) parts.push(`专辑: ${trackAlbum.value}`);
  const artists = player.nowPlaying?.music?.artists;
  if (Array.isArray(artists) && artists.length > 0) parts.push(`歌手: ${artists.join(' / ')}`);
  if (trackSourceLabel.value) parts.push(`来源: ${trackSourceLabel.value}`);
  return parts.join(' · ');
});
const automaticRequest = computed(() => {
  const info = player.nowPlaying;
  if (info?.enqueuedById === '__FM__') return info.enqueuedByName === '私人DJ' ? '私人 DJ 漫游' : '私人电台推荐';
  if (info?.enqueuedById === 'ADMIN') return '房间电台推荐';
  return '';
});
const requesterName = computed(() => {
  const info = player.nowPlaying;
  if (automaticRequest.value || (!info?.enqueuedById && !info?.enqueuedByName)) return '';
  if (!info.enqueuedById) return info.enqueuedByName;
  return userStore.resolveName(info.enqueuedById, info.enqueuedByName || '听友');
});
const requesterDisplay = computed(() => automaticRequest.value || (requesterName.value ? `${requesterName.value} 点的` : ''));
const playbackMode = computed(() => {
  if (player.isShuffle) return player.isFairShuffle ? '公平轮播中' : '随机播放';
  return player.isRepeatOne ? '单曲循环' : '顺序播放';
});

// === 歌词：普通布局 20px 原文 / 24px 当前 / 15px 译文；
// 沉浸布局双语同字号同字重，只靠不透明度突出，手动浏览保底可读 ===
const lyricsScrollRef = ref(null);
const activeIndex = ref(-1);
const isFollowing = ref(true);
let followTimer = null;

const lines = computed(() => buildLyricLines(player.lyricText, player.translatedLyricText));
const lyricView = computed(() => {
  if (player.lyricStatus === 'loading') return 'loading';
  if (player.lyricStatus === 'error') return 'error';
  if (player.lyricStatus === 'instrumental') return 'instrumental';
  if (!player.nowPlaying) return 'idle';
  if (lines.value.length === 0) return 'empty';
  return 'ready';
});

const lineEls = [];
function setLineRef(el, index) {
  if (el) lineEls[index] = el;
  else delete lineEls[index];
}

function updateActiveLine() {
  const list = lines.value;
  if (!player.nowPlaying || list.length === 0) {
    activeIndex.value = -1;
    return;
  }
  const time = player.getDisplayProgress();
  let index = -1;
  for (let i = 0; i < list.length; i += 1) {
    if (time >= list[i].time) index = i;
    else break;
  }
  if (index !== activeIndex.value) activeIndex.value = index;
}

const scrollToActive = (smooth = true) => {
  const container = lyricsScrollRef.value;
  const el = lineEls[activeIndex.value];
  if (!container || !el) return;
  const top = el.offsetTop - container.clientHeight / 2 + el.offsetHeight / 2;
  container.scrollTo({
    top: Math.max(0, top),
    behavior: smooth && !reducedMotion.value ? 'smooth' : 'auto'
  });
};

function pauseFollow() {
  if (lines.value.length === 0) return;
  isFollowing.value = false;
  clearTimeout(followTimer);
  followTimer = setTimeout(() => {
    isFollowing.value = true;
    scrollToActive(true);
  }, 5000);
}

function resumeFollow() {
  clearTimeout(followTimer);
  isFollowing.value = true;
  scrollToActive(true);
}

/**
 * 普通布局：沿用 57de887 的距离分档（20px 原文 / 24px 当前 / 15px 译文）。
 * 沉浸布局（含窄容器）：当前组只靠不透明度突出（1 vs 0.42~0.55），
 * 字号/字重/颜色完全一致；远近只做连续小幅递减，上下消失交给
 * scroll viewport 的连续 mask，不再按距离突然分档。
 * 手动浏览（isFollowing=false）时非当前组统一回到 0.55，保证中部各行可读。
 */
function lineStyle(index) {
  if (isImmersive.value) {
    if (activeIndex.value < 0) return { opacity: 0.55 };
    const distance = Math.abs(index - activeIndex.value);
    if (distance === 0) return { opacity: 1 };
    if (!isFollowing.value) return { opacity: 0.88 };
    const opacity = clamp(0.55 - (distance - 1) * 0.045, 0.42, 0.55);
    return { opacity };
  }

  if (activeIndex.value < 0) return { opacity: 0.78 };
  const distance = Math.abs(index - activeIndex.value);
  let opacity;
  if (distance === 0) opacity = 1;
  else if (distance === 1) opacity = 0.78;
  else if (distance === 2) opacity = 0.55;
  else if (distance === 3) opacity = 0.38;
  else opacity = 0.22;
  if (!isFollowing.value) opacity = Math.max(opacity, 0.55);
  return { opacity };
}

watch(activeIndex, async (index) => {
  if (index < 0 || !isFollowing.value) return;
  await nextTick();
  scrollToActive(true);
});

watch(lines, async () => {
  await nextTick();
  updateActiveLine();
  if (isFollowing.value) scrollToActive(false);
});

watch(lyricsHeight, async () => {
  await nextTick();
  if (isFollowing.value) scrollToActive(false);
});

// === 生命周期 ===
let tickTimer = null;

onMounted(() => {
  updateActiveLine();
  // 歌词行号推进：暂停时也按服务器锚点显示，避免暂停后歌词停在不存在的行
  tickTimer = setInterval(updateActiveLine, 100);
  nextTick(() => {
    updateActiveLine();
    scrollToActive(false);
  });
});

onUnmounted(() => {
  clearInterval(tickTimer);
  clearTimeout(followTimer);
  // 根变量 / RAF / media 监听由 useSceneTransition 在 scope dispose 时清理
});
</script>

<style scoped>
/* ===== 舞台底色 ===== */
.console-stage {
  background-color: rgb(var(--mp-bg));
}

/* 沉浸：同一灰青/灰绿色相从中段柔亮连续过渡到远右略深，不再有左/右两块拼接线 */
.console-stage.is-immersive {
  background-color: rgb(var(--mp-scene-right, var(--mp-bg)));
  background-image: linear-gradient(
    90deg,
    rgb(var(--mp-scene-left, var(--mp-bg))) 0%,
    rgb(var(--mp-scene-left, var(--mp-bg))) 32%,
    rgb(var(--mp-scene-right, var(--mp-bg))) 100%
  );
}

/* 沉浸画布的文字 token 局部覆写：不改全局个人主题，设置/抽屉不受影响 */
.console-stage.is-immersive {
  --mp-title: var(--mp-scene-title);
  --mp-content: var(--mp-scene-title);
  --mp-muted: var(--mp-scene-muted);
  --mp-muted-strong: var(--mp-scene-muted);
  --mp-subtle: var(--mp-scene-muted);
}

/* ===== 桌面布局：封面贴左，歌词起点由实测 coverSize 决定 ===== */
.console-hero {
  position: absolute;
  left: 0;
  top: calc((100% - var(--bar-reserve, 0px)) / 2);
  transform: translateY(-50%);
  width: var(--cover-size, 608px);
  height: var(--cover-size, 608px);
}

.console-right {
  position: absolute;
  left: var(--text-left, 56%);
  right: 0;
  top: 0;
  bottom: var(--bar-reserve, 0px);
  display: flex;
  flex-direction: column;
  justify-content: center;
  padding-right: 24px;
  min-width: 0;
}

.console-right-inner {
  width: 100%;
  max-width: 780px;
  min-height: 0;
}

/* 普通/compact：metadata 与歌词面板不产生额外盒，保持 98a3ef7 原排版 */
.console-meta,
.console-lyrics-panel {
  display: contents;
}

/* 仅沉浸：标题固定在右上，歌词独立落位在中下区，同一左对齐轴 */
.console-stage.is-immersive:not(.is-compact) .console-right {
  justify-content: flex-start;
  z-index: 2;
}
.console-stage.is-immersive:not(.is-compact) .console-right-inner {
  position: relative;
  height: 100%;
}
.console-stage.is-immersive:not(.is-compact) .console-meta {
  display: block;
  position: absolute;
  left: 0;
  right: 0;
  top: var(--meta-top, 96px);
}
.console-stage.is-immersive:not(.is-compact) .console-meta > div {
  padding-left: 0;
  padding-right: 0;
}
/* 沉浸信息区：移除 REQ/播放状态噪点，标题 26px 中等字重，下方一行轻量 metadata */
.console-stage.is-immersive .console-meta-flags {
  display: none;
}
.console-stage.is-immersive .console-meta-artists {
  display: none;
}
.console-stage.is-immersive .console-meta-track {
  margin-bottom: 0;
  padding-left: 0;
  padding-right: 0;
}
.console-stage.is-immersive .console-track-title {
  font-size: 26px;
  font-weight: 500;
  line-height: 1.3;
}
.console-stage.is-immersive.is-compact .console-track-title {
  font-size: 22px;
}
.console-meta-line {
  display: none;
}
.console-stage.is-immersive .console-meta-line {
  display: block;
  margin-top: 10px;
  font-size: 13px;
  font-weight: 400;
  line-height: 1.4;
  color: rgb(var(--mp-scene-title) / 0.75);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.console-stage.is-immersive:not(.is-compact) .console-lyrics-panel {
  display: block;
  position: absolute;
  left: 0;
  right: 0;
  top: var(--lyrics-center, 60%);
  height: var(--lyrics-height);
  transform: translateY(-50%);
}
.console-stage.is-immersive:not(.is-compact) .lyrics-resume {
  position: absolute;
  left: 0;
  right: 0;
  bottom: calc(100% + 8px);
  margin: 0;
  padding: 0;
}
.console-stage.is-immersive:not(.is-compact) .lyric-line {
  padding-left: 0;
  border-left-width: 0;
}

/* 仅沉浸：歌词列在右侧可用空间水平居中，并按实际列宽收敛字号 */
.console-stage.is-immersive:not(.is-compact) .console-right-inner {
  width: calc(100% - clamp(32px, 4vw, 80px));
  max-width: 780px;
  margin-inline: auto;
  container-type: inline-size;
}

/* 封面单层羽化：右缘约 28% 宽渐隐（+极轻上下羽化），不做全画布 fusion */
.scene-stack {
  -webkit-mask-image:
    linear-gradient(to right, #000 0%, #000 calc(100% - var(--cover-fade, 72px)), transparent 100%),
    linear-gradient(to bottom, transparent 0%, #000 2%, #000 98%, transparent 100%);
  -webkit-mask-composite: source-in;
  mask-image:
    linear-gradient(to right, #000 0%, #000 calc(100% - var(--cover-fade, 72px)), transparent 100%),
    linear-gradient(to bottom, transparent 0%, #000 2%, #000 98%, transparent 100%);
  mask-composite: intersect;
}

/* Cover and regional color share one mask and one shade, without a second texture. */
.console-stage.is-immersive:not(.is-compact) {
  background-color: rgb(var(--mp-scene-left, var(--mp-bg)));
  background-image: none;
}
.console-stage.is-immersive:not(.is-compact) .scene-stack {
  -webkit-mask-image: var(--cover-blend-mask);
  mask-image: var(--cover-blend-mask);
  -webkit-mask-composite: source-over;
  mask-composite: add;
}
.console-stage.is-immersive:not(.is-compact) .console-hero {
  z-index: 0;
  top: 0;
  left: 0;
  transform: none;
}
.scene-cover-shade {
  position: absolute;
  inset: 0;
  z-index: 1;
  pointer-events: none;
  background-image: var(--cover-shade);
}
.console-stage.is-immersive:not(.is-compact) .scene-layer {
  filter: brightness(var(--cover-brightness, 0.9));
  transition: opacity 700ms ease, filter 700ms ease;
}

.scene-layer {
  opacity: 0;
  transition: opacity 700ms ease;
  will-change: opacity;
  /* 只压图片亮度（保留色相），减少白底刺眼；不做全屏灰蒙层 */
  filter: brightness(0.9);
}
.scene-layer.is-active {
  opacity: 1;
}

.scene-placeholder {
  background:
    radial-gradient(120% 120% at 28% 18%, rgb(var(--mp-scene-right, var(--mp-bg)) / 0.32), transparent 62%),
    linear-gradient(135deg, rgb(16 18 22), rgb(32 35 41));
  color: rgb(var(--mp-scene-muted, var(--mp-muted)));
}
.console-stage:not(.is-immersive) .scene-placeholder {
  background: rgb(var(--mp-surface-3));
  color: rgb(var(--mp-subtle));
}

/* ===== 封面刷新入口：固定在舞台可见区（沉浸底栏上方），不随封面方块越界 ===== */
.cover-refresh {
  position: absolute;
  left: 12px;
  bottom: calc(var(--bar-reserve, 0px) + 12px);
  z-index: 5;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  max-width: calc(100% - 20px);
  padding: 5px 10px;
  border-radius: 999px;
  border: 1px solid rgb(255 255 255 / 0.16);
  background: rgb(12 15 18 / 0.5);
  color: rgb(240 244 246 / 0.92);
  font-size: 11px;
  line-height: 1.1;
  letter-spacing: 0.02em;
  white-space: nowrap;
  backdrop-filter: blur(6px);
  opacity: 0.72;
  transition: opacity 160ms ease, background-color 160ms ease;
}
.cover-refresh:hover,
.cover-refresh:focus-visible {
  opacity: 1;
  background: rgb(12 15 18 / 0.72);
}
.cover-refresh:focus-visible {
  outline: 2px solid rgb(255 255 255 / 0.6);
  outline-offset: 2px;
}
.cover-refresh:disabled {
  opacity: 0.4;
  cursor: default;
}
.cover-refresh > span {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
}
.cover-refresh.is-error {
  border-color: rgb(255 255 255 / 0.3);
  background: rgb(60 24 24 / 0.62);
}

.cover-retry {
  padding: 6px 14px;
  border-radius: 999px;
  border: 1px solid rgb(255 255 255 / 0.24);
  background: rgb(12 15 18 / 0.5);
  color: rgb(240 244 246 / 0.94);
  font-size: 12px;
  line-height: 1.1;
  transition: background-color 160ms ease, opacity 160ms ease;
}
.cover-retry:hover,
.cover-retry:focus-visible {
  background: rgb(12 15 18 / 0.72);
}
.cover-retry:focus-visible {
  outline: 2px solid rgb(255 255 255 / 0.6);
  outline-offset: 2px;
}
.cover-retry:disabled {
  opacity: 0.5;
  cursor: default;
}

/* ===== 歌词聚焦区 ===== */
.lyrics-scroll {
  height: var(--lyrics-height, 320px);
  flex: 0 0 auto;
  -webkit-mask-image: linear-gradient(to bottom, transparent 0, #000 7%, #000 93%, transparent 100%);
  mask-image: linear-gradient(to bottom, transparent 0, #000 7%, #000 93%, transparent 100%);
}
.lyrics-scroll::-webkit-scrollbar {
  width: 4px;
}

.lyric-line {
  transition: opacity 220ms ease, border-color 200ms ease;
}

.lyric-original {
  color: rgb(var(--mp-content));
  transition: color 200ms ease, font-size 180ms ease;
  text-wrap: pretty;
}
.lyric-line.is-active .lyric-original {
  color: rgb(var(--mp-title));
  font-size: 24px;
  font-weight: 500;
}
.console-stage.is-compact .lyric-line.is-active .lyric-original {
  font-size: 22px;
}

.lyric-translation {
  color: rgb(var(--mp-muted));
  transition: color 200ms ease;
}

/* 仅沉浸（非 compact）：原文与译文（任何语言）完全同字号/同字重/同颜色规则，
   不再显示更小的译文；当前组只靠不透明度突出，不放大、不加粗、不换色、无橙线/阴影。
   普通布局保持 98a3ef7 基线（20px 原文 / 24px 当前 / 15px 译文）。 */
.console-stage.is-immersive:not(.is-compact) .lyric-line {
  padding-top: 3px;
  padding-bottom: 3px;
  transition: opacity 260ms cubic-bezier(0.4, 0, 0.2, 1);
}
.console-stage.is-immersive:not(.is-compact) .lyric-original,
.console-stage.is-immersive:not(.is-compact) .lyric-translation {
  font-size: clamp(22px, 1.6vw, 24px);
  font-weight: 400;
  line-height: 1.32;
  color: rgb(var(--mp-content));
  overflow-wrap: anywhere;
  text-shadow: none;
  transition: opacity 260ms cubic-bezier(0.4, 0, 0.2, 1);
}
.console-stage.is-immersive:not(.is-compact) .lyric-translation {
  margin-top: 2px;
}
.console-stage.is-immersive:not(.is-compact) .lyric-line.is-active .lyric-original {
  font-size: clamp(22px, 1.6vw, 24px);
  font-weight: 400;
  color: rgb(var(--mp-content));
  text-shadow: none;
}

/* 沉浸窄容器（含手机/带侧栏）：同样双语同字号/同字重/同颜色，
   当前组只以不透明度突出；普通 compact 布局保持原位置/字号/配色。 */
.console-stage.is-immersive.is-compact .lyric-line {
  padding-top: 4px;
  padding-bottom: 4px;
  padding-left: 0;
  border-left-width: 0;
  transition: opacity 260ms cubic-bezier(0.4, 0, 0.2, 1);
}
.console-stage.is-immersive.is-compact .lyric-original,
.console-stage.is-immersive.is-compact .lyric-translation {
  font-size: clamp(20px, 5.2vw, 22px);
  font-weight: 400;
  line-height: 1.35;
  color: rgb(var(--mp-content));
  overflow-wrap: anywhere;
  text-shadow: none;
  transition: opacity 260ms cubic-bezier(0.4, 0, 0.2, 1);
}
.console-stage.is-immersive.is-compact .lyric-translation {
  margin-top: 2px;
}
.console-stage.is-immersive.is-compact .lyric-line.is-active .lyric-original {
  font-size: clamp(20px, 5.2vw, 22px);
  font-weight: 400;
  color: rgb(var(--mp-content));
  text-shadow: none;
}

/* 沉浸窄歌词列仍保持 22~24px；长句自然换行，不缩回小译文 */
@container (max-width: 420px) {
  .console-stage.is-immersive:not(.is-compact) .lyric-original,
  .console-stage.is-immersive:not(.is-compact) .lyric-translation,
  .console-stage.is-immersive:not(.is-compact) .lyric-line.is-active .lyric-original {
    font-size: clamp(22px, 7cqi, 24px);
  }
}

/* 手动浏览阅读色：只切换原文/译文颜色（同字号 400 不变），当前 1、其余约 0.88；
   亮柔背景自动改用深灰墨色、暗背景保留浅色；恢复跟随或 5 秒自动跟随即移除。 */
.console-stage.is-immersive.is-browsing .lyric-line .lyric-original,
.console-stage.is-immersive.is-browsing .lyric-line .lyric-translation {
  color: rgb(var(--mp-browse-ink));
}

/* 沉浸：更长的连续 viewport mask，上下自然消失；滚动条视觉隐藏，
   滚轮/5s 跟随/回到当前行行为不变 */
.console-stage.is-immersive:not(.is-compact) .lyrics-scroll {
  -webkit-mask-image: linear-gradient(to bottom, transparent 0, #000 16%, #000 84%, transparent 100%);
  mask-image: linear-gradient(to bottom, transparent 0, #000 16%, #000 84%, transparent 100%);
  scrollbar-width: none;
  -ms-overflow-style: none;
}
.console-stage.is-immersive:not(.is-compact) .lyrics-scroll::-webkit-scrollbar {
  width: 0;
  height: 0;
  display: none;
}

.scene-badge {
  border-color: rgb(var(--mp-line));
}
.console-stage.is-immersive .scene-badge {
  border-color: rgb(var(--mp-scene-title) / 0.18);
}

/* ===== 窄容器（手机/带侧栏的窄桌面）：封面在上、歌词在下 ===== */
.console-stage.is-compact .console-content {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 18px;
  padding: 16px;
  padding-bottom: calc(16px + var(--bar-reserve, 0px));
}
.console-stage.is-compact .console-hero {
  position: relative;
  left: auto;
  top: auto;
  transform: none;
  flex: 0 0 auto;
}
.console-stage.is-compact .console-right {
  position: relative;
  left: auto;
  right: auto;
  top: auto;
  bottom: auto;
  width: 100%;
  padding-right: 0;
  flex: 0 1 auto;
  min-height: 0;
}
.console-stage.is-compact .console-right-inner {
  max-width: 100%;
}
.console-stage.is-compact.is-immersive {
  background-image: linear-gradient(
    180deg,
    rgb(var(--mp-scene-left, var(--mp-bg))) 0%,
    rgb(var(--mp-scene-right, var(--mp-bg))) 58%,
    rgb(var(--mp-scene-right, var(--mp-bg))) 100%
  );
}

/* 沉浸底栏取景：复用同源已解码封面层向下延展，只作装饰，不参与布局 */
.scene-extension {
  position: absolute;
  left: 0;
  bottom: 0;
  width: var(--cover-size, 608px);
  height: var(--bar-reserve, 64px);
  overflow: hidden;
  pointer-events: none;
  z-index: 1;
  -webkit-mask-image: linear-gradient(to right, #000 0%, #000 calc(100% - var(--cover-fade, 72px)), transparent 100%);
  mask-image: linear-gradient(to right, #000 0%, #000 calc(100% - var(--cover-fade, 72px)), transparent 100%);
}
.scene-extension-layer {
  position: absolute;
  left: 0;
  /* 先放在容器下方，再以顶边为轴垂直翻转：
     原图底缘映射到延展容器 y=0，可见的 0..barReserve 即为底缘镜像，
     不会再把整图翻到容器上方负坐标区域。 */
  top: var(--cover-size, 608px);
  width: var(--cover-size, 608px);
  height: var(--cover-size, 608px);
  object-fit: contain;
  object-position: bottom center;
  transform: scaleY(-1);
  transform-origin: top center;
  opacity: 0;
  transition: opacity 700ms ease;
  filter: brightness(0.9);
}
.scene-extension-layer.is-active {
  opacity: 1;
}

/* 减少动态：图片/颜色/滚动全部立即切换 */
@media (prefers-reduced-motion: reduce) {
  .scene-layer,
  .lyric-line,
  .lyric-original,
  .lyric-translation {
    transition: none !important;
  }
  .scene-extension-layer {
    transition: none !important;
  }
}
/* 普通播放舞台：专辑方形与歌词居中对读，不使用沉浸封面的羽化。 */
.console-stage:not(.is-immersive) { background: transparent; }
.cover-caption {
  position: absolute;
  left: 4vw;
  width: var(--cover-size);
  top: calc(50% + var(--cover-size) / 2 - 22px);
}
.console-stage:has(.cover-caption) .console-hero { top: calc(50% - 38px); }
.console-stage:has(.cover-caption) .lyric-line.is-active .lyric-original {
  font-size: clamp(23px, 2.15vw, 34px);
  font-weight: 700;
}
.console-stage:has(.cover-caption) .lyric-line.is-active .lyric-translation { color: rgb(var(--mp-accent-ink)); }
.console-stage:has(.cover-caption) .console-meta-flags > span:not(:last-child) { background: transparent; padding-inline: 0; color: rgb(var(--mp-muted)); }
.console-stage:not(.is-immersive) .scene-stack {
  mask-image: none;
  -webkit-mask-image: none;
}
.console-stage:not(.is-immersive) .console-hero {
  border-radius: 16px;
  overflow: hidden;
  background: rgb(var(--mp-surface-3));
  box-shadow: 0 16px 38px rgb(var(--mp-scrim) / 0.21);
}
.console-stage:not(.is-immersive) .scene-placeholder {
  color: rgb(var(--mp-muted));
}
.console-stage:not(.is-immersive) .scene-layer { filter: none; }
@media (hover:hover) {
  .console-stage:has(.cover-caption) .cover-refresh:not(.is-error) {
    left: calc(4vw + 12px);
    bottom: calc(50% - var(--cover-size) / 2 + 50px);
    opacity: 0;
  }
  .console-stage:has(.cover-caption):has(.console-hero:hover) .cover-refresh:not(.is-error),
  .console-stage:has(.cover-caption) .cover-refresh:not(.is-error):is(:hover,:focus-visible) { opacity: 1; }
}
.console-stage:not(.is-immersive) .cover-refresh,
.console-stage:not(.is-immersive) .cover-retry {
  border-color: rgb(var(--mp-line));
  background: rgb(var(--mp-surface) / 0.9);
  color: rgb(var(--mp-muted));
}
.console-stage:not(.is-immersive) .cover-refresh:focus-visible,
.console-stage:not(.is-immersive) .cover-retry:focus-visible {
  outline-color: rgb(var(--mp-accent-ink));
}
.console-stage:not(.is-immersive):not(.is-compact) .console-hero {
  left: 4vw;
}
.console-stage:not(.is-immersive):not(.is-compact) .console-right {
  left: calc(var(--cover-size) + 8vw);
  padding-right: clamp(24px, 4vw, 64px);
}
.console-stage:not(.is-immersive) .console-track-title {
  font-size: clamp(22px, 2.25vw, 34px);
  letter-spacing: -0.025em;
}
.console-stage:not(.is-immersive) .console-meta-artists { font-size: 14px; }
.console-stage:not(.is-immersive).is-compact .console-content {
  justify-content: safe center;
  overflow-y: auto;
  padding-bottom: 42px;
}
</style>
