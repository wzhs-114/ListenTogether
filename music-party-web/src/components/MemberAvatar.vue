<template>
  <span class="relative inline-grid shrink-0 place-items-center rounded-full bg-surface-3 font-semibold leading-none text-content"
        :class="requesting ? 'ring-2 ring-accent bg-accent/15 text-accent-ink' : ''" aria-hidden="true">
    {{ initial }}
    <span v-if="liked" class="absolute -bottom-1 -right-1 grid size-3.5 place-items-center rounded-full bg-surface text-room-like-ink">
      <ThumbsUp class="size-2.5 fill-room-like" :stroke-width="1.75" />
    </span>
  </span>
</template>

<script setup>
import { computed } from 'vue';
import { ThumbsUp } from 'lucide-vue-next';

const props = defineProps({
  name: { type: String, default: '' },
  requesting: Boolean,
  liked: Boolean
});
const initial = computed(() => Array.from(props.name.trim())[0]?.toLocaleUpperCase() || '·');
</script>
