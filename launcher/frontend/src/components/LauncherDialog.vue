<script setup>
import { onMounted, onBeforeUnmount, ref } from 'vue';

defineProps({ title: { type: String, required: true }, compact: Boolean });
const emit = defineEmits(['dismiss']);
const dialog = ref(null);
function outside(event) {
  const r = dialog.value.getBoundingClientRect();
  if (event.clientX < r.left || event.clientX > r.right || event.clientY < r.top || event.clientY > r.bottom) emit('dismiss');
}
onMounted(() => dialog.value.showModal());
onBeforeUnmount(() => dialog.value?.close());
</script>

<template>
  <dialog ref="dialog" :aria-label="title" class="overlay" :class="{ compact }"
          @cancel.prevent="emit('dismiss')" @click.self="outside">
    <div class="overlay-head">
      <h2>{{ title }}</h2>
      <slot name="close"><button class="small" @click="emit('dismiss')">关闭</button></slot>
    </div>
    <div class="overlay-body"><slot /></div>
    <div v-if="$slots.footer" class="overlay-foot"><slot name="footer" /></div>
  </dialog>
</template>
