<template>
  <section :id="inDrawer ? undefined : 'tutorial-queue'" class="flex h-full min-h-0 flex-col" :aria-label="queueTitle">
    <header class="shrink-0 px-4 pb-3 pt-4">
      <div class="flex items-center gap-2">
        <ListMusic class="size-4 shrink-0 text-accent-ink" aria-hidden="true" />
        <h2 class="min-w-0 truncate text-base font-bold tracking-tight text-title">{{ queueTitle }}</h2>
        <span class="ml-auto shrink-0 rounded-full bg-surface-2 px-2 py-1 text-xs tabular-nums text-content">
          <template v-if="isFiltering">{{ filteredCount }} / {{ queue.length }} 首</template>
          <template v-else>{{ queue.length }} 首</template>
        </span>
      </div>
      <p class="mt-1 flex items-center gap-1.5 pl-6 text-xs text-muted">
        <span class="size-1.5 shrink-0 rounded-full" :class="player.isShuffle ? 'bg-accent-ink' : 'bg-muted'" aria-hidden="true"></span>
        {{ queueMode }}
      </p>
      <div v-if="showFilter" class="mt-2.5 pl-6">
        <div class="relative flex items-center">
          <Search class="pointer-events-none absolute left-2.5 size-3.5 text-muted" aria-hidden="true" />
          <input ref="filterInputRef" v-model="filterTerm" type="text" inputmode="search" aria-label="筛选待播队列"
                 placeholder="筛选歌名、歌手或点歌人"
                 class="h-8 w-full rounded-full border border-line bg-surface-2 pl-8 pr-8 text-xs text-title placeholder:text-muted focus:border-line-strong focus:bg-surface" />
          <button v-if="filterTerm" type="button"
                  class="absolute right-1 grid size-6 place-items-center rounded-full text-muted hover:bg-surface-3 hover:text-title"
                  aria-label="清空筛选" @click="clearFilter">
            <X class="size-3.5" aria-hidden="true" />
          </button>
        </div>
      </div>
    </header>

    <div v-if="queue.length === 0" class="grid min-h-0 flex-1 place-items-center px-6 text-center">
      <div class="flex flex-col items-center">
        <span class="mx-auto mb-3 grid size-12 place-items-center rounded-2xl border border-line bg-surface-2 text-muted"><Music2 class="size-5" aria-hidden="true" /></span>
        <p class="text-sm font-semibold text-title">点歌单还是空的</p>
        <p class="mt-1 max-w-[17em] text-xs leading-relaxed text-muted">点一首歌开场，房间里的朋友就能一起听。</p>
        <button type="button" class="room-primary mt-4 gap-1.5 px-4 text-xs" @click="ui.openSearch()">
          <Plus class="size-3.5" aria-hidden="true" /> 点一首歌
        </button>
      </div>
    </div>

    <div v-else-if="isFiltering && filteredCount === 0" class="grid min-h-0 flex-1 place-items-center px-6 text-center">
      <div class="flex flex-col items-center">
        <span class="mx-auto mb-3 grid size-10 place-items-center rounded-xl bg-surface-2 text-muted"><Search class="size-4" aria-hidden="true" /></span>
        <p class="text-sm font-semibold text-title">没有匹配的歌曲</p>
        <p class="mt-1 max-w-[17em] text-xs leading-relaxed text-muted">换个歌名、歌手或点歌人再试试。</p>
        <button type="button" class="room-secondary mt-3 px-3 text-xs" @click="clearFilter">清空筛选</button>
      </div>
    </div>

    <div v-else-if="player.isShuffle && player.isFairShuffle" ref="fairScrollRef" class="min-h-0 flex-1 overflow-y-auto px-3 pb-2">
      <div v-if="topItems.length" class="mb-2">
        <p class="mb-2 flex items-center gap-1.5 px-1 text-xs font-semibold text-muted">
          <span class="size-1.5 shrink-0 rounded-full bg-accent-ink" aria-hidden="true"></span>优先播放
        </p>
        <QueueItem v-for="item in topItems" :key="item.queueId" :item="item" />
      </div>
      <div class="space-y-2">
        <div v-for="group in userGroups" :key="group.token"
             class="queue-group overflow-hidden rounded-xl border border-line bg-surface-2/55 transition-colors hover:border-line-strong">
          <button type="button" class="queue-group-toggle group flex w-full items-center gap-2 p-2.5 text-left transition-colors hover:bg-surface-2"
                  :aria-expanded="!!expandedUsers[group.token]" @click="toggleUser(group.token)">
            <MemberAvatar :name="group.name" class="size-8 text-xs" />
            <span class="min-w-0 flex-1 truncate text-sm font-semibold text-title">{{ userStore.resolveName(group.token, group.name) }}</span>
            <span class="shrink-0 rounded-full bg-surface-3 px-2 py-0.5 text-[11px] tabular-nums text-muted">{{ group.items.length }} 首</span>
            <ChevronDown class="group-chevron size-4 shrink-0 text-muted transition-transform duration-200"
                         :class="{ 'rotate-180': expandedUsers[group.token] }" aria-hidden="true" />
          </button>
          <div v-show="expandedUsers[group.token]" class="border-t border-line px-2 pt-2">
            <QueueItem v-for="item in group.items" :key="item.queueId" :item="item" />
          </div>
        </div>
      </div>
    </div>

    <div v-else v-bind="containerProps" class="min-h-0 flex-1 overflow-y-auto px-3">
      <div v-bind="wrapperProps">
        <QueueItem v-for="{ data: entry } in list" :key="entry.data.queueId" :item="entry.data" :index="entry.index" />
      </div>
    </div>

    <div class="shrink-0 border-t border-line p-3">
      <button type="button" class="chat-entry group flex w-full items-center gap-3 rounded-xl px-2 py-1.5 text-left transition-colors hover:bg-surface-2"
              :aria-expanded="chat.isOpen" @click="toggleChat">
        <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-accent/10 text-accent-ink transition-colors group-hover:bg-accent/20"><MessageCircle class="size-4" aria-hidden="true" /></span>
        <span class="min-w-0 flex-1">
          <span class="block text-sm font-semibold text-title">房间聊天</span>
          <span class="block truncate text-xs" :class="chat.unreadCount ? 'text-content' : 'text-muted'">{{ latestMessage }}</span>
        </span>
        <span v-if="chat.unreadCount" class="shrink-0 rounded-full bg-accent px-1.5 py-0.5 text-xs font-semibold leading-none tabular-nums text-on-accent shadow-sm">
          {{ chat.unreadCount > 99 ? '99+' : chat.unreadCount }}
        </span>
        <ChevronRight v-else class="chat-chevron size-4 shrink-0 text-muted transition-transform group-hover:translate-x-0.5" aria-hidden="true" />
      </button>
    </div>
  </section>
</template>

<script setup>
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue';
import { useVirtualList } from '@vueuse/core';
import { ChevronDown, ChevronRight, ListMusic, MessageCircle, Music2, Plus, Search, X } from 'lucide-vue-next';
import { usePlayerStore } from '../stores/player';
import { useUserStore } from '../stores/user';
import { useChatStore } from '../stores/chat';
import { useUiStore } from '../stores/ui';
import { queuePeriodTitle } from '../utils/dayPeriod.js';
import { QUEUE_FILTER_MIN_LENGTH, filterQueueItems, normalizeQueueFilterTerm } from '../utils/queueFilter.js';
import MemberAvatar from './MemberAvatar.vue';
import QueueItem from './QueueItem.vue';

defineProps({ inDrawer: Boolean });

const now = ref(new Date());
const queueTitle = computed(() => queuePeriodTitle(now.value));
let periodTimer;
onMounted(() => {
  periodTimer = setInterval(() => { now.value = new Date(); }, 60_000);
});
onUnmounted(() => clearInterval(periodTimer));

const player = usePlayerStore();
const userStore = useUserStore();
const chat = useChatStore();
const ui = useUiStore();
const queue = computed(() => player.queue);
const queueMode = computed(() => {
  if (player.isShuffle) return player.isFairShuffle ? '按人公平轮流' : '随机待播';
  return player.isRepeatOne ? '单曲循环' : '顺序待播';
});
const latestMessage = computed(() => {
  if (chat.unreadCount) return `${chat.unreadCount} 条未读消息`;
  const msg = chat.messages.at(-1);
  return msg?.content || '聊聊正在听的歌';
});

function toggleChat() {
  ui.closeDrawer();
  chat.toggleChat();
}

// 队列筛选：按歌名、歌手、点歌人昵称即时过滤；少于阈值或清空时自动复位。
const filterTerm = ref('');
const filterInputRef = ref(null);
const normalizedTerm = computed(() => normalizeQueueFilterTerm(filterTerm.value));
const showFilter = computed(() => queue.value.length >= QUEUE_FILTER_MIN_LENGTH);
const isFiltering = computed(() => normalizedTerm.value !== '');
const filteredQueue = computed(() => filterQueueItems(queue.value, filterTerm.value, resolveRequesterName));
const filteredCount = computed(() => filteredQueue.value.length);
function resolveRequesterName(token, name) { return userStore.resolveName(token, name); }
// 清空按钮随后卸载，焦点必须交还给筛选框，否则键盘用户会掉回 document.body。
async function clearFilter() {
  filterTerm.value = '';
  await nextTick();
  const input = filterInputRef.value;
  if (input && input.isConnected) input.focus();
}
watch(() => queue.value.length, (length) => {
  if (length < QUEUE_FILTER_MIN_LENGTH) filterTerm.value = '';
});

// 虚拟列表沿用真实队列位置编号，筛选不会把任意一首误标成「下一首」。
const queueIndexById = computed(() => new Map(queue.value.map((item, index) => [item.queueId, index])));
const virtualEntries = computed(() => filteredQueue.value.map(item => ({
  data: item,
  index: queueIndexById.value.get(item.queueId)
})));
const QUEUE_ITEM_HEIGHT = 64;
const { list, containerProps, wrapperProps, scrollTo } = useVirtualList(virtualEntries, { itemHeight: QUEUE_ITEM_HEIGHT, overscan: 10 });
const fairScrollRef = ref(null);
// 筛选后列表变短，旧滚动位置会让虚拟列表算出空区间（0 行）；两个滚动容器都拉回顶部。
async function resetListScroll() {
  await nextTick();
  const container = containerProps.ref?.value;
  if (container) container.scrollTop = 0;
  scrollTo(0);
  if (fairScrollRef.value) fairScrollRef.value.scrollTop = 0;
}
// 队列实时更新让命中数变少时，旧 scrollTop 可能越界并渲染 0 行；只在越界时校正，不打断正常滚动。
async function clampListScroll() {
  const container = containerProps.ref?.value;
  if (!container) return;
  const maxScroll = () => Math.max(0, filteredQueue.value.length * QUEUE_ITEM_HEIGHT - container.clientHeight);
  if (container.scrollTop <= maxScroll()) return;
  await nextTick();
  if (!container.isConnected) return;
  container.scrollTop = maxScroll();
  scrollTo(Math.ceil(maxScroll() / QUEUE_ITEM_HEIGHT));
}
watch([normalizedTerm, () => filteredQueue.value.length], ([term], [prevTerm]) => {
  if (term !== prevTerm) { void resetListScroll(); return; }
  void clampListScroll();
});
const topItems = computed(() => filteredQueue.value.filter(item => item.priority === 'GLOBAL_TOP'));
const userGroups = computed(() => {
  const groups = new Map();
  for (const item of filteredQueue.value) {
    if (item.priority === 'GLOBAL_TOP') continue;
    const { token, name } = item.enqueuedBy;
    if (!groups.has(token)) groups.set(token, { token, name, items: [] });
    groups.get(token).items.push(item);
  }
  return Array.from(groups.values(), group => ({
    ...group,
    items: group.items.sort((a, b) => Number(b.priority === 'USER_TOP') - Number(a.priority === 'USER_TOP'))
  }));
});

const expandedUsers = ref({});
function toggleUser(token) { expandedUsers.value[token] = !expandedUsers.value[token]; }
</script>

<style scoped>
@media (prefers-reduced-motion: reduce) {
  .group-chevron, .queue-group, .queue-group-toggle, .chat-entry, .chat-chevron { transition: none; }
  .chat-entry:hover .chat-chevron, .chat-entry:focus-visible .chat-chevron { transform: none; }
}
</style>
