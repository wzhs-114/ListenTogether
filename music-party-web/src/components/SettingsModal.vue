<template>
  <Teleport to="body">
    <Transition
        enter-active-class="transition duration-200 ease-out"
        enter-from-class="opacity-0"
        enter-to-class="opacity-100"
        leave-active-class="transition duration-150 ease-in"
        leave-from-class="opacity-100"
        leave-to-class="opacity-0"
    >
      <div
          v-if="settings.isOpen" @keydown.esc="settings.closeSettings()"
          class="room-modal-inset fixed inset-0 z-[108] flex items-center justify-center bg-scrim/55 p-4 backdrop-blur-sm"
          @click.self="settings.closeSettings()"
      >
        <div
            role="dialog" aria-modal="true" aria-labelledby="settings-heading" class="settings-readable room-glass relative flex w-full flex-col overflow-hidden rounded-3xl md:flex-row"
            :class="isEmbeddedAdmin ? 'max-w-[1200px] h-[90dvh]' : 'max-w-[870px] h-[90dvh] md:h-[min(590px,90dvh)]'"
        >
          <aside class="preferences-rail shrink-0 border-line bg-surface-2/70 p-3 md:w-[196px] md:border-r md:p-4">
            <h2 id="settings-heading" class="px-3 py-2 text-xl font-bold text-title md:mb-4 md:mt-2">设置</h2>
            <nav class="grid grid-cols-5 gap-1 md:flex md:flex-col" aria-label="设置分类">
              <button v-for="tab in tabs" :key="tab.value"
                      class="flex min-w-0 flex-col items-center gap-1 rounded-xl py-2 text-[12px] font-medium md:flex-row md:gap-2.5 md:px-3 md:py-3 md:text-sm"
                      :aria-pressed="section === tab.value"
                      :class="section === tab.value ? 'bg-accent/10 text-accent-ink' : 'text-muted hover:bg-surface'"
                      @click="selectSection(tab.value)">
                <component :is="tab.icon" class="size-4" />
                <span class="hidden md:inline">{{ tab.label }}</span>
                <span class="md:hidden">{{ tab.short || tab.label }}</span>
              </button>
            </nav>
          </aside>
          <button class="room-icon absolute right-4 top-4 z-10 bg-surface" aria-label="关闭设置" @click="settings.closeSettings()">
            <X class="size-4" />
          </button>
          <div ref="scrollPanel" class="min-h-0 min-w-0 flex-1 overflow-y-auto bg-surface px-5 py-5 md:p-8">
            <!-- ===== 个人设置 ===== -->
            <div v-if="settings.activeTab === 'personal'" class="preferences-page">
              <section v-show="section === 'appearance'">
                <h3 class="mb-6 text-xl font-bold text-title">外观</h3>
                <p class="mb-2 text-sm text-muted">播放器主题</p>
                <div class="grid grid-cols-3 gap-2 sm:gap-4">
                  <button v-for="option in themeOptions" :key="option.value"
                          class="min-w-0 rounded-2xl border p-1 text-left transition-colors"
                          :aria-pressed="settings.themeMode === option.value"
                          :class="settings.themeMode === option.value ? 'border-accent-ink ring-1 ring-accent-ink' : 'border-line hover:border-line-strong'"
                          @click="settings.setThemeMode(option.value)">
                    <span class="theme-sample" :class="option.value" aria-hidden="true"><i></i><b></b></span>
                    <span class="flex items-center gap-1 py-2 text-xs font-medium text-title sm:px-1.5 sm:text-sm">
                      <component :is="option.icon" class="hidden size-4 sm:block" />{{ option.label }}
                      <Check v-if="settings.themeMode === option.value" class="ml-auto size-3.5 text-accent-ink" />
                    </span>
                  </button>
                </div>
                <label class="preference-row mt-3">
                  <span>跟随封面取色<small>用封面颜色轻染普通播放页，保留当前主题明暗。</small></span>
                  <input type="checkbox" v-model="settings.coverTint" aria-label="跟随封面取色" />
                </label>
                <label class="preference-row">
                  <span>沉浸播放<small>收起顶栏和队列，全屏显示封面与歌词。可从底栏退出。</small></span>
                  <input type="checkbox" v-model="settings.isImmersive" aria-label="沉浸播放" />
                </label>
              </section>
              <section v-show="section === 'appearance' || section === 'audio'">
                <h3 v-if="section === 'audio'" class="mb-4 text-xl font-bold text-title">播放与同步</h3>
                <label class="preference-row">
                  <span class="min-w-0">
                    <span class="block text-sm font-medium text-title">后台暂停画面更新</span>
                    <span class="mt-1 block text-[13px] font-normal leading-relaxed text-muted">
                      切回窗口时恢复原来的显示模式。音乐和房间同步继续。
                    </span>
                  </span>
                  <input v-model="uiStore.autoLiteMode" type="checkbox"
                         class="mt-0.5 h-4 w-4 flex-shrink-0 cursor-pointer"
                         aria-label="后台暂停画面更新"
                         style="accent-color: rgb(var(--mp-accent));" />
                </label>
                <div v-show="section === 'audio'" class="mt-3 space-y-2 rounded-xl border border-line p-3">
                  <p class="text-sm font-medium text-title">本机声音</p>
                  <p class="text-[13px] leading-relaxed text-muted">等缓冲不影响房间；本机准备好后会追上当前进度。</p>
                  <div class="flex flex-wrap gap-2">
                    <button type="button" :disabled="!player.nowPlaying"
                            :aria-pressed="player.localBufferHold"
                            @click="player.localBufferHold = !player.localBufferHold"
                            class="room-secondary">
                      {{ player.localBufferHold ? '立即追上房间' : '本机等缓冲' }}
                    </button>
                    <button type="button" @click="copyDiagnostics" class="room-secondary">
                      复制播放诊断
                    </button>
                  </div>
                </div>
              </section>

              <section v-if="settings.desktopLyricsAvailable" v-show="section === 'lyrics'" class="mb-6">
                <h3 class="text-base font-semibold text-title">桌面歌词</h3>
                <div class="mt-3 space-y-3 rounded-xl border border-line bg-surface-2/50 p-3">
                  <label class="flex items-center justify-between gap-3">
                    <span class="text-sm font-medium text-title">在桌面置顶显示</span>
                    <input type="checkbox" v-model="settings.desktopLyricsEnabled" class="h-4 w-4 accent-accent" />
                  </label>
                  <label v-if="settings.desktopLyricsEnabled" class="flex items-center justify-between gap-3">
                    <span class="min-w-0">
                      <span class="block text-sm font-medium text-title">锁定并让鼠标穿透</span>
                      <span class="mt-1 block text-[13px] text-muted">未锁定时可拖动位置。在这里解锁或关闭。</span>
                    </span>
                    <input type="checkbox" v-model="settings.desktopLyricsLocked" class="h-4 w-4 accent-accent" />
                  </label>
                  <p v-if="settings.desktopLyricsStatus === 'pending'" class="text-sm text-muted" role="status">正在打开桌面歌词…</p>
                  <p v-else-if="settings.desktopLyricsStatus === 'visible'" class="text-sm text-muted" role="status">桌面歌词已显示</p>
                  <div v-else-if="settings.desktopLyricsStatus === 'error'" class="flex flex-wrap items-center justify-between gap-2">
                    <p class="text-sm text-danger-ink" role="status">Windows 未能更新桌面歌词</p>
                    <button type="button" class="room-secondary" @click="settings.desktopLyricsRetry++">重试桌面歌词</button>
                  </div>
                </div>
              </section>

              <section v-show="section === 'account'" class="mb-6">
                <h3 class="text-xl font-bold text-title">网易云账号</h3>
                <div class="mt-3 space-y-3 rounded-xl border border-line bg-surface-2/50 p-3">
                  <p v-if="!personal.checked" class="text-[13px] text-muted">正在读取账号状态…</p>
                  <p v-else-if="personal.available === false" class="text-[13px] leading-relaxed text-muted">
                    {{ personal.availabilityMessage }}
                  </p>

                  <template v-else>
                    <div v-if="personal.loggedIn">
                      <p class="text-sm font-medium text-title">
                        已登录：{{ personal.nickname || '网易云用户' }}
                      </p>
                      <p v-if="personal.userId" class="mt-0.5 text-[13px] text-muted">ID：{{ personal.userId }}</p>
                      <p class="mt-1 text-[13px] text-muted">个人收藏仅自己可见。</p>
                    </div>
                    <p v-else class="text-[13px] leading-relaxed text-muted">
                      登录后可把当前网易云歌曲收藏到个人账号；房间点赞不受影响。
                    </p>
                    <p v-if="personal.qrNotice" role="status" class="text-[13px] font-medium text-accent">
                      {{ personal.qrNotice }}
                    </p>

                    <div class="flex flex-wrap gap-2">
                      <button
                          v-if="!personal.qrActive && !personal.qrFailed"
                          type="button"
                          class="min-h-[36px] rounded-lg border border-accent bg-accent/10 px-3 py-2 text-sm font-medium text-accent transition-colors hover:bg-accent/15 disabled:opacity-50"
                          :disabled="personal.qrLoading"
                          @click="handleAccountLogin"
                      >
                        {{ personal.qrLoading ? '正在获取二维码…' : (personal.loggedIn ? '重新扫码 / 换账号' : '登录网易云账号') }}
                      </button>
                      <button
                          v-if="personal.loggedIn"
                          type="button"
                          class="min-h-[36px] rounded-lg border border-line bg-surface px-3 py-2 text-sm font-medium text-title transition-colors hover:border-line-strong disabled:opacity-50"
                          :disabled="personal.qrActive || personal.qrLoading"
                          @click="handleAccountLogout"
                      >
                        退出网易云账号
                      </button>
                    </div>

                    <div ref="qrPanelRef" v-if="personal.qrActive || personal.qrFailed" class="flex w-full flex-col items-start gap-2 rounded-lg border border-line bg-surface p-3">
                      <img
                          v-if="personal.qrImage"
                          :src="personal.qrImage"
                          alt="网易云登录二维码"
                          class="h-40 w-40 rounded-md bg-white object-contain p-1"
                      />
                      <p role="status" class="text-[13px] leading-relaxed text-muted">{{ personal.qrMessage }}</p>
                      <p class="text-[12px] leading-relaxed text-muted">刷新会立即作废旧二维码；取消或关闭后，旧轮询不会再保存凭证。换账号失败时会保留当前已登录账号。</p>
                      <div class="flex flex-wrap gap-2">
                        <button
                            type="button"
                            class="min-h-[36px] rounded-lg border border-accent bg-accent/10 px-3 py-2 text-sm font-medium text-accent transition-colors hover:bg-accent/15 disabled:opacity-50"
                            :disabled="personal.qrLoading"
                            @click="handleRefreshQr"
                        >
                          {{ personal.qrLoading ? '正在刷新…' : '刷新二维码' }}
                        </button>
                        <button
                            type="button"
                            class="min-h-[36px] rounded-lg border border-line px-3 py-2 text-sm text-title transition-colors hover:border-line-strong"
                            @click="handleCancelQr"
                        >
                          取消登录
                        </button>
                      </div>
                    </div>
                  </template>
                </div>
              </section>

              <section v-show="section === 'lyrics'">
                <h3 class="text-xl font-bold text-title">歌词</h3>
                <label class="mt-3 flex cursor-pointer items-start justify-between gap-4 rounded-xl border border-line bg-surface-2/50 p-3">
                  <span class="min-w-0">
                    <span class="block text-sm font-medium text-title">显示歌词译文（双语）</span>
                    <span class="mt-1 block text-[13px] leading-relaxed text-muted">
                      勾选后原文下方显示译文；译文缺失时仅显示原文。默认勾选。
                    </span>
                  </span>
                  <input
                      v-model="settings.showTranslation"
                      type="checkbox"
                      class="mt-0.5 h-4 w-4 flex-shrink-0 cursor-pointer rounded border-line"
                      style="accent-color: rgb(var(--mp-accent));"
                      aria-label="显示歌词译文"
                  />
                </label>
              </section>

              <section v-show="section === 'account'" class="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div class="rounded-xl border border-line px-3 py-2.5">
                  <p class="text-[13px] text-muted">当前身份</p>
                  <p class="mt-1 truncate text-base font-medium text-title">{{ userStore.currentUser.name || '游客' }}</p>
                  <p class="text-[13px] text-muted">{{ userStore.isGuest ? '游客（需设置名字）' : '正式成员' }}</p>
                </div>
                <div class="rounded-xl border border-line px-3 py-2.5">
                  <p class="text-[13px] text-muted">版本</p>
                  <p class="mt-1 truncate text-base text-title">{{ appVersion }}</p>
                  <p class="text-[13px] text-muted">个人设置只影响本机</p>
                </div>
              </section>
            </div>

            <!-- ===== 房间管理 ===== -->
            <div v-else class="space-y-5">
              <!-- 未验证：只渲染密码验证入口，不渲染任何管理内容 -->
              <div v-if="!adminStore.isVerified" class="mx-auto max-w-[420px] py-4 text-center">
                <div class="mx-auto flex h-12 w-12 items-center justify-center rounded-2xl bg-surface-2 text-muted">
                  <Lock class="h-5 w-5" />
                </div>
                <h3 class="mt-4 text-lg font-semibold text-title">房间管理已锁定</h3>
                <p class="mx-auto mt-2 max-w-[460px] text-[13px] leading-relaxed text-muted">
                  房间管理会影响所有成员。请输入管理员密码进行验证。
                </p>

                <form class="mt-5 space-y-3 text-left" @submit.prevent="handleVerify">
                  <div>
                    <label class="mb-1.5 block text-[13px] text-muted" for="room-admin-password">
                      管理员密码
                    </label>
                    <input
                        id="room-admin-password"
                        ref="passwordInputRef"
                        v-model="password"
                        type="password"
                        autocomplete="off"
                        placeholder="输入管理员密码"
                        class="w-full rounded-lg border border-line bg-canvas px-3 py-3 min-h-[40px] text-base text-title outline-none transition-colors placeholder:text-subtle focus:border-accent"
                        @keyup.enter="handleVerify"
                    />
                  </div>
                  <button
                      type="submit"
                      class="flex w-full items-center justify-center gap-2 rounded-lg bg-strong px-3 py-3 min-h-[40px] text-sm font-semibold text-on-strong transition-opacity hover:opacity-90 disabled:opacity-50"
                      :disabled="loading || !password.trim()"
                  >
                    <Loader2 v-if="loading" class="h-4 w-4 animate-spin" />
                    <ShieldCheck v-else class="h-4 w-4" />
                    {{ loading ? '验证中…' : '验证并进入' }}
                  </button>
                  <p v-if="errorMsg" class="text-[13px] text-danger-ink">{{ errorMsg }}</p>
                </form>

                <p class="mt-4 text-[13px] leading-relaxed text-muted">
                  也可以在聊天框输入 //admin 打开此页
                </p>
              </div>

              <!-- 已验证：直接嵌入原管理终端内容（普通访客看不到任何管理内容） -->
              <div v-else class="space-y-4">
                <div class="flex items-center justify-between gap-3 rounded-xl border border-emerald-500/25 bg-emerald-500/5 px-4 py-3">
                  <div class="flex items-center gap-3">
                    <span class="flex h-9 w-9 items-center justify-center rounded-full bg-emerald-500/15 text-emerald-500">
                      <ShieldCheck class="h-4 w-4" />
                    </span>
                    <div>
                      <p class="text-base font-semibold text-title">管理员已验证</p>
                      <p class="text-[13px] text-muted">房间设置会影响所有成员，请谨慎操作</p>
                    </div>
                  </div>
                  <button
                      class="flex min-h-[36px] flex-shrink-0 items-center text-sm font-medium text-muted underline-offset-2 transition-colors hover:text-title hover:underline"
                      @click="handleLogout"
                  >
                    退出验证
                  </button>
                </div>

                <AdminDashboard embedded />
              </div>
            </div>
          </div>

        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<script setup>
import { ref, computed, watch, nextTick, onMounted } from 'vue';
import { useEventListener } from '@vueuse/core';
import {
  Check, Loader2, Lock, Monitor, Moon, Palette, AudioLines, Captions, UserRound, ShieldCheck, Sun, X
} from 'lucide-vue-next';
import { useAdminStore } from '../stores/admin';
import { useUserStore } from '../stores/user';
import { useSettingsStore } from '../stores/settings';
import { useUiStore } from '../stores/ui';
import { usePersonalAccountStore } from '../stores/personalAccount';
import { usePlayerStore } from '../stores/player';
import { adminApi } from '../api/admin';
import { useToast } from '../composables/useToast';
import { copyPlaybackDiagnostics } from '../utils/audioDiagnostics';
import { APP_VERSION } from '../constants/version';
import AdminDashboard from './AdminDashboard.vue';

const adminStore = useAdminStore();
const userStore = useUserStore();
const settings = useSettingsStore();
const uiStore = useUiStore();
const personal = usePersonalAccountStore();
const player = usePlayerStore();
const { success, error, info } = useToast();
const copyDiagnostics = async () => {
  if (await copyPlaybackDiagnostics()) success('播放诊断已复制');
  else error('复制失败，请检查剪贴板权限后重试');
};

const appVersion = APP_VERSION || 'dev';

const tabs = [
  { value: 'appearance', label: '外观', icon: Palette },
  { value: 'audio', label: '播放与同步', short: '播放', icon: AudioLines },
  { value: 'lyrics', label: '歌词', icon: Captions },
  { value: 'account', label: '个人账号', short: '账号', icon: UserRound },
  { value: 'room', label: '房间管理', short: '房间', icon: ShieldCheck }
];

const scrollPanel = ref(null);
const section = computed(() => settings.activeTab === 'room' ? 'room' : settings.personalSection);
function selectSection(value) {
  if (value !== 'room') settings.personalSection = value;
  settings.activeTab = value === 'room' ? 'room' : 'personal';
}
watch(section, async () => {
  await nextTick();
  if (scrollPanel.value) scrollPanel.value.scrollTop = 0;
});
const themeOptions = [
  { value: 'system', label: '跟随系统', icon: Monitor },
  { value: 'light', label: '浅色', icon: Sun },
  { value: 'dark', label: '深色', icon: Moon }
];

// 已验证的房间页直接内嵌完整管理终端（面板随之加宽）
const isEmbeddedAdmin = computed(() => settings.activeTab === 'room' && adminStore.isVerified);

const password = ref('');
const loading = ref(false);
const errorMsg = ref('');
const passwordInputRef = ref(null);
const qrPanelRef = ref(null);

const isRoomTab = computed(() => settings.activeTab === 'room');

watch(() => settings.isOpen, async (open) => {
  if (!open) {
    password.value = '';
    errorMsg.value = '';
    personal.cancelQr();
    return;
  }
  personal.refreshStatus();
  if (isRoomTab.value && !adminStore.isVerified) {
    await nextTick();
    passwordInputRef.value?.focus();
  }
});

watch(() => settings.activeTab, async (tab) => {
  if (tab === 'room' && !adminStore.isVerified) {
    await nextTick();
    passwordInputRef.value?.focus();
  }
});

// Only a newly prepared QR or a terminal error brings the QR area into view.
// Ordinary 801/802 polls leave qrActive/qrFailed unchanged, so the settings
// panel never scrolls on every poll. `behavior: auto` keeps it instant and
// respects reduced-motion preferences.
watch(() => [personal.qrActive, personal.qrFailed], async ([active, failed]) => {
  if (!active && !failed) return;
  await nextTick();
  qrPanelRef.value?.scrollIntoView({ block: 'nearest' });
});

onMounted(async () => {
  personal.refreshStatus();
  // 通过 //admin 或开发预览参数直接打开房间页时，也把焦点放到密码框
  if (settings.isOpen && isRoomTab.value && !adminStore.isVerified) {
    await nextTick();
    passwordInputRef.value?.focus();
  }
});

async function handleAccountLogin() {
  if (userStore.isGuest) {
    userStore.showNameModal = true;
    return;
  }
  if (!personal.canUse) {
    error(personal.availabilityMessage);
    return;
  }
  const result = await personal.startQr();
  if (!result.ok) error(result.message || '二维码获取失败');
}

async function handleRefreshQr() {
  const result = await personal.startQr();
  if (!result.ok && !result.stale) info(result.message || '二维码刷新失败，请重试');
}

async function handleAccountLogout() {
  const result = await personal.logout();
  if (result.ok) {
    success('已退出网易云账号');
  } else {
    error(result.message || '退出登录失败，请重试');
  }
}

async function handleCancelQr() {
  await personal.cancelQr();
}

useEventListener(document, 'keydown', (event) => {
  if (event.key === 'Escape' && settings.isOpen) {
    settings.closeSettings();
  }
});

/**
 * 验证走服务器 /api/admin/verify；
 * 成功后才写入本地密码并标记 isVerified（失败时保持未验证）。
 */
async function handleVerify() {
  if (loading.value) return;
  const value = password.value.trim();
  if (!value) return;

  loading.value = true;
  errorMsg.value = '';
  try {
    await adminApi.verify(value);
    adminStore.setAdminPassword(value);
    adminStore.isVerified = true;
    adminStore.showAuthModal = false;
    password.value = '';
    success('管理员已验证');
  } catch (e) {
    adminStore.isVerified = false;
    errorMsg.value = e?.response?.status === 403
      ? '密码错误，请重试'
      : '验证失败：请确认服务器已启动';
  } finally {
    loading.value = false;
  }
}

function handleLogout() {
  adminStore.logout();
  error('已退出管理员验证');
}
</script>

<style scoped>
/* 可读性：控件高度与行高，不改变任何认证/接口逻辑 */
.settings-readable {
  line-height: 1.5;
}
.settings-readable input:not([type='checkbox']) {
  min-height: 36px;
}
.settings-readable button {
  min-height: 36px;
}
.preference-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  cursor: pointer;
  font-size: 14px;
  font-weight: 600;
  color: rgb(var(--mp-title));
  padding: 18px 0;
  border-bottom: 1px solid rgb(var(--mp-line));
}
.preference-row small { display: block; margin-top: 5px; font-size: 13px; font-weight: 400; color: rgb(var(--mp-muted)); }
.preferences-page input[type=checkbox] {
  appearance: none;
  width: 40px;
  height: 23px;
  border-radius: 20px;
  background: rgb(var(--mp-line-strong));
  flex: none;
  padding: 3px;
  cursor: pointer;
}
.preferences-page input:checked { background: rgb(var(--mp-accent)); }
.preferences-page input[type=checkbox]::after { content: ''; display: block; width: 17px; height: 17px; border-radius: 50%; background: white; box-shadow: 0 1px 3px #12122330; }
.preferences-page input:checked::after { transform: translateX(17px); }
@media (forced-colors: active) { .preferences-page input[type=checkbox] { appearance: auto; } }
.theme-sample { position: relative; display: block; aspect-ratio: 1.88; background: linear-gradient(118deg,#f1dedb,#eeeef9); border-radius: 12px; }
.theme-sample.dark { background: linear-gradient(118deg,#3d3045,#1c1c2c); }
.theme-sample.system { background: linear-gradient(118deg,#f1dedb,#eeeef9 50%,#393042 50%,#1c1c2c); }
.theme-sample::before, .theme-sample::after, .theme-sample i, .theme-sample b { content: ''; position: absolute; border-radius: 9%; }
.theme-sample::before { top: 14%; left: 7%; width: 33%; aspect-ratio: 1; background: radial-gradient(circle at 42% 55%,#f1ae8d 0 8%,#32223c 9% 27%,transparent 29%),linear-gradient(145deg,#32274e 25%,#e87579 73%,#482b4c); }
.theme-sample::after { inset: 14% 7% 23% 73%; background: #fff7; }
.theme-sample i { inset: 34% 33% 61% 45%; background: #93899b99; box-shadow: 0 .55em #93899b99,0 1.1em #93899b99; font-size: clamp(7px,1.2vw,16px); }
.theme-sample b { inset: 85% 7% 11%; border-radius: 6px; background: linear-gradient(90deg,#ff8169 35%,#93899b66 35%); }
</style>
