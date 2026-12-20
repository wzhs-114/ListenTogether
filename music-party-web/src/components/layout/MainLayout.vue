<script setup>
import { computed, onMounted, watch } from 'vue';
import { X, Minimize2, Maximize2, Volume2, Settings, Plus, Users, Headphones, Music2 } from 'lucide-vue-next';
import UserList from '../UserList.vue';
import QueueList from '../QueueList.vue';
import CoverImage from '../CoverImage.vue';
import RoomBrand from '../RoomBrand.vue';
import MemberAvatar from '../MemberAvatar.vue';
import { useUserStore } from '../../stores/user';
import { useUiStore } from '../../stores/ui';
import { usePlayerStore } from '../../stores/player';
import { useSettingsStore } from '../../stores/settings';
import { getCoverProxyUrl } from '../../utils/cover';

const userStore = useUserStore();
const uiStore = useUiStore();
const playerStore = usePlayerStore();
const settings = useSettingsStore();

const requesterId = computed(() => playerStore.nowPlaying?.enqueuedById);
const friends = computed(() => {
  const users = userStore.roomMembers;
  const requester = users.find(user => user.token === requesterId.value);
  return (requester ? [requester, ...users.filter(user => user !== requester)] : users).slice(0, 5);
});
const customAuthor = computed(() => {
  const name = uiStore.authorName?.trim();
  return name && !/^(thornex|pluviiter)$/i.test(name) ? name : '';
});

onMounted(() => uiStore.fetchConfig());
watch(() => settings.isImmersive, () => uiStore.closeDrawer());
</script>

<template>
  <div class="h-[100dvh] w-full flex flex-col relative overflow-hidden"
       :class="settings.isImmersive ? 'immersive-root' : uiStore.isLiteMode ? 'bg-canvas' : ['standard-room', { 'cover-tint': settings.coverTint && playerStore.nowPlaying }]">
    <header v-if="!uiStore.isLiteMode && !settings.isImmersive"
            class="room-header relative z-50 flex h-12 shrink-0 items-center justify-between gap-2 px-2.5 sm:px-[4vw]">
      <div class="room-brand-space flex min-w-0 flex-1 items-center gap-3">
        <RoomBrand />
        <span v-if="customAuthor" class="hidden max-w-28 truncate border-l border-line pl-3 text-xs text-muted 2xl:inline">{{ customAuthor }}</span>
      </div>
      <div class="flex shrink-0 items-center gap-0.5 sm:gap-2">
        <button id="tutorial-rename-mobile" type="button"
                class="flex h-8 items-center gap-2 rounded-full bg-surface-2 px-2 text-xs font-medium text-content hover:bg-surface-3 sm:px-3"
                :aria-expanded="uiStore.activeDrawer === 'users'" title="在线成员" @click="uiStore.toggleDrawer('users')">
          <span v-if="friends.length" class="hidden items-center -space-x-1.5 lg:flex">
            <MemberAvatar v-for="user in friends" :key="user.token" :name="user.name" class="size-[22px] border border-surface text-[10px]"
                          :class="{ 'opacity-60': user.reconnecting }"
                          :requesting="user.token === requesterId"
                          :liked="playerStore.nowPlaying?.likedUserIds?.includes(user.token)" />
          </span>
          <Users class="size-4 lg:hidden" :class="{ 'max-sm:hidden': userStore.reconnectingCount || !playerStore.roomStateReady }" aria-hidden="true" />
          <span class="tabular-nums whitespace-nowrap" aria-live="polite">
            <span v-if="!playerStore.roomStateReady && friends.length" class="text-accent-ink">正在重连</span>
            <span v-else-if="userStore.reconnectingCount" class="text-accent-ink"><span class="hidden sm:inline">{{ userStore.reconnectingCount }} 人</span>正在重连</span>
            <template v-else>{{ userStore.onlineUsers.length }}<span class="sr-only sm:not-sr-only"> 人在线</span></template>
          </span>
          <span v-if="playerStore.streamListenerCount > 0" class="sr-only border-l border-line pl-2 text-muted xl:not-sr-only">
            {{ playerStore.streamListenerCount }} 位直播听众
          </span>
        </button>
        <button id="tutorial-search" type="button" class="room-primary min-h-8 gap-1 px-2.5 text-xs sm:px-3"
                aria-label="+ 点一首歌" title="点一首歌" @click="uiStore.openSearch()">
          <Plus class="size-4" aria-hidden="true" /><span class="hidden sm:inline">点一首歌</span>
        </button>
        <button id="tutorial-immersive" type="button" class="room-icon" title="沉浸播放" aria-label="沉浸播放"
                @click="settings.setImmersive(!settings.isImmersive)"><Headphones class="size-4" /></button>
        <button type="button" class="room-icon" title="精简模式" aria-label="精简模式"
                @click="uiStore.toggleLiteMode"><Minimize2 class="size-4" /></button>
        <button type="button" class="room-icon" title="设置" aria-label="打开设置"
                @click="settings.openSettings('personal')"><Settings class="size-4" /></button>
      </div>
    </header>

    <!-- 沉浸舞台依旧独占播放窗，不参与普通模式的两栏布局。 -->
    <div v-if="!uiStore.isLiteMode || settings.isImmersive"
         :class="settings.isImmersive ? 'absolute inset-0' : 'relative flex min-h-0 flex-1 overflow-hidden'">
      <main :class="settings.isImmersive ? 'absolute inset-0 z-10' : 'relative z-10 flex min-w-0 flex-1 flex-col overflow-hidden'">
        <slot></slot>
      </main>
      <aside v-if="!settings.isImmersive" class="room-queue hidden shrink-0 overflow-hidden lg:block">
        <QueueList />
      </aside>
    </div>

    <div v-else class="room-entry flex min-h-0 flex-1 items-center justify-center overflow-y-auto p-4 sm:p-6">
      <section class="room-glass my-auto w-full max-w-lg rounded-2xl p-6 sm:p-8" aria-labelledby="lite-heading">
        <h1 id="lite-heading" class="mb-5 flex items-center gap-2 text-sm font-semibold text-muted">
          <Headphones class="size-4 text-accent-ink" /> 精简模式
        </h1>
        <div class="flex items-center gap-4">
          <div class="grid size-20 shrink-0 place-items-center overflow-hidden rounded-xl bg-surface-2 text-muted sm:size-24">
            <CoverImage v-if="playerStore.nowPlaying" :src="playerStore.nowPlaying.music.coverUrl"
                        :fallback-src="getCoverProxyUrl(playerStore.nowPlaying.music)" class="size-full object-cover" />
            <Music2 v-else class="size-7" />
          </div>
          <div class="min-w-0">
            <h2 class="line-clamp-2 text-xl font-bold leading-tight text-title sm:text-2xl">{{ playerStore.nowPlaying?.music.name || '等待点歌开场…' }}</h2>
            <p v-if="playerStore.nowPlaying" class="mt-1 truncate text-sm text-muted">{{ playerStore.nowPlaying.music.artists.join(' / ') }}</p>
          </div>
        </div>
        <div class="mt-6 border-t border-line pt-4">
          <label for="lite-volume" class="flex justify-between text-sm text-content">
            <span>音量</span><span class="tabular-nums">{{ Math.round(uiStore.volume * 100) }}%</span>
          </label>
          <div class="mt-2 flex items-center gap-3">
            <Volume2 class="size-4 shrink-0 text-muted" />
            <input id="lite-volume" :value="uiStore.volume" @input="uiStore.setVolume($event.target.value)" type="range" min="0" max="1" step="0.01"
                   class="w-full cursor-pointer accent-accent-ink" />
          </div>
        </div>
        <label class="mt-5 flex cursor-pointer items-center gap-2 text-sm text-content">
          <input v-model="uiStore.autoLiteMode" type="checkbox" class="peer sr-only" />
          <span class="relative h-5 w-9 rounded-full bg-line-strong peer-checked:bg-accent peer-focus-visible:outline peer-focus-visible:outline-2 peer-focus-visible:outline-accent-ink">
            <span class="absolute left-0.5 top-0.5 size-4 rounded-full bg-surface shadow-sm"
                  :class="{ 'translate-x-4': uiStore.autoLiteMode }"></span>
          </span>
          后台暂停画面更新
        </label>
        <button type="button" class="room-secondary mt-6 w-full gap-2" @click="uiStore.toggleLiteMode">
          <Maximize2 class="size-4" /> 退出精简模式
        </button>
      </section>
    </div>

    <div :class="settings.isImmersive ? 'absolute inset-x-0 bottom-0 z-40' : ''">
      <slot v-if="!uiStore.isLiteMode || settings.isImmersive" name="player"></slot>
    </div>

    <Transition name="slide-fade">
      <div v-if="uiStore.activeDrawer" class="room-modal-inset absolute inset-0 z-[80] flex" @keydown.esc="uiStore.closeDrawer()">
        <div class="flex-1 bg-scrim/35 backdrop-blur-[2px]" @click="uiStore.closeDrawer()"></div>
        <section class="flex h-full w-[340px] max-w-[90vw] flex-col border-l border-line bg-surface shadow-2xl"
                 role="dialog" aria-modal="true" aria-labelledby="drawer-heading">
          <header class="flex shrink-0 items-center justify-between border-b border-line px-4 py-2.5">
            <h2 id="drawer-heading" class="text-sm font-semibold text-title">{{ uiStore.activeDrawer === 'queue' ? '播放队列' : '在线成员' }}</h2>
            <button type="button" class="room-icon" aria-label="关闭列表" @click="uiStore.closeDrawer()"><X class="size-4" /></button>
          </header>
          <div class="min-h-0 flex-1 overflow-y-auto">
            <QueueList v-if="uiStore.activeDrawer === 'queue'" in-drawer />
            <UserList v-else />
          </div>
        </section>
      </div>
    </Transition>
  </div>
</template>

<style scoped>
.standard-room {
  background-color: rgb(var(--mp-bg));
  background-image: linear-gradient(135deg, rgb(var(--mp-surface)), transparent 80%);
}
.standard-room.cover-tint {
  --mp-muted: 70 82 102;
  --wash-left: .72;
  --wash-right: .44;
  background-image:
    radial-gradient(70% 96% at 14% 35%, rgb(var(--mp-scene-left, var(--mp-bg)) / var(--wash-left)), transparent 94%),
    radial-gradient(66% 98% at 66% 61%, rgb(var(--mp-scene-right, var(--mp-bg)) / var(--wash-right)), transparent);
}
html[data-theme="dark"] .standard-room.cover-tint {
  --mp-muted: 181 190 210;
  --wash-left: .68;
  --wash-right: .46;
}
@media (min-width: 900px) {
  .standard-room {
    --room-tool-size: 2rem;
    --room-right-inset: min(4vw, 52px);
  }
  /* The native maximise button is centred 8 + 40 + 2 + 20px from the right. */
  html.mp-window-chrome-inset .standard-room {
    --room-right-inset: calc(70px - var(--room-tool-size) / 2);
  }
  .room-header { padding-right: var(--room-right-inset); }
  .room-header .room-icon { width: var(--room-tool-size); height: var(--room-tool-size); }
}
.room-queue {
  width: clamp(250px, 23vw, 370px);
  margin: 14px var(--room-right-inset) 22px 0;
  background: rgb(var(--mp-surface) / .55);
  border: 1px solid rgb(var(--mp-title) / .11);
  border-radius: 22px;
}
@media (min-width: 900px) and (min-height: 620px) {
  .room-header { margin-block: 14px; }
  .room-header .room-primary { height: 38px; padding-inline: 18px; font-size: 14px; }
  .standard-room { --room-tool-size: 36px; }
  #tutorial-rename-mobile { background: transparent; font-size: 13px; }
  #tutorial-rename-mobile:hover { background: rgb(var(--mp-surface) / .65); }
}
/*  immersive-root uses scene base */
.immersive-root {
  background-color: rgb(var(--mp-bg));
  background-color: var(--console-base, rgb(var(--mp-bg)));
}

.room-brand-space { container: brand / inline-size; }
@container brand (max-width: 235px) {
  .room-brand-space :deep(.room-brand-badge) { display: none; }
}
@container brand (max-width: 180px) {
  .room-brand-space :deep(.room-wordmark) { font-size: 14px; }
}
@container brand (max-width: 139px) {
  .room-brand-space :deep(.room-wordmark) { display: none; }
  .room-brand-space :deep(.room-brand-badge) { display: inline; }
}
@container brand (max-width: 86px) {
  .room-brand-space :deep(.room-brand-badge) { display: none; }
}
.slide-fade-enter-active, .slide-fade-leave-active { transition: opacity 180ms ease, transform 180ms ease; }
.slide-fade-enter-from, .slide-fade-leave-to { transform: translateX(8px); opacity: 0; }
@media (prefers-reduced-motion: reduce) {
  .slide-fade-enter-active, .slide-fade-leave-active { transition: none; }
}
</style>
