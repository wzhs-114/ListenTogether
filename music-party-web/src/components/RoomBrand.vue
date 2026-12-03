<template>
  <div class="flex min-w-0 items-center gap-2 whitespace-nowrap">
    <span class="grid size-7 shrink-0 place-items-center rounded-lg bg-accent/15 text-accent-ink" aria-hidden="true">
      <AudioLines class="size-4" :stroke-width="2" />
    </span>
    <span class="room-wordmark text-title">ListenTogether</span>
    <span class="room-brand-badge shrink-0 rounded-full bg-accent/10 px-2 py-0.5 text-[11px] font-semibold text-accent-ink">一起听</span>
  </div>
</template>

<script setup>
import { AudioLines } from 'lucide-vue-next';
</script>
