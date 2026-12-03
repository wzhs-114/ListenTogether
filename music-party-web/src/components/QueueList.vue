<template>
  <section :id="inDrawer ? undefined : 'tutorial-queue'" class="flex h-full min-h-0 flex-col" :aria-label="queueTitle">
    <header class="shrink-0 px-4 pb-3 pt-4">
      <div class="flex items-center gap-2">
        <ListMusic class="size-4 shrink-0 text-accent-ink" aria-hidden="true" />
        <h2 class="text-base font-bold tracking-tight text-title">{{ queueTitle }}</h2>
        <span class="ml-auto shrink-0 rounded-full bg-surface-2 px-2 py-1 text-xs tabular-nums text-content">{{ queue.length }} 首</span>
      </div>
      <p class="mt-1 pl-6 text-xs text-muted">{{ queueMode }}</p>
    </header>

    <div v-if="queue.length === 0" class="grid min-h-0 flex-1 place-items-center px-6 text-center">
      <div>
        <span class="mx-auto mb-3 grid size-11 place-items-center rounded-xl bg-surface-2 text-muted"><Music2 class="size-5" /></span>
        <p class="max-w-[16em] text-sm leading-relaxed text-muted">点歌单还是空的，点右上角「+ 点一首歌」开场吧</p>
      </div>
    </div>

    <div v-else-if="player.isShuffle && player.isFairShuffle" class="min-h-0 flex-1 overflow-y-auto px-3 pb-2">
      <div v-if="topItems.length" class="mb-2">
        <p class="mb-2 px-1 text-xs font-semibold text-muted">优先播放</p>
        <QueueItem v-for="item in topItems" :key="item.queueId" :item="item" />
      </div>
      <div class="space-y-2">
        <div v-for="group in userGroups" :key="group.token" class="overflow-hidden rounded-xl border border-line bg-surface-2/55">
          <button type="button" class="flex w-full items-center gap-2 p-2.5 text-left hover:bg-surface-2"
                  :aria-expanded="!!expandedUsers[group.token]" @click="toggleUser(group.token)">
            <MemberAvatar :name="group.name" class="size-8 text-xs" />
            <span class="min-w-0 flex-1 truncate text-sm font-semibold text-title">{{ userStore.resolveName(group.token, group.name) }}</span>
            <span class="shrink-0 text-xs text-muted">{{ group.items.length }} 首</span>
            <ChevronDown class="size-4 shrink-0 text-muted" :class="{ 'rotate-180': expandedUsers[group.token] }" />
          </button>
          <div v-show="expandedUsers[group.token]" class="border-t border-line px-2 pt-2">
            <QueueItem v-for="item in group.items" :key="item.queueId" :item="item" />
          </div>
        </div>
      </div>
    </div>

    <div v-else v-bind="containerProps" class="min-h-0 flex-1 overflow-y-auto px-3">
      <div v-bind="wrapperProps">
        <QueueItem v-for="{ data: item, index } in list" :key="item.queueId" :item="item" :index="index" />
      </div>
    </div>

    <div class="shrink-0 border-t border-line p-3">
      <button type="button" class="flex w-full items-center gap-3 rounded-xl px-2 py-1.5 text-left hover:bg-surface-2"
              :aria-expanded="chat.isOpen" @click="toggleChat">
        <span class="grid size-8 shrink-0 place-items-center rounded-lg bg-accent/10 text-accent-ink"><MessageCircle class="size-4" /></span>
        <span class="min-w-0 flex-1">
          <span class="block text-sm font-semibold text-title">房间聊天</span>
          <span class="block truncate text-xs text-muted">{{ latestMessage }}</span>
        </span>
        <span v-if="chat.unreadCount" class="shrink-0 rounded-full bg-accent px-1.5 text-xs font-semibold tabular-nums text-on-accent">
          {{ chat.unreadCount > 99 ? '99+' : chat.unreadCount }}
        </span>
        <ChevronRight v-else class="size-4 shrink-0 text-muted" />
      </button>
    </div>
  </section>
</template>

<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { useVirtualList } from '@vueuse/core';
import { ChevronDown, ChevronRight, ListMusic, MessageCircle, Music2 } from 'lucide-vue-next';
import { usePlayerStore } from '../stores/player';
import { useUserStore } from '../stores/user';
import { useChatStore } from '../stores/chat';
import { useUiStore } from '../stores/ui';
import { queuePeriodTitle } from '../utils/dayPeriod.js';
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

const { list, containerProps, wrapperProps } = useVirtualList(queue, { itemHeight: 64, overscan: 10 });
const topItems = computed(() => queue.value.filter(item => item.priority === 'GLOBAL_TOP'));
const userGroups = computed(() => {
  const groups = new Map();
  for (const item of queue.value) {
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
