<template>
  <div class="px-0.5 pb-2">
    <div class="queue-row group relative flex h-14 items-center gap-2 overflow-hidden rounded-xl border px-2.5"
         :class="rowClass">
      <span v-if="isNextUp" class="pointer-events-none absolute inset-y-2 left-0 w-0.5 rounded-full bg-accent" aria-hidden="true"></span>
      <span v-if="index !== undefined" class="w-5 shrink-0 text-center text-[11px] tabular-nums"
            :class="index === 0 ? 'font-semibold text-accent-ink' : 'text-muted'">{{ String(index + 1).padStart(2, '0') }}</span>
      <span v-else class="size-1.5 shrink-0 rounded-full bg-line-strong" aria-hidden="true"></span>

      <div class="queue-main min-w-0 flex-1">
        <div class="flex min-w-0 items-center gap-1.5">
          <span v-if="isNextUp" class="queue-next shrink-0 rounded-full bg-accent/15 px-1.5 text-[10px] font-semibold leading-4 text-accent-ink">下一首</span>
          <span class="min-w-0 truncate text-sm font-semibold text-title" :title="item.music.name">{{ item.music.name }}</span>
          <span v-if="item.music.platform === 'bilibili'" class="shrink-0 rounded-full bg-surface-3 px-1.5 text-[10px] font-medium text-content">B站</span>
          <span v-else-if="isFmMarker" class="shrink-0 rounded-full bg-accent/15 px-1.5 text-[10px] text-accent-ink">电台</span>
          <Pin v-if="priorityLabel" class="size-3 shrink-0 text-accent-ink" :aria-label="priorityLabel" role="img"><title>{{ priorityLabel }}</title></Pin>
        </div>
        <div class="mt-0.5 flex min-w-0 items-center gap-1.5 text-xs">
          <span v-if="failure" class="min-w-0 shrink truncate text-danger-ink" :title="failure.title"><span class="mr-1 inline-block size-1.5 rounded-full bg-danger-ink align-middle" aria-hidden="true"></span>{{ failure.label }}</span>
          <span v-else-if="item.status === 'DOWNLOADING' || item.status === 'PENDING'" class="flex shrink-0 items-center gap-1 text-sync-ink">
            <span class="queue-status-dot size-1.5 shrink-0 rounded-full bg-sync-ink" aria-hidden="true"></span>缓存准备中…
          </span>
          <span class="min-w-0 shrink truncate text-muted">{{ item.music.artists?.join(' / ') }}</span>
        </div>
      </div>

      <span class="queue-requester shrink-0 truncate rounded-full px-2 py-0.5 text-[11px] font-medium"
            :class="isNextUp ? 'max-w-[34%] bg-accent/15 text-accent-ink' : 'max-w-[47%] bg-surface-3 text-content'" :title="requesterLabel">
        {{ requesterLabel }}
      </span>

      <div v-if="hasActions" class="queue-actions absolute inset-y-0 right-0 flex items-center gap-0.5">
        <button type="button" class="queue-action room-icon" title="置顶" :aria-label="`置顶 ${item.music.name}`" @click="player.topSong(item.queueId)"><ArrowUpToLine class="size-4" /></button>
        <button type="button" class="queue-action room-icon hover:text-danger-ink" title="删除" :aria-label="`删除 ${item.music.name}`" @click="player.removeSong(item.queueId)"><Trash2 class="size-4" /></button>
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
const isNextUp = computed(() => props.index === 0);
// 游客与电台行没有操作栏，悬停/聚焦时不能让点歌人标签淡出。
const hasActions = computed(() => !userStore.isGuest && !isFmMarker.value);
const rowClass = computed(() => {
  const tone = isNextUp.value || isFmMarker.value
    ? 'border-accent/30 bg-accent/10'
    : failure.value
      ? 'border-danger-ink/35 bg-surface-2/65 hover:bg-surface-2'
      : 'border-line/60 bg-surface-2/65 hover:bg-surface-2';
  return hasActions.value ? `${tone} has-actions` : tone;
});
const requesterLabel = computed(() => {
  const { token, name } = props.item.enqueuedBy;
  return isFmMarker.value ? '私人电台' : `${userStore.resolveName(token, name)} 点的`;
});
const priorityLabel = computed(() => ({ GLOBAL_TOP: '全局置顶', USER_TOP: '个人置顶' })[props.item.priority]);
</script>

<style scoped>
/* 浮动操作栏：左侧羽化渐变遮罩，悬停或键盘聚焦时滑入；点歌人胶囊同步淡出让位，按钮不再压字。 */
.queue-actions {
  padding-left: 1.75rem;
  padding-right: 0.375rem;
  background: linear-gradient(to left, rgb(var(--mp-surface)) 0%, rgb(var(--mp-surface) / 0.92) 55%, rgb(var(--mp-surface) / 0) 100%);
  opacity: 0;
  transform: translateX(0.375rem);
  pointer-events: none;
  transition: opacity 180ms ease, transform 180ms ease;
}
.queue-row:hover .queue-actions, .queue-row:focus-within .queue-actions { opacity: 1; transform: translateX(0); pointer-events: auto; }
.queue-requester { transition: opacity 160ms ease; }
.queue-row.has-actions:hover .queue-requester, .queue-row.has-actions:focus-within .queue-requester { opacity: 0; pointer-events: none; }
.queue-action { transition: background-color 150ms ease, color 150ms ease, transform 120ms ease; }
.queue-action:active { transform: scale(0.92); }
@media (prefers-reduced-motion: no-preference) {
  .queue-status-dot { animation: queue-status-breathe 1.6s ease-in-out infinite; }
}
@keyframes queue-status-breathe {
  0%, 100% { opacity: 0.35; transform: scale(0.85); }
  50% { opacity: 1; transform: scale(1); }
}
@media (hover: none) {
  /* 触摸态：按钮常驻右下角、点歌人胶囊贴右上角，上下排布互不遮挡，也不再挤占歌名宽度。 */
  .queue-requester { align-self: flex-start; margin-top: 0.1875rem; min-width: 3.5rem; }
  .queue-actions { position: absolute; top: auto; bottom: 0.1875rem; right: 0.375rem; padding: 0; background: none; opacity: 1; transform: none; pointer-events: auto; }
  .queue-actions button { width: 1.5rem; height: 1.5rem; }
  .queue-row.has-actions:hover .queue-requester, .queue-row.has-actions:focus-within .queue-requester { opacity: 1; pointer-events: auto; }
}
@media (hover: none) and (max-width: 359px) {
  /* 320px 窄屏触摸态：收起非核心徽标、收紧点歌人胶囊，保证歌名主区不被压成 0px。 */
  .queue-next { display: none; }
  .queue-requester { max-width: 5rem; }
  .queue-main { min-width: 6rem; }
}
@media (prefers-reduced-motion: reduce) {
  .queue-actions, .queue-action, .queue-requester { transition: none; }
  .queue-actions { transform: none; }
}
</style>
