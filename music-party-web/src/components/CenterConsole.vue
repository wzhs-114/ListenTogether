<template>
  <div ref="consoleRef" class="console-stage relative w-full h-full overflow-hidden" :style="consoleVars">
    <!-- ===== 氛围背景层：手机保留旧叠层；桌面以封面取色统一底色为主 ===== -->
    <div class="absolute inset-0 pointer-events-none" aria-hidden="true">
      <img
          v-if="backgroundCoverUrl"
          :src="backgroundCoverUrl"
          alt=""
          draggable="false"
          class="absolute inset-0 w-full h-full object-cover scale-125 blur-[72px] saturate-[0.85] console-bg-image"
      />
      <div class="absolute inset-0 console-ambient md:hidden" :class="{ 'console-ambient--fallback': !palette }"></div>
      <div class="absolute inset-0 console-scrim md:hidden"></div>
    </div>

    <!-- ===== 内容层：大封面贴左融合画布 + 右侧标题/歌词 ===== -->
    <div class="relative h-full w-full flex flex-col items-center justify-center gap-6 px-4 py-4 md:block md:p-0">

      <!-- 桌面左侧大视觉层：尺寸 min(中央实际高度, 中央宽约65%)，右缘渐隐融入同一底色 -->
      <div class="console-hero">
        <div
            id="tutorial-like"
            class="group relative h-full w-full select-none overflow-hidden"
            :class="canLike ? 'cursor-pointer' : 'cursor-default'"
            @mouseenter="!isMobile && (isHovering = true)"
            @mouseleave="!isMobile && (isHovering = false)"
            @click="handleCoverClick"
        >
          <!-- 主封面：完整方图，object-contain，不做灰度化、不裁剪主体 -->
          <CoverImage
              :src="coverUrl"
              :fallback-src="proxyCoverUrl"
              fit="contain"
              :scanline="false"
              class="absolute inset-0 h-full w-full !bg-transparent"
              @resolved="onCoverResolved"
              @failed="onCoverFailed"
          />

          <!-- 加载态 -->
          <div
              v-if="player.isLoading"
              class="absolute inset-0 z-20 flex flex-col items-center justify-center gap-3 bg-scrim/45 text-on-deep backdrop-blur-sm"
          >
            <Loader2 class="w-6 h-6 animate-spin" />
            <span class="font-mono text-[10px] tracking-[0.22em]">载入中</span>
          </div>

          <!-- 点赞交互层（保留原点赞能力） -->
          <Transition
              enter-active-class="transition duration-200 ease-out"
              enter-from-class="opacity-0"
              enter-to-class="opacity-100"
              leave-active-class="transition duration-200 ease-in"
              leave-from-class="opacity-100"
              leave-to-class="opacity-0"
          >
            <div
                v-if="showLikeOverlay"
                class="absolute inset-0 z-10 flex items-center justify-center bg-scrim/40 backdrop-blur-[2px]"
            >
              <div class="flex flex-col items-center gap-2 text-on-deep">
                <Heart class="w-11 h-11" :class="isBursting ? 'fill-accent text-accent' : 'text-white/85'" />
                <span class="font-mono text-[10px] tracking-[0.22em]">
                  {{ isBursting ? '已点赞' : (mobileLikePending ? '再次点击确认' : '点赞') }}
                </span>
              </div>
            </div>
          </Transition>

          <!-- 已点赞角标：放在封面左侧不透明区域 -->
          <div
              v-if="hasLiked && !isBursting"
              class="absolute left-3 top-3 z-20 flex h-8 w-8 items-center justify-center rounded-full bg-scrim/45 backdrop-blur"
          >
            <Heart class="w-4 h-4 fill-accent text-accent" />
          </div>

          <!-- 点赞涟漪 -->
          <span v-if="isBursting" class="pointer-events-none absolute inset-0 z-20 border-2 border-accent/80 like-burst"></span>
        </div>
      </div>

      <!-- 封面右缘与页面底色的融合层（避免硬卡片边界） -->
      <div class="console-fusion pointer-events-none absolute inset-0 hidden md:block" aria-hidden="true"></div>

      <!-- ===== 右侧文字层：桌面从中央宽约56%起，约40%宽叠在融合渐变上 ===== -->
      <div class="console-right">
        <div class="console-right-inner">
          <!-- REQ / 播放状态元信息移到右侧，弱化为小号辅助信息 -->
          <div class="mb-2 flex flex-wrap items-center gap-x-2 gap-y-1 font-mono text-[9px] uppercase tracking-[0.14em] text-subtle/80">
            <span v-if="requesterLabel" class="truncate">{{ requesterLabel }}</span>
            <span v-if="requesterLabel" class="text-subtle/40">·</span>
            <span class="flex items-center gap-1">
              <Pause v-if="player.isPaused" class="w-2.5 h-2.5" />
              <Play v-else class="w-2.5 h-2.5" />
              {{ player.isPaused ? '已暂停' : '播放中' }}
            </span>
          </div>

          <!-- 当前曲目：歌名/艺人放在歌词上方（长标题换行，不挤垮布局） -->
          <div class="mb-3 px-1">
            <h2 class="line-clamp-2 break-words text-[20px] font-semibold leading-tight text-title md:text-[26px]">{{ trackTitle }}</h2>
            <p class="mt-1 truncate text-[12px] text-muted/80 md:text-[13px]">{{ trackArtists }}</p>
          </div>

          <div class="mb-2 flex items-center justify-between gap-3 px-1 md:mb-3">
            <div class="flex items-center gap-2">
              <span class="font-mono text-[10px] md:text-[11px] uppercase tracking-[0.22em] text-subtle">歌词 / LYRICS</span>
              <span
                  v-if="settings.showTranslation && hasTranslation"
                  class="rounded-full border border-line px-1.5 py-0.5 font-mono text-[10px] text-muted"
              >双语</span>
            </div>
            <button
                v-if="!isFollowing && lines.length > 0"
                class="font-mono text-[10px] md:text-[11px] text-accent transition-colors hover:text-accent-hover"
                @click="resumeFollow"
            >
              回到当前行
            </button>
          </div>

          <div
              ref="lyricsScrollRef"
              class="lyrics-scroll relative max-h-[30vh] flex-1 min-h-0 overflow-y-auto pr-2 md:max-h-none"
              @wheel.passive="pauseFollow"
              @touchmove.passive="pauseFollow"
              @pointerdown="pauseFollow"
          >
            <div v-if="lyricView === 'loading'" class="flex h-full min-h-[80px] items-center">
              <span class="font-mono text-[11px] tracking-[0.18em] text-subtle">歌词加载中…</span>
            </div>
            <div v-else-if="lyricView === 'error'" class="flex h-full min-h-[80px] items-center">
              <span class="font-mono text-[11px] tracking-[0.18em] text-subtle">歌词加载失败</span>
            </div>
            <div v-else-if="lyricView === 'instrumental'" class="flex h-full min-h-[80px] items-center">
              <span class="font-mono text-[11px] tracking-[0.18em] text-subtle">纯音乐，请欣赏</span>
            </div>
            <div v-else-if="lyricView === 'empty'" class="flex h-full min-h-[80px] items-center">
              <span class="font-mono text-[11px] tracking-[0.18em] text-subtle">暂无歌词</span>
            </div>
            <div v-else-if="lyricView === 'idle'" class="flex h-full min-h-[80px] items-center">
              <span class="font-mono text-[11px] tracking-[0.18em] text-subtle">等待播放…</span>
            </div>

            <ul v-else class="py-2">
              <li
                  v-for="(line, i) in lines"
                  :key="`${line.time}-${i}`"
                  :ref="el => setLineRef(el, i)"
                  class="lyric-line border-l-2 py-1.5 pl-3.5 transition-colors duration-300 md:pl-5"
                  :class="i === activeIndex ? 'is-active border-accent/70' : 'border-transparent'"
              >
                <p
                    class="lyric-original text-[17px] leading-[1.6] transition-colors duration-300 md:text-[20px]"
                    :class="i === activeIndex ? 'font-medium text-title' : 'text-content/70'"
                >{{ line.text }}</p>
                <p
                    v-if="settings.showTranslation && line.translation"
                    class="mt-1 text-[12px] leading-[1.5] transition-colors duration-300 md:text-[15px]"
                    :class="i === activeIndex ? 'text-content/80' : 'text-muted/85'"
                >{{ line.translation }}</p>
              </li>
            </ul>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, watch, nextTick, onMounted, onUnmounted } from 'vue';
import { useWindowSize, useElementSize } from '@vueuse/core';
import { usePlayerStore } from '../stores/player';
import { useUserStore } from '../stores/user';
import { useSettingsStore } from '../stores/settings';
import { buildLyricLines } from '../utils/parser';
import { getCoverProxyUrl } from '../utils/cover';
import { useLikedSongs } from '../composables/useLikedSongs';
import { useCoverPalette } from '../composables/useCoverPalette';
import CoverImage from './CoverImage.vue';
import { Heart, Loader2, Pause, Play } from 'lucide-vue-next';

const player = usePlayerStore();
const userStore = useUserStore();
const settings = useSettingsStore();
const { addLikedSong } = useLikedSongs();
const { width } = useWindowSize();
const isMobile = computed(() => width.value < 768);

// === 大封面尺寸：min(中央实际高度, 中央宽约65%)，按容器实测值自适应 ===
const consoleRef = ref(null);
const { width: consoleWidth, height: consoleHeight } = useElementSize(consoleRef);

const coverSize = computed(() => {
  if (!consoleWidth.value || !consoleHeight.value) return 608;
  // 1366×768 下约 616px；不设 360/400 小上限
  return Math.round(Math.max(240, Math.min(consoleHeight.value, consoleWidth.value * 0.65)));
});

// === 封面与主色 ===
const coverUrl = computed(() => player.nowPlaying?.music?.coverUrl || '');
const proxyCoverUrl = computed(() => getCoverProxyUrl(player.nowPlaying?.music));
// 背景优先使用实际加载成功的封面（主图或同源代理），避免失效封面产生破图/无限等待
const backgroundCoverUrl = ref('');
watch([coverUrl, proxyCoverUrl], ([primary, fallback]) => {
  backgroundCoverUrl.value = primary || fallback || '';
}, { immediate: true });

function onCoverResolved(resolvedSrc) {
  backgroundCoverUrl.value = resolvedSrc || '';
}
function onCoverFailed() {
  backgroundCoverUrl.value = '';
}

const { palette } = useCoverPalette(coverUrl, proxyCoverUrl);

// 封面尺寸 + 取色 surface 合并到中央根元素：
// 封面、背景、右缘融合层共用同一封面取色底色，避免右侧退化成固定白/黑
const consoleVars = computed(() => {
  const vars = { '--console-cover-size': `${coverSize.value}px` };
  if (palette.value) {
    const tint = `${palette.value.r} ${palette.value.g} ${palette.value.b}`;
    vars['--mp-tint'] = tint;
    vars['--console-base'] = `color-mix(in srgb, rgb(${tint}) var(--console-tint-strength, 45%), rgb(var(--mp-bg)))`;
  } else {
    vars['--console-base'] = 'rgb(var(--mp-bg))';
  }
  return vars;
});

// 沉浸播放时底部播放条与舞台共用同一取色 surface：把统一底色同步到文档根变量
watch(consoleVars, (vars) => {
  if (typeof document === 'undefined') return;
  document.documentElement.style.setProperty('--console-base', vars['--console-base']);
}, { immediate: true });

const trackTitle = computed(() => player.nowPlaying?.music?.name || '等待播放');
const trackArtists = computed(() => {
  const artists = player.nowPlaying?.music?.artists;
  return Array.isArray(artists) && artists.length > 0 ? artists.join(' / ') : '—';
});
const requesterLabel = computed(() => {
  const info = player.nowPlaying;
  if (!info?.enqueuedById && !info?.enqueuedByName) return '';
  return `REQ · ${userStore.resolveName(info.enqueuedById, info.enqueuedByName)}`;
});

// === 歌词 ===
const lyricsScrollRef = ref(null);
const activeIndex = ref(-1);
const isFollowing = ref(true);
let followTimer = null;

/** 原文 + 译文合并：按时间戳最近邻对齐（±500ms），不再用行数相同兜底 */
const lines = computed(() => buildLyricLines(player.lyricText, player.translatedLyricText));
const hasTranslation = computed(() => lines.value.some((line) => !!line.translation));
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
  // 歌词行号推进：暂停/seek 也按服务器锚点更新；拖动时跟随预览位置
  const time = player.getDisplayProgress();
  let index = -1;
  for (let i = 0; i < list.length; i++) {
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
  container.scrollTo({ top: Math.max(0, top), behavior: smooth ? 'smooth' : 'auto' });
};

// 手动滚动后暂停自动跟随，5 秒后回到当前行（回归验收点）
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

// === 点赞（保留原交互：桌面单击、移动端二次确认） ===
const isHovering = ref(false);
const mobileLikePending = ref(false);
let mobileTimer = null;
const isBursting = ref(false);
let burstTimer = null;

const hasLiked = computed(() => !!player.nowPlaying?.likedUserIds?.includes(userStore.userToken));
const canLike = computed(() => !!player.nowPlaying && !hasLiked.value);
const showLikeOverlay = computed(() =>
    isBursting.value || mobileLikePending.value || (!hasLiked.value && isHovering.value)
);

function handleCoverClick() {
  if (!player.nowPlaying || hasLiked.value) return;
  if (isMobile.value) {
    if (!mobileLikePending.value) {
      mobileLikePending.value = true;
      clearTimeout(mobileTimer);
      mobileTimer = setTimeout(() => { mobileLikePending.value = false; }, 2000);
    } else {
      clearTimeout(mobileTimer);
      mobileLikePending.value = false;
      confirmLike();
    }
  } else {
    confirmLike();
  }
}

function confirmLike() {
  player.sendLike();
  // 本地点赞缓存（仅本机，不上报服务器）：供搜索页 LikeSong 列表展示
  if (player.nowPlaying?.music) addLikedSong(player.nowPlaying.music);
  triggerBurst();
}

function triggerBurst() {
  isBursting.value = true;
  clearTimeout(burstTimer);
  burstTimer = setTimeout(() => { isBursting.value = false; }, 700);
}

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
  clearTimeout(mobileTimer);
  clearTimeout(burstTimer);
  document.documentElement.style.removeProperty('--console-base');
});
</script>

<style scoped>
/* ===== 大封面融合布局 ===== */
/* 中央根元素底色：封面取色 + 主题底色的统一 surface；无取色时回退主题底色 */
.console-stage {
  background-color: rgb(var(--mp-bg));
  background-color: var(--console-base, rgb(var(--mp-bg)));
}

.console-hero {
  position: relative;
  width: min(58vw, 220px);
  aspect-ratio: 1 / 1;
  flex-shrink: 0;
}

.console-right {
  display: flex;
  flex-direction: column;
  justify-content: center;
  width: 100%;
  min-width: 0;
  padding: 0 4px;
}

.console-right-inner {
  display: flex;
  flex-direction: column;
  width: 100%;
  min-height: 0;
}

/* 封面右缘较宽渐隐 + 上下轻微羽化，融入同一底色，不出现硬卡片边界 */
@media (min-width: 768px) {
  .console-hero {
    position: absolute;
    left: 0;
    top: 50%;
    transform: translateY(-50%);
    width: var(--console-cover-size, 608px);
    height: var(--console-cover-size, 608px);
    aspect-ratio: auto;
    -webkit-mask-image:
      linear-gradient(to right, #000 0%, #000 65%, transparent 100%),
      linear-gradient(to bottom, transparent 0%, #000 4%, #000 96%, transparent 100%);
    -webkit-mask-composite: source-in;
    mask-image:
      linear-gradient(to right, #000 0%, #000 65%, transparent 100%),
      linear-gradient(to bottom, transparent 0%, #000 4%, #000 96%, transparent 100%);
    mask-composite: intersect;
  }

  .console-right {
    position: absolute;
    top: 0;
    right: 0;
    bottom: 0;
    left: 56%;
    width: auto;
    padding: 0 20px 0 0;
  }

  .console-right-inner {
    height: 88%;
  }
}

/* 封面右缘与页面底色之间的融合渐变（叠在封面之上、文字之下）
   终点使用与中央根元素相同的封面取色 surface，而不是接近不透明的主题底色 */
.console-fusion {
  background: linear-gradient(
    90deg,
    transparent 0%,
    transparent 42%,
    color-mix(in srgb, var(--console-base) 12%, transparent) 48%,
    color-mix(in srgb, var(--console-base) 38%, transparent) 53%,
    color-mix(in srgb, var(--console-base) 70%, transparent) 57%,
    color-mix(in srgb, var(--console-base) 88%, transparent) 64%,
    color-mix(in srgb, var(--console-base) 96%, transparent) 74%,
    var(--console-base) 100%
  );
}

/* 背景图透明度由主题 token 控制（避免在 scoped 样式里用 :global 造成选择器泄漏） */
.console-bg-image {
  opacity: var(--mp-cover-bg-opacity, 0.5);
}
/* 桌面只保留轻微纹理，文字底以统一的 console-base 为准，避免模糊图/白黑叠加 */
@media (min-width: 768px) {
  .console-bg-image {
    opacity: calc(var(--mp-cover-bg-opacity, 0.5) * 0.45);
  }
}

/* 低饱和主色氛围光：--mp-tint 来自封面取色，取色失败时回退品牌橙 */
.console-ambient {
  background:
    radial-gradient(62% 66% at 24% 28%, rgb(var(--mp-tint, var(--mp-accent)) / 0.34), transparent 64%),
    radial-gradient(54% 60% at 84% 86%, rgb(var(--mp-tint, var(--mp-accent)) / 0.14), transparent 72%);
}

/* 无封面/取色失败：回退到主题默认色，并压低调子 */
.console-ambient--fallback {
  background:
    radial-gradient(62% 66% at 24% 28%, rgb(var(--mp-accent) / 0.14), transparent 64%),
    radial-gradient(54% 60% at 84% 86%, rgb(var(--mp-accent) / 0.06), transparent 72%);
}

/* 遮罩：桌面横向（右侧文字区更实），移动端纵向 */
.console-scrim {
  background: linear-gradient(
    180deg,
    rgb(var(--mp-bg) / 0.42) 0%,
    rgb(var(--mp-bg) / 0.62) 55%,
    rgb(var(--mp-bg) / 0.9) 100%
  );
}
@media (min-width: 768px) {
  .console-scrim {
    background: linear-gradient(
      96deg,
      rgb(var(--mp-bg) / 0.2) 0%,
      rgb(var(--mp-bg) / 0.5) 46%,
      rgb(var(--mp-bg) / 0.8) 100%
    );
  }
}

/* 歌词上下渐隐，滚动区边缘不生硬 */
.lyrics-scroll {
  -webkit-mask-image: linear-gradient(to bottom, transparent 0, #000 12%, #000 88%, transparent 100%);
  mask-image: linear-gradient(to bottom, transparent 0, #000 12%, #000 88%, transparent 100%);
}
.lyrics-scroll::-webkit-scrollbar {
  width: 4px;
}

.lyric-line {
  transition: border-color 200ms ease, color 200ms ease;
}

/* 桌面端当前行原文 22px（其余 20px / 译文 15px），用独立规则避免同类工具类排序问题 */
@media (min-width: 768px) {
  .lyric-line.is-active .lyric-original {
    font-size: 22px;
  }
}

/* 点赞涟漪：单次播放，不常驻 */
.like-burst {
  animation: like-burst 700ms ease-out forwards;
}
@keyframes like-burst {
  0% { opacity: 0.9; transform: scale(0.985); }
  100% { opacity: 0; transform: scale(1.02); }
}
</style>
