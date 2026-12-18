<script setup>
import { ref, computed, onMounted, onUnmounted, nextTick } from 'vue';
import { SunMoon, Monitor, Sun, Moon, ChevronDown, CirclePlay, Check } from 'lucide-vue-next';

const modes = {
  clock: { title: '自动昼夜', icon: SunMoon },
  system: { title: '跟随系统', icon: Monitor },
  light: { title: '固定晨光', icon: Sun },
  dark: { title: '固定夜色', icon: Moon }
};
const key = 'listen-together.launcher.theme';
const media = window.matchMedia('(prefers-color-scheme: dark)');
const mode = ref('clock');
try {
  const saved = localStorage.getItem(key);
  if (Object.hasOwn(modes, saved)) mode.value = saved;
} catch { /* Session-only choice if storage is unavailable. */ }

const tool = ref(null), toggle = ref(null), open = ref(false);
const trial = ref(''), dark = ref(false);
const current = computed(() => modes[mode.value]);
let timer, endTrial, endTransition;
function apply() {
  clearTimeout(timer);
  const now = new Date();
  const hour = now.getHours();
  dark.value = trial.value ? trial.value === 'dark'
    : mode.value === 'system' ? media.matches
    : mode.value === 'clock' ? hour < 7 || hour >= 19 : mode.value === 'dark';
  const root = document.documentElement;
  const theme = dark.value ? 'dark' : 'light';
  if (root.dataset.theme && root.dataset.theme !== theme) {
    clearTimeout(endTransition);
    root.classList.add('coast-shift');
    endTransition = setTimeout(() => root.classList.remove('coast-shift'), 1550);
  }
  root.dataset.theme = theme;
  if (mode.value === 'clock' && !document.hidden) {
    const boundary = new Date(now);
    boundary.setHours(hour < 7 ? 7 : hour < 19 ? 19 : 31, 0, 0, 0);
    // Re-evaluate after clock or timezone changes as well as at each boundary.
    timer = setTimeout(apply, Math.max(20, Math.min(60000, boundary - now)));
  }
}
function close() {
  open.value = false;
  toggle.value?.focus({ preventScroll: true });
}
function stop() {
  clearTimeout(endTrial);
  trial.value = '';
  apply();
}
function choose(value) {
  mode.value = value;
  try { localStorage.setItem(key, value); } catch { /* session only */ }
  stop();
  close();
}
function preview() {
  close();
  trial.value = dark.value ? 'light' : 'dark';
  apply();
  endTrial = setTimeout(stop, 6000);
}
function expand() {
  if (open.value) return close();
  if (trial.value) stop();
  open.value = true;
  nextTick(() => tool.value.querySelector('[aria-pressed="true"]')?.focus({ preventScroll: true }));
}
function outside(e) {
  if (!tool.value?.contains(e.target)) open.value = false;
}
function resume() {
  if (document.hidden) { open.value = false; stop(); }
  else apply();
}
function escape(e) {
  if (e.key === 'Escape' && (open.value || trial.value)) {
    if (trial.value) stop();
    close();
  }
}
apply();
const listeners = [[media, 'change', apply], [window, 'focus', apply], [window, 'pageshow', apply],
  [document, 'visibilitychange', resume], [document, 'pointerdown', outside], [document, 'focusin', outside],
  [document, 'keydown', escape]];
onMounted(() => {
  for (const [target, name, fn] of listeners) target.addEventListener(name, fn);
});
onUnmounted(() => {
  clearTimeout(timer); clearTimeout(endTrial); clearTimeout(endTransition);
  document.documentElement.classList.remove('coast-shift');
  for (const [target, name, fn] of listeners) target.removeEventListener(name, fn);
});
</script>

<template>
  <div ref="tool" class="day-tool">
    <button ref="toggle" class="tool" aria-controls="day-menu" :aria-expanded="open"
            :aria-label="'启动器外观，' + current.title" @click="expand">
      <component :is="current.icon" :size="18" />{{ current.title }}<ChevronDown :size="13" />
    </button>
    <section v-show="open" id="day-menu" aria-label="启动器外观">
      <h3>启动器外观</h3>
      <button v-for="id in ['clock','system']" :key="id" :aria-pressed="mode === id" @click="choose(id)">
        <component :is="modes[id].icon" :size="17" />
        <span>{{ modes[id].title }}<small v-if="id === 'clock'">07:00 晨光　19:00 夜色</small></span>
        <Check v-if="mode === id" :size="17" />
      </button>
      <div class="day-previews">
        <button v-for="id in ['light','dark']" :key="id" :aria-pressed="mode === id" @click="choose(id)">
          <i :class="'coast-' + id" /><span>{{ modes[id].title }}</span><Check v-if="mode === id" :size="15" />
        </button>
      </div>
      <button class="try-day" @click="preview"><CirclePlay :size="17" />{{ dark ? '预览日出' : '预览日落' }}</button>
    </section>
    <button v-if="trial" class="end-preview" @click="stop">
      {{ dark ? '19:00　夜色' : '07:00　晨光' }} <b>结束预览</b>
    </button>
  </div>
</template>

<style scoped>
.day-tool { position: relative; }
#day-menu { position: absolute; right: 0; top: calc(100% + 10px); width: 285px; border-radius: 20px;
  padding: 15px 12px 10px; background: rgb(var(--mp-surface) / .98); border: 1px solid rgb(var(--mp-line));
  box-shadow: 0 16px 52px #17122e25; }
#day-menu h3 { font-size: 13px; margin: 0 11px 10px; color: rgb(var(--mp-muted)); }
#day-menu button { display: flex; align-items:center; gap:11px; padding:11px; width:100%; border-radius:12px; text-align:left; font-weight:550; }
#day-menu span { flex: 1; }
#day-menu button:hover { background:rgb(var(--mp-surface-2)); }
#day-menu button[aria-pressed=true] { background:rgb(var(--mp-accent) / .11); color:rgb(var(--mp-accent-ink)); }
small { display:block; font-size:12px; color:rgb(var(--mp-muted)); margin-top:2px; }
.day-previews { display:grid; grid-template-columns:1fr 1fr; gap:5px; margin:3px 0 10px }
#day-menu .day-previews button { flex-wrap:wrap; padding:6px; font-size:13px; gap:7px; }
.day-previews i { width:100%; height:60px; background-size:cover; background-position:center bottom; border-radius:8px; }
#day-menu .try-day { justify-content:center; padding-bottom:6px; border-top:1px solid rgb(var(--mp-line)); border-radius:0 0 9px 9px; font-size:13px; }
.end-preview { position:fixed; bottom:12px; left:50%; transform:translateX(-50%); border-radius:24px;
  background:rgb(var(--mp-surface)); box-shadow:0 6px 24px #0002; padding:9px 16px; font-size:13px; }
.end-preview b { margin-left:8px; color:rgb(var(--mp-accent-ink)); }
</style>
