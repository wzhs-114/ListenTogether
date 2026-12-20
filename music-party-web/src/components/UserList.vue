<template>
  <div class="p-4">
    <div class="mb-3 flex items-center gap-2 text-xs text-muted" role="status">
      <span v-if="!player.roomStateReady" class="text-accent-ink">正在重连，恢复后会自动同步房间进度</span>
      <template v-else>
        <span class="size-1.5 shrink-0 rounded-full bg-live" aria-hidden="true"></span>
        <span class="tabular-nums">{{ userStore.onlineUsers.length }} 人在线</span>
        <span v-if="userStore.reconnectingCount" class="text-accent-ink tabular-nums">· {{ userStore.reconnectingCount }} 人正在重连</span>
      </template>
    </div>
    <ul class="space-y-1">
      <li v-for="member in members" :key="member.token"
          class="group flex items-center gap-3 rounded-xl border px-2.5 py-2.5 transition-colors"
          :class="member.token === requesterId ? 'border-accent/25 bg-accent/10' : 'border-transparent hover:border-line hover:bg-surface-2/60'">
        <MemberAvatar :name="member.name" :requesting="member.token === requesterId"
                      :liked="player.nowPlaying?.likedUserIds?.includes(member.token)" class="size-8 text-xs" />
        <div v-if="member.self" id="tutorial-rename" class="min-w-0 flex-1">
          <div class="flex items-center gap-1">
            <input v-model="newName" aria-label="修改我的房间称呼" maxlength="20" autocomplete="nickname"
                   class="min-w-0 w-full rounded-lg border border-transparent bg-transparent px-2 py-1 text-sm font-semibold text-title transition-colors hover:border-line focus:border-line-strong focus:bg-surface"
                   @blur="doRename" @keydown.enter.prevent="$event.target.blur()" />
            <Pencil class="size-3 shrink-0 text-muted transition-colors group-hover:text-accent-ink group-focus-within:text-accent-ink" aria-hidden="true" />
          </div>
          <span class="pl-2 text-[11px] text-muted">你 · 点击修改称呼</span>
        </div>
        <span v-else class="min-w-0 flex-1 truncate text-sm font-medium text-title" :title="member.name">{{ member.name }}</span>
        <span v-if="member.reconnecting" class="shrink-0 rounded-full bg-accent/10 px-2 py-1 text-[11px] font-medium text-accent-ink">正在重连</span>
        <span v-else-if="member.token === requesterId" class="flex shrink-0 items-center gap-1.5 text-[11px] font-medium text-accent-ink">
          <span class="member-wave flex h-3 items-end gap-0.5" :class="{ 'is-playing': !player.isPaused }" aria-hidden="true"><i></i><i></i><i></i></span>
          {{ player.isPaused ? '当前点歌人' : '正在点播' }}
        </span>
      </li>
    </ul>
    <p v-if="nameError" class="mt-2 flex items-start gap-1.5 rounded-lg border border-danger-ink/30 bg-danger-ink/5 px-2 py-1.5 text-xs leading-relaxed text-danger-ink" role="alert">
      <AlertCircle class="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />{{ nameError }}
    </p>
    <div v-if="player.streamListenerCount > 0" class="mt-4 flex items-center gap-2 border-t border-line pt-3 text-xs text-muted">
      <Radio class="size-4 shrink-0 text-live-ink" aria-hidden="true" />
      <span><span class="tabular-nums text-content">{{ player.streamListenerCount }}</span> 位直播听众</span>
    </div>
  </div>
</template>

<script setup>
import { computed, ref, watch } from 'vue';
import { AlertCircle, Pencil, Radio } from 'lucide-vue-next';
import { useUserStore } from '../stores/user';
import { usePlayerStore } from '../stores/player';
import { normalizeNicknameForServer } from '../utils/preferredNickname.js';
import MemberAvatar from './MemberAvatar.vue';

const userStore = useUserStore();
const player = usePlayerStore();
const me = computed(() => userStore.currentUser);
const requesterId = computed(() => player.nowPlaying?.enqueuedById);
const members = computed(() => [
  { token: userStore.userToken, name: me.value.name, self: true },
  ...userStore.roomMembers.filter(user => user.token !== userStore.userToken)
]);
const newName = ref(me.value.name);
const nameError = ref('');

watch(() => me.value.name, name => { newName.value = name; });
watch(newName, () => { nameError.value = ''; });

function doRename() {
  const typed = newName.value.trim();
  if (typed === me.value.name) return;
  const name = normalizeNicknameForServer(typed);
  if (!name) {
    nameError.value = '请输入有效称呼，不要以 Guest 或「游客」开头。';
    return;
  }
  player.renameUser(name);
}
</script>

<style scoped>
.member-wave i { width: 2px; border-radius: 999px; background: currentColor; height: 60%; transform-origin: bottom; }
.member-wave i:nth-child(2) { height: 100%; }
.member-wave i:nth-child(3) { height: 42%; }
@media (prefers-reduced-motion: no-preference) {
  .member-wave.is-playing i { animation: member-wave 850ms ease-in-out infinite alternate; }
  .member-wave i:nth-child(2) { animation-delay: -300ms; }
  .member-wave i:nth-child(3) { animation-delay: -600ms; }
}
@keyframes member-wave { from { transform: scaleY(0.45); } to { transform: scaleY(1); } }
</style>
