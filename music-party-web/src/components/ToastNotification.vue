<template>
  <TransitionGroup tag="div"
      enter-active-class="motion-safe:transition motion-safe:duration-200"
      enter-from-class="-translate-y-1 opacity-0"
      leave-active-class="motion-safe:transition motion-safe:duration-150"
      leave-to-class="-translate-y-1 opacity-0"
      class="room-toasts pointer-events-none fixed inset-x-4 top-14 z-[150] flex flex-col items-center gap-2"
      aria-live="polite">
    <div v-for="toast in toastStore.toasts" :key="toast.id"
         class="room-glass pointer-events-auto flex w-full max-w-sm items-start gap-3 rounded-2xl px-4 py-3 text-content">
      <component :is="appearance(toast.type).icon" class="mt-0.5 size-4 shrink-0" :class="appearance(toast.type).color" />
      <div class="min-w-0 flex-1 text-left">
        <div class="text-sm font-semibold text-title">{{ Object.hasOwn(titles, toast.title) ? titles[toast.title] : toast.title }}</div>
        <div v-if="toast.message" class="mt-1 break-words text-xs leading-relaxed text-muted">{{ toast.message }}</div>
      </div>
      <button type="button" class="room-icon -my-1.5 -mr-1.5" aria-label="关闭通知" @click="toastStore.remove(toast.id)">
        <X class="size-4" />
      </button>
    </div>
  </TransitionGroup>
</template>

<script setup>
import { useToastStore } from '../stores/toast';
import { CheckCircle, AlertCircle, Info, AlertTriangle, X } from 'lucide-vue-next';

const toastStore = useToastStore();
const titles = {
  ADD: '加入队列', SKIP: '切歌', PLAY: '继续播放', PAUSE: '暂停播放', SEEK: '调整进度',
  SUCCESS: '操作成功', WARNING: '请注意', ERROR: '操作失败', INFO: '提示', 'SYSTEM NOTICE': '系统提示'
};
const types = {
  success: { icon: CheckCircle, color: 'text-live-ink' },
  error: { icon: AlertCircle, color: 'text-danger-ink' },
  warn: { icon: AlertTriangle, color: 'text-room-like-ink' },
  info: { icon: Info, color: 'text-sync-ink' }
};
const appearance = (type) => types[type === 'warning' ? 'warn' : type] || types.info;
</script>
