<script setup>
import { ref, onUnmounted } from 'vue';
const themes = { system: '跟随系统', light: '浅色', dark: '深色' };
const key = 'listen-together.launcher.theme';
const media = window.matchMedia('(prefers-color-scheme: dark)');
const mode = ref('system');
try {
  const saved = localStorage.getItem(key);
  if (Object.hasOwn(themes, saved)) mode.value = saved;
} catch { /* Still allow theme changes for this session. */ }
function apply() {
  document.documentElement.dataset.theme = mode.value === 'system' ? (media.matches ? 'dark' : 'light') : mode.value;
}
function cycle() {
  const modes = Object.keys(themes);
  mode.value = modes[(modes.indexOf(mode.value) + 1) % modes.length];
  apply();
  try { localStorage.setItem(key, mode.value); } catch { /* session only */ }
}
apply();
media.addEventListener('change', apply);
onUnmounted(() => media.removeEventListener('change', apply));
</script>
<template>
  <button class="tool" :aria-label="'切换主题，当前：' + themes[mode]" title="切换主题：跟随系统 / 浅色 / 深色" @click="cycle">
    <svg aria-hidden="true" viewBox="0 0 20 20" width="16" height="16"><circle cx="10" cy="10" r="7" fill="none" stroke="currentColor" stroke-width="1.6"/><path d="M10 3a7 7 0 0 1 0 14Z" fill="currentColor"/></svg>
    {{ themes[mode] }}
  </button>
</template>
