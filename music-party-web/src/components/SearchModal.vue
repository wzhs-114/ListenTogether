<template>
  <div v-if="isOpen" class="room-modal-inset fixed inset-0 z-[105] bg-scrim/50 backdrop-blur-sm flex items-center justify-center p-0 md:p-4">
    <!-- 移动端全屏面板；桌面端居中弹窗。安全区 padding 兼容刘海屏/全面屏 -->
    <div role="dialog" aria-modal="true" aria-labelledby="search-title" @keydown.esc="emit('close')" :class="{ 'in-playlist': currentPlaylistId && listMode === 'playlist' }" class="music-picker room-glass relative flex h-full max-h-full w-full max-w-[940px] flex-col overflow-hidden md:rounded-3xl md:h-[82vh] pt-[env(safe-area-inset-top)] pb-[env(safe-area-inset-bottom)]">

      <!-- 关闭按钮 (移动端避开刘海区域) -->
      <button @click="emit('close')" aria-label="关闭搜索" class="room-icon absolute top-[max(12px,env(safe-area-inset-top))] right-3 z-50">
        <X class="w-6 h-6" />
      </button>

      <!-- 头部 -->
      <div class="picker-head p-4 border-b border-line bg-surface flex-shrink-0">
        <h2 id="search-title" class="mb-4 flex items-center gap-2 text-xl font-bold tracking-tight text-title">
          点一首歌
        </h2>

        <!-- 平台切换 TAB (移动端收紧内边距，防小屏换行)；全长方形，选中用主题色高亮 -->
        <div class="picker-sources mb-4 inline-flex max-w-full flex-wrap gap-0.5 rounded-xl bg-surface-2 p-1">
          <button
              v-for="p in ['netease', 'bilibili']" :key="p"
              @click="selectPlatform(p)"
              :disabled="!isPlatformEnabled(p)"
              class="rounded-lg px-2.5 py-1.5 text-xs font-semibold sm:px-4 sm:text-sm" :aria-pressed="mode === 'search' && platform === p && listMode !== 'playlist'"
              :class="[
                mode === 'search' && platform === p && listMode !== 'playlist' ? 'bg-accent/15 text-accent-ink' : 'text-content hover:bg-surface-3',
                !isPlatformEnabled(p) ? 'opacity-30 cursor-not-allowed grayscale' : ''
              ]"
          >
            <Search class="hidden size-4 md:block" />{{ platforms[p] }}
          </button>
          <!-- 本地点赞列表标签（仅本地缓存，不上报服务器） -->
          <button
              @click="mode = 'likesong'"
              class="rounded-lg px-2.5 py-1.5 text-xs font-semibold sm:px-4 sm:text-sm" :aria-pressed="mode === 'likesong'"
              :class="mode === 'likesong' ? 'bg-accent/15 text-accent-ink' : 'text-content hover:bg-surface-3'"
          >
            <ThumbsUp class="hidden size-4 md:block" />点过的赞
          </button>
        </div>

        <!-- 搜索框 -->
        <div class="picker-form flex gap-2">
          <input ref="globalInput"
              v-model="keyword"
              @keyup.enter="handleSearchAction"
              :placeholder="mode === 'likesong' ? '搜索点赞的歌曲…' : '搜索' + platforms[platform] + '或粘贴链接…'"
              class="room-input flex-1 min-w-0" aria-label="搜索关键词"
          />
          <button
              @click="handleSearchAction"
              class="room-primary shrink-0"
          >
            搜索
          </button>
        </div>
      </div>

      <!-- 内容区 -->
      <div class="picker-content flex-1 overflow-hidden flex flex-col md:flex-row relative">

        <!-- LikeSong：本地点赞歌曲列表（仅本地缓存，不上报服务器） -->
        <div v-if="mode === 'likesong'" class="picker-likes flex-1 bg-surface flex-col min-h-0 flex">
          <div class="flex items-center justify-between p-3 bg-surface border-b border-line flex-shrink-0">
            <span class="font-bold text-sm text-content">点过的赞</span>
            <span class="text-xs text-muted">{{ likedSongs.length }} 首</span>
          </div>
          <div class="flex-1 overflow-y-auto overscroll-contain p-2 md:p-4">
            <div v-if="filteredLikedSongs.length === 0" class="text-center py-10 text-muted text-xs">{{ keyword.trim() ? '没有找到匹配的歌曲' : '你还没点过房间赞' }}</div>
            <div class="space-y-1">
              <div v-for="song in filteredLikedSongs" :key="song.platform + ':' + song.id" class="flex items-center rounded-xl p-3 bg-surface border border-transparent transition-all group hover:border-line-strong hover:shadow-sm">
                <div class="flex-1 w-0 flex items-center gap-3">
                  <div class="w-8 h-8 rounded-lg bg-surface-3 flex-shrink-0 relative overflow-hidden"><CoverImage :src="song.coverUrl" class="w-full h-full" :scanline="false" /></div>
                  <div class="min-w-0 flex-1">
                    <div class="text-sm font-bold truncate">{{ song.name }}</div>
                    <div class="text-xs text-muted truncate">{{ song.artists.join(' / ') }}</div>
                  </div>
                </div>
                <button
                    @click="addLikedClick(song)"
                    :disabled="isInQueue(song.id) || pendingIds.has(song.id)"
                    class="room-icon ml-2" :aria-label="`点歌 ${song.name}`"
                    :class="[
                        isInQueue(song.id) ? 'text-live-ink cursor-default' :
                        pendingIds.has(song.id) ? 'text-sync-ink cursor-wait' :
                        'text-muted hover:text-accent-ink'
                    ]"
                >
                  <!-- 状态 1: 正在添加 -->
                  <Loader2 v-if="pendingIds.has(song.id)" class="w-5 h-5 animate-spin" />
                  <!-- 状态 2: 已经在队列中 -->
                  <Check v-else-if="isInQueue(song.id)" class="w-5 h-5" />
                  <!-- 状态 3: 普通添加按钮 -->
                  <PlusCircle v-else class="w-5 h-5"/>
                </button>
                <button
                    @click="openLikedSource(song)"
                    title="打开源页面"
                    class="ml-1 p-2 flex-shrink-0 text-muted hover:text-accent-ink transition-all duration-300"
                >
                  <ExternalLink class="w-5 h-5" />
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- 左侧：我的歌单 / 绑定 -->
        <div class="picker-library md:h-auto flex-shrink-0 border-b md:border-b-0 border-line flex-col bg-surface md:bg-transparent"
             :class="mode === 'likesong' ? 'hidden' : (mobileView === 'playlists' ? 'flex w-full h-full' : 'hidden md:flex')"
        >
          <div class="p-2 md:px-5 md:pt-5 text-xs font-bold text-muted flex justify-between items-center font-sans">
            <span>{{ platforms[platform] }} · 用户歌单</span>
          </div>

          <div class="flex-1 overflow-y-auto overscroll-contain p-2 space-y-2">
            <!-- 未绑定 -->
            <div v-if="!bindings[platform]" class="rounded-xl border border-line bg-surface-2/60 p-3">
              <div class="text-xs text-muted mb-2 text-center font-sans">绑定用户以获取用户歌单</div>
              <div class="flex gap-1">
                <input v-model="searchUserKeyword" @keyup.enter="searchUser" placeholder="搜索用户名" class="room-input min-w-0 flex-1 px-2 py-1.5" />
                <button @click="searchUser" aria-label="搜索用户名" class="room-primary px-2.5"><Search class="w-4 h-4"/></button>
              </div>
              <!-- 搜索结果列表 -->
              <div v-if="userSearchResults.length > 0" class="mt-2 max-h-40 overflow-y-auto space-y-1 border-t border-line pt-2">
                <div v-for="user in userSearchResults" :key="user.id" @click="bindUser(user)" class="flex items-center gap-2 p-1 hover:bg-accent/10 cursor-pointer group">
                  <img :src="user.avatarUrl" class="w-6 h-6 rounded-full bg-surface-3"/>
                  <span class="text-xs font-bold truncate flex-1">{{ user.name }}</span>
                </div>
              </div>
              <div v-if="isSearchingUser" class="text-center py-2"><Loader2 class="w-4 h-4 animate-spin mx-auto text-accent"/></div>
            </div>

            <!-- 已绑定：歌单列表 -->
            <template v-else>
              <div class="flex justify-between items-center px-2 py-1">
                <span class="text-xs text-muted">ID: {{ bindings[platform] }}</span>
                <button @click="playerStore.bindAccount(platform, '')" class="text-xs text-muted hover:text-danger-ink hover:underline">解除绑定</button>
              </div>
              
              <div v-if="isPlaylistsLoading" class="flex justify-center py-8">
                <Loader2 class="w-6 h-6 animate-spin text-accent" />
              </div>
              <button v-else-if="playlistsFailed" type="button" class="room-secondary" @click="fetchPlaylists">歌单列表加载失败 · 重试</button>
              
              <button v-else v-for="pl in playlists" :key="pl.id" @click="handleSelectPlaylist(pl.id)"
                      :aria-pressed="pl.id === currentPlaylistId"
                      class="group flex w-full items-center gap-3 rounded-xl p-2 text-left"
                      :class="pl.id === currentPlaylistId ? 'bg-accent/10 text-accent-ink' : 'text-content hover:bg-surface-2'">
                <div class="w-10 h-10 rounded-lg bg-surface-3 flex-shrink-0 overflow-hidden"><CoverImage :src="pl.coverImgUrl" class="w-full h-full" :scanline="false" /></div>
                <div class="overflow-hidden">
                  <div class="text-sm font-bold truncate group-hover:text-accent-ink">{{ pl.name }}</div>
                  <div class="text-xs text-muted">{{ pl.trackCount }} 首</div>
                </div>
                <ChevronRight class="w-4 h-4 text-muted md:hidden ml-auto" />
              </button>
            </template>
          </div>
        </div>

        <!-- 右侧：歌曲列表 -->
        <div class="picker-results min-w-0 md:flex-1 bg-surface flex-col min-h-0" :class="mode === 'likesong' ? 'hidden' : (mobileView === 'songs' ? 'flex w-full h-full' : 'hidden md:flex')">
          <!-- 移动端返回条 -->
          <div class="md:hidden flex items-center gap-2 p-3 bg-surface border-b border-line flex-shrink-0">
            <button @click="mobileView = 'playlists'" class="p-1 -ml-1 text-muted hover:text-title"><ArrowLeft class="w-5 h-5" /></button>
            <span class="font-bold text-sm text-content">{{ listMode === 'search' ? '搜索结果' : '歌单曲目' }}</span>
          </div>

          <div v-if="currentPlaylistId && listMode === 'playlist'" class="shrink-0 px-2 pt-2 md:px-8 md:pt-7">
            <div class="space-y-4 bg-surface p-3 md:p-0">
              <div class="flex items-center justify-between gap-2 md:pr-9">
                <div class="min-w-0">
                  <h3 class="truncate text-base font-bold text-title md:text-xl" :title="currentPlaylistInfo?.name || currentPlaylistId">
                    {{ currentPlaylistInfo?.name || currentPlaylistId }}
                  </h3>
                  <div class="text-xs text-muted tabular-nums">
                    <template v-if="searching">匹配 {{ visibleSongs.length }} 首 · {{ searchComplete ? '已查完整张歌单' : lookingUp ? '正在快速查找' : autoLoading ? '正在补查' : '可继续补查' }}</template>
                    <template v-else>已加载 {{ songs.length }} 首<span v-if="currentPlaylistInfo?.trackCount > 0"> / 共 {{ currentPlaylistInfo.trackCount }} 首</span></template>
                  </div>
                </div>
                <button type="button" @click="handleImportPlaylist" class="room-secondary shrink-0 gap-2" aria-label="导入歌单"
                        :disabled="!playerStore.connected">
                  <ListPlus class="w-4 h-4"/> <span class="hidden sm:inline">导入歌单</span>
                </button>
              </div>
              <div class="relative">
                <Search class="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted" aria-hidden="true" />
                <input ref="playlistInput" v-model="playlistKeyword" class="room-input w-full pl-9 pr-10 md:h-12"
                       placeholder="在当前歌单内搜索歌名或歌手…" aria-label="在当前歌单内搜索歌名或歌手"
                       @keydown.esc="handlePlaylistEscape" />
                <button v-if="playlistKeyword" type="button" class="room-icon absolute right-1 top-1/2 size-8 -translate-y-1/2"
                        aria-label="清空歌单内搜索" @click="clearPlaylistSearch">
                  <X class="size-4" aria-hidden="true" />
                </button>
              </div>
            </div>
          </div>

          <div @scroll="handleScroll" class="flex-1 overflow-y-auto overscroll-contain p-2 md:px-6 md:py-4">
            <div v-if="loading && !autoLoading" class="text-center py-10 text-sync-ink">正在查找歌曲…</div>
            <!-- 歌曲列表渲染 -->
            <div class="space-y-1">
              <div v-if="visibleSongs.length === 0 && !loading && !isLoadingMore && !pageFailed && (listMode !== 'playlist' || searchComplete)"
                   class="text-center py-10 text-muted text-xs">{{ emptySongsText }}</div>
              <div v-for="song in visibleSongs" :key="song.id" class="flex items-center rounded-xl px-2 py-2.5 group" :class="isUnplayable(song) ? 'opacity-50 grayscale bg-canvas cursor-not-allowed' : 'bg-surface hover:bg-surface-2'">
                <div class="flex-1 w-0 flex items-center gap-3">
                  <div class="w-8 h-8 rounded-lg bg-surface-3 flex-shrink-0 relative overflow-hidden"><CoverImage :src="song.coverUrl" class="w-full h-full" :scanline="false" /></div>
                  <div class="min-w-0 flex-1">
                    <div class="text-sm font-bold truncate">{{ song.name }}</div>
                    <div class="text-xs text-muted truncate">{{ song.artists.join(' / ') }}</div>
                  </div>
                </div>
                <div v-if="isUnplayable(song)" class="ml-2 flex-shrink-0"><span class="px-1.5 py-0.5 text-xs font-bold text-muted border border-line-strong bg-surface-2 rounded-sm">>{{ (playerStore.config.bilibiliMaxDurationMinutes || 10) }} 分钟</span></div>

                <span v-if="song.duration" class="ml-2 hidden text-xs tabular-nums text-muted sm:inline">{{ formatDuration(song.duration) }}</span>
                <button
                    v-if="!isUnplayable(song)"
                    @click="handleAddClick(song)"
                    class="room-icon ml-2" :aria-label="`点歌 ${song.name}`"
                    :class="[
                        isInQueue(song.id) ? 'text-live-ink cursor-default' :
                        pendingIds.has(song.id) ? 'text-sync-ink cursor-wait' :
                        'text-muted hover:text-accent-ink'
                    ]"
                    :disabled="pendingIds.has(song.id) || isInQueue(song.id)"
                >
                  <!-- 状态 1: 正在添加 -->
                  <Loader2 v-if="pendingIds.has(song.id)" class="w-5 h-5 animate-spin" />

                  <!-- 状态 2: 已经在队列中 -->
                  <Check v-else-if="isInQueue(song.id)" class="w-5 h-5" />

                  <!-- 状态 3: 普通添加按钮 -->
                  <PlusCircle v-else class="w-5 h-5"/>
                </button>
              </div>
            </div>

            <!-- 加载更多 -->
            <div v-if="listMode === 'playlist' && (!loading || autoLoading)" class="py-4 text-center">
              <div v-if="autoLoading" role="status" class="flex items-center justify-center gap-2 text-xs text-muted">
                <Loader2 class="size-4 motion-safe:animate-spin text-accent" aria-hidden="true" />
                {{ lookingUp ? '正在歌单内查找…' : '正在补查，已浏览 ' + songs.length + ' 首…' }}
              </div>
              <div v-else-if="isLoadingMore" class="flex justify-center text-accent"><Loader2 class="w-6 h-6 animate-spin" /></div>
              <button v-else-if="pageFailed" type="button" class="room-secondary" @click="loadMore">歌单加载失败 · 重试</button>
              <div v-else-if="limitReached || paused" class="space-y-3">
                <p v-if="!visibleSongs.length" role="status" class="px-3 text-xs text-muted">
                  {{ limitReached ? '这批曲目中没有匹配结果' : lookupFailed ? '快搜暂时不可用，可以逐页查找' : '快搜暂未找到，仍有曲目未核对' }}
                </p>
                <button type="button" class="room-secondary" @click="continueSearch">继续搜索剩余曲目</button>
              </div>
              <button v-else-if="hasMore && !searching" type="button" class="room-secondary" @click="loadMore">加载更多歌曲</button>
              <div v-else-if="!hasMore && !searching && songs.length > 0" class="text-xs text-muted">已显示全部歌曲</div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, watch, nextTick } from 'vue';
import { usePlayerStore } from '../stores/player';
import { useSearchLogic } from '../composables/useSearchLogic';
import { usePlaylistLogic } from '../composables/usePlaylistLogic';
import { useLikedSongs } from '../composables/useLikedSongs';
import { formatDuration } from '../utils/format';
import { X, Search, ThumbsUp, PlusCircle, ListPlus, Loader2, ArrowLeft, ChevronRight, Check, ExternalLink } from 'lucide-vue-next';
import CoverImage from './CoverImage.vue';

const platforms = { netease: '网易云音乐', bilibili: '哔哩哔哩' };

const props = defineProps(['isOpen']);
const emit = defineEmits(['close']);
const playerStore = usePlayerStore();

const isPlatformEnabled = (p) => {
  if (p === 'netease') return playerStore.config?.neteaseEnabled !== false;
  if (p === 'bilibili') return playerStore.config?.bilibiliEnabled !== false;
  return true;
};

// 1. 引入搜索逻辑
const {
  platform, keyword, songs, loading, listMode, doSearch, cancelSearch
} = useSearchLogic();

const handleSearchAction = async () => {
  // LIKESONG 模式下搜索针对本地点赞记录（列表已按关键词实时过滤），不触发平台搜索
  if (mode.value === 'likesong' || !keyword.value.trim()) return;
  // 无论 listMode 之前是不是 search，只要用户手动搜索了，就切到列表视图
  mobileView.value = 'songs';
  await doSearch();
};

// LikeSong 标签：'search' = 平台搜索 / 歌单，'likesong' = 本地点赞列表
const mode = ref('search');
const { likedSongs } = useLikedSongs();

// LIKESONG 下搜索：按关键词过滤本地点赞记录（匹配歌名或歌手，不区分大小写）
const filteredLikedSongs = computed(() => {
  const kw = keyword.value.trim().toLowerCase();
  if (!kw) return likedSongs.value;
  return likedSongs.value.filter((s) =>
    s.name.toLowerCase().includes(kw) ||
    (s.artists || []).some((a) => String(a).toLowerCase().includes(kw))
  );
});

const globalInput = ref(null);
const selectPlatform = async (p) => {
  if (mode.value === 'search' && platform.value === p && listMode.value === 'playlist') {
    listMode.value = 'search';
    await nextTick();
    globalInput.value?.focus();
    return;
  }
  // 已在当前搜索平台则无需重复搜索
  if (mode.value === 'search' && platform.value === p) return;
  platform.value = p;
  mode.value = 'search';
  mobileView.value = 'playlists';
  // 切换平台：有关键词则用新平台重新搜索，否则清空上一平台的残留结果
  if (keyword.value.trim()) {
    await doSearch();
  } else {
    songs.value = [];
  }
};

// 2. 引入歌单逻辑 (注入依赖)
const {
  playlists, currentPlaylistId, currentPlaylistInfo, playlistKeyword, searching, visibleSongs, autoLoading, limitReached, lookingUp, lookupFailed, paused, searchComplete,
  searchUserKeyword, userSearchResults,
  isSearchingUser, isPlaylistsLoading, playlistsFailed, fetchPlaylists, hasMore, isLoadingMore, pageFailed, bindings,
  searchUser, bindUser, loadPlaylist, loadMore, continueSearch, handleScroll
} = usePlaylistLogic(platform, songs, listMode, loading, computed(() => props.isOpen && mode.value !== 'likesong'));
const playlistInput = ref(null);
const clearPlaylistSearch = () => {
  playlistKeyword.value = '';
  playlistInput.value?.focus();
};
const handlePlaylistEscape = (event) => {
  if (!playlistKeyword.value) return;
  event.stopPropagation();
  clearPlaylistSearch();
};
const emptySongsText = computed(() => searching.value ? '当前歌单中没有匹配的歌曲'
  : keyword.value.trim() || listMode.value === 'playlist' ? '没找到歌曲' : '输入歌名、歌手或链接，找一首想听的歌');

// 3. UI 状态
const mobileView = ref('playlists');
// 4. 交互胶水代码
const isUnplayable = (song) => {
  // B站视频时长上限（分钟）由管理面板配置，默认 10
  const maxMin = playerStore.config.bilibiliMaxDurationMinutes || 10;
  return platform.value === 'bilibili' && song.duration > maxMin * 60 * 1000;
};

const handleSelectPlaylist = (pid) => {
  loadPlaylist(pid);
  mobileView.value = 'songs';
};

const handleImportPlaylist = () => {
  if (playerStore.enqueuePlaylist(platform.value, currentPlaylistId.value)) emit('close');
};

// 本地维护正在添加中的歌曲 ID 集合
const pendingIds = ref(new Set());

// 检查歌曲是否已经在队列中
const isInQueue = (songId) => {
  return playerStore.queue.some(item => item.music.id === songId);
};

// 处理点击添加
const handleAddClick = (song) => {
  // 防抖：如果正在添加或已在队列，直接忽略
  if (pendingIds.value.has(song.id) || isInQueue(song.id)) return;

  // 1. 设置 loading 状态
  pendingIds.value.add(song.id);

  // 2. 发送请求
  playerStore.enqueue(platform.value, song.id);

  // 3. 设定一个“冷却时间”用于视觉反馈 (2秒)
  // WebSocket 是异步的，我们不需要一直等到服务器返回，
  // 这里的 loading 主要是为了告诉用户“操作已受理”并防止连点
  setTimeout(() => {
    pendingIds.value.delete(song.id);
  }, 2000);
};

// LikeSong 列表：添加（用该歌曲自身的平台入队）
const addLikedClick = (song) => {
  if (pendingIds.value.has(song.id) || isInQueue(song.id)) return;
  pendingIds.value.add(song.id);
  playerStore.enqueue(song.platform, song.id);
  setTimeout(() => {
    pendingIds.value.delete(song.id);
  }, 2000);
};

// LikeSong 列表：跳转源页面（与播放控制器专辑封面逻辑一致）
const openLikedSource = (song) => {
  const url = song.platform === 'netease'
    ? `https://music.163.com/#/song?id=${song.id}`
    : `https://www.bilibili.com/video/${song.id}`;
  if (url) window.open(url, '_blank');
};

// 监听搜索动作 -> 自动切视图
watch(listMode, (m) => {
  if (m === 'search') mobileView.value = 'songs';
});

watch(() => props.isOpen, (val) => {
  if (val) mobileView.value = 'playlists';
  else cancelSearch();
});
</script>

<style scoped>
@media (min-width: 768px) {
  .music-picker {
    --rail: clamp(218px, 26%, 260px);
    display: grid;
    grid-template-columns: var(--rail) minmax(0,1fr);
    grid-template-rows: 78px auto minmax(0,1fr);
    background: linear-gradient(to right,rgb(var(--mp-surface-2)) var(--rail),rgb(var(--mp-surface)) var(--rail));
  }
  .picker-head, .picker-content { display: contents; }
  #search-title { grid-area: 1/1; margin: 0; padding: 0 26px; }
  .picker-sources { grid-area: 2/1; display: flex; flex-direction: column; margin: 0 12px; padding: 0; }
  .picker-sources button { display: flex; align-items: center; gap: 12px; min-height: 40px; }
  .picker-sources button:not([aria-pressed=true]):enabled:hover { background-color: rgb(var(--mp-surface) / .75); }
  .picker-library { grid-area: 3/1; min-height: 0; }
  .picker-form { grid-area: 1/2; align-self: center; padding: 0 62px 0 30px; }
  .picker-results, .picker-likes { grid-area: 2/2/4/3; }
  .in-playlist .picker-form { display: none; }
  .in-playlist .picker-results { grid-row-start: 1; }
  .music-picker > .room-icon { top: 22px; right: 16px; }
}
</style>
