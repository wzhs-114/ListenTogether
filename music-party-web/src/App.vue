<!-- src/App.vue -->
<template>
  <!-- 全局 Toast 挂载点 -->
  <ToastNotification ref="toastInstance" />

  <div class="h-screen w-full overflow-hidden font-sans">
    <AudioEngine />
    <AuthOverlay v-if="!hasStarted" :saved-name="userStore.currentUser.name" @enter="startGame" />

    <MainLayout v-if="hasStarted" v-show="!uiStore.visualsSuspended">
      <CenterConsole ref="stage" v-if="!uiStore.visualsSuspended" />
      <template #player>
        <PlayerControl :metadata-target="stage?.metadataTarget" />
      </template>
    </MainLayout>

    <template v-if="hasStarted">
      <SearchModal :isOpen="uiStore.isSearchOpen" @close="uiStore.closeSearch()" />
      <NamePromptModal />
      <ChatOverlay v-if="!uiStore.isLiteMode || settings.isImmersive" />
      <AdminAuthModal />
      <AdminDashboard />
      <SettingsModal />
    </template>
  </div>
</template>

<script setup>
import { computed, onMounted, provide, ref } from 'vue';
import { usePlayerStore } from './stores/player';
import { useUserStore } from './stores/user';
import { useUiStore } from './stores/ui';
import { useSettingsStore } from './stores/settings';
import { useToast } from './composables/useToast';
import { roomCoverKey, useRoomCover } from './composables/useRoomCover';

// Components
import MainLayout from './components/layout/MainLayout.vue';
import CenterConsole from './components/CenterConsole.vue';
import PlayerControl from './components/PlayerControl.vue';
import AudioEngine from './components/AudioEngine.vue';
import AuthOverlay from './components/AuthOverlay.vue';
import SearchModal from './components/SearchModal.vue';
import NamePromptModal from './components/NamePromptModal.vue';
import ChatOverlay from './components/ChatOverlay.vue';
import ToastNotification from './components/ToastNotification.vue';
import AdminAuthModal from './components/AdminAuthModal.vue';
import AdminDashboard from './components/AdminDashboard.vue';
import SettingsModal from './components/SettingsModal.vue';
import { isDevPreviewRequested } from './utils/devPreview';

const player = usePlayerStore();
const stage = ref(null);
const userStore = useUserStore();
const uiStore = useUiStore();
const settings = useSettingsStore();
// 显式开发预览（?preview=fixtures）时跳过房间密码与启动页；
// 生产构建中该判定恒为 false。
const devPreview = isDevPreviewRequested();
if (devPreview) userStore.isAuthPassed = true;
const hasStarted = ref(devPreview);
const coverActive = computed(() => (hasStarted.value && !uiStore.visualsSuspended)
    || (settings.desktopLyricsAvailable && settings.desktopLyricsEnabled));
provide(roomCoverKey, useRoomCover(player, coverActive));

const toastInstance = ref(null);
const { register, info } = useToast();

const startGame = async ({ authorize, name }) => {
  if (!await authorize()) return;
  userStore.isAuthPassed = true;
  hasStarted.value = true;
  player.connect(name);
  maybeShowPwaHint();
};

const maybeShowPwaHint = () => {
  try {
    if (localStorage.getItem('mp_pwa_hint_shown')) return;
    if (window.matchMedia('(display-mode: standalone)').matches) return; // 已安装 PWA
    if (!/Android|iPhone|iPad|iPod/i.test(navigator.userAgent)) return;  // 仅移动端
    localStorage.setItem('mp_pwa_hint_shown', '1');
    info('想稳定后台播放？点浏览器菜单 → 添加到主屏幕');
  } catch (e) { /* localStorage 不可用时忽略 */ }
};

onMounted(() => {
  if (toastInstance.value) register(toastInstance.value);
});
</script>
