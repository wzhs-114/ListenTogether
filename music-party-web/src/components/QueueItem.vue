<template>
  <div class="px-0.5 pb-2">
    <div class="queue-row group relative flex h-14 items-center gap-2 overflow-hidden rounded-xl border px-2.5"
         :class="index === 0 || isFmMarker ? 'border-accent/25 bg-accent/10' : 'border-line/60 bg-surface-2/65 hover:bg-surface-2'">
      <span v-if="index !== undefined" class="w-5 shrink-0 text-center text-[11px] tabular-nums"
            :class="index === 0 ? 'font-semibold text-accent-ink' : 'text-muted'">{{ String(index + 1).padStart(2, '0') }}</span>
      <span v-else class="size-1.5 shrink-0 rounded-full bg-line-strong" aria-hidden="true"></span>

      <div class="min-w-0 flex-1">
        <div class="flex min-w-0 items-center gap-1.5">
          <span class="truncate text-sm font-semibold text-title" :title="item.music.name">{{ item.music.name }}</span>
          <span v-if="item.music.platform === 'bilibili'" class="shrink-0 rounded-full bg-surface-3 px-1.5 text-[10px] font-medium text-content">B站</span>
          <span v-else-if="isFmMarker" class="shrink-0 rounded-full bg-accent/15 px-1.5 text-[10px] text-accent-ink">电台</span>
          <Pin v-if="priorityLabel" class="size-3 shrink-0 text-accent-ink" :aria-label="priorityLabel" role="img"><title>{{ priorityLabel }}</title></Pin>
        </div>
        <div class="mt-0.5 flex min-w-0 items-center gap-1.5 text-xs">
          <span v-if="failure" class="max-w-full shrink-0 truncate text-danger-ink" :title="failure.title">{{ failure.label }}</span>
          <span v-else-if="item.status === 'DOWNLOADING' || item.status === 'PENDING'" class="shrink-0 text-sync-ink">缓存准备中…</span>
          <span class="truncate text-muted">{{ item.music.artists?.join(' / ') }}</span>
        </div>
      </div>

      <span class="max-w-[47%] shrink-0 truncate rounded-full px-2 py-0.5 text-[11px] font-medium"
            :class="index === 0 ? 'bg-accent/15 text-accent-ink' : 'bg-surface-3 text-content'" :title="requesterLabel">
        {{ requesterLabel }}
      </span>

      <div v-if="!userStore.isGuest && !isFmMarker" class="queue-actions absolute inset-y-0 right-0 flex items-center gap-0.5 bg-surface px-1.5 shadow-sm">
        <button type="button" class="room-icon" title="置顶" :aria-label="`置顶 ${item.music.name}`" @click="player.topSong(item.queueId)"><ArrowUpToLine class="size-4" /></button>
        <button type="button" class="room-icon hover:text-danger-ink" title="删除" :aria-label="`删除 ${item.music.name}`" @click="player.removeSong(item.queueId)"><Trash2 class="size-4" /></button>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed } from 'vue';
import { ArrowUpToLine, Pin, Trash2 } from 'lucide-vue-next';
import { usePlayerStore } from '../stores/player';
import { useUserStore } from '../stores/user';
import { queueFailurePresentation } from '../utils/playerEventPresentation.js';

const props = defineProps({
  item: { type: Object, required: true },
  index: { type: Number, default: undefined }
});
const player = usePlayerStore();
const userStore = useUserStore();
const failure = computed(() => queueFailurePresentation(props.item));
const isFmMarker = computed(() => props.item.music.platform === 'netease-fm');
const requesterLabel = computed(() => {
  const { token, name } = props.item.enqueuedBy;
  const requester = isFmMarker.value ? '私人电台' : `${userStore.resolveName(token, name)} 点的`;
  return props.index === 0 ? `下一首 · ${requester}` : requester;
});
const priorityLabel = computed(() => ({ GLOBAL_TOP: '全局置顶', USER_TOP: '个人置顶' })[props.item.priority]);
</script>

<style scoped>
.queue-actions { opacity: 0; pointer-events: none; transition: opacity 140ms ease; }
.queue-row:hover .queue-actions, .queue-row:focus-within .queue-actions { opacity: 1; pointer-events: auto; }
@media (hover: none) {
  .queue-actions { position: static; opacity: 1; pointer-events: auto; padding: 0; background: transparent; box-shadow: none; }
  .queue-actions button { width: 1.5rem; }
}
@media (prefers-reduced-motion: reduce) {
  .queue-actions { transition: none; }
}
</style>
