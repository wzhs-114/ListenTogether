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
            role="dialog" aria-modal="true" aria-labelledby="settings-heading" class="settings-readable flex w-full flex-col overflow-hidden rounded-2xl room-glass"
            :class="isEmbeddedAdmin ? 'max-h-[92vh] max-w-[1200px]' : 'max-h-[86vh] max-w-[780px]'"
        >
          <!-- Header -->
          <div class="flex flex-shrink-0 items-start justify-between gap-4 border-b border-line px-5 py-4 md:px-6">
            <div class="min-w-0">
              <h2 id="settings-heading" class="flex items-center gap-2 text-base font-bold text-title">
                <Settings class="h-4 w-4 text-accent" />
                设置
              </h2>
              <p class="mt-1 text-[13px] text-muted">
                个人偏好 / 房间设置
              </p>
            </div>
            <button
                class="rounded-lg p-1.5 text-muted transition-colors hover:bg-surface-2 hover:text-title"
                aria-label="关闭设置"
                @click="settings.closeSettings()"
            >
              <X class="h-4 w-4" />
            </button>
          </div>

          <!-- Tabs -->
          <div class="flex flex-shrink-0 gap-1 border-b border-line px-3 pt-2 md:px-5">
            <button
                v-for="tab in tabs"
                :key="tab.value"
                class="relative flex min-h-[40px] items-center gap-2 px-3 py-2.5 text-sm font-medium transition-colors"
                :class="settings.activeTab === tab.value ? 'text-title' : 'text-muted hover:text-content'"
                @click="settings.activeTab = tab.value"
            >
              <component :is="tab.icon" class="h-4 w-4" />
              {{ tab.label }}
              <span
                  v-if="settings.activeTab === tab.value"
                  class="absolute inset-x-2 -bottom-px h-0.5 rounded-full bg-accent"
              ></span>
            </button>
            <span class="flex-1"></span>
            <span class="hidden items-center gap-1 self-center pb-2 text-[13px] text-muted md:flex">
              <Lock class="h-3 w-3" />
              房间页需管理员验证
            </span>
          </div>

          <!-- Content -->
          <div
              class="min-h-0 flex-1 overflow-y-auto"
              :class="isEmbeddedAdmin ? 'px-3 py-3 md:px-4 md:py-4' : 'px-5 py-5 md:px-6'"
          >
            <!-- ===== 个人设置 ===== -->
            <div v-if="settings.activeTab === 'personal'" class="space-y-7">
              <section>
                <div class="mb-3">
                  <h3 class="text-base font-semibold text-title">外观主题</h3>
                  <p class="mt-1 text-[13px] leading-relaxed text-muted">
                    跟随系统会随设备的明暗设置切换；主题只影响本机。
                  </p>
                </div>
                <div class="grid grid-cols-1 gap-2 sm:grid-cols-3">
                  <button
                      v-for="option in themeOptions"
                      :key="option.value"
                      class="flex items-center gap-3 rounded-xl border p-3 text-left transition-colors sm:flex-col sm:items-start sm:gap-2"
                      :class="settings.themeMode === option.value
                        ? 'border-accent/70 bg-accent/5'
                        : 'border-line bg-surface hover:border-line-strong'"
                      @click="settings.setThemeMode(option.value)"
                  >
                    <span
                        class="flex h-8 w-8 flex-shrink-0 items-center justify-center rounded-lg"
                        :class="settings.themeMode === option.value ? 'bg-accent/15 text-accent' : 'bg-surface-2 text-muted'"
                    >
                      <component :is="option.icon" class="h-4 w-4" />
                    </span>
                    <span class="min-w-0">
                      <span class="flex items-center gap-1.5 text-sm font-medium text-title">
                        {{ option.label }}
                        <Check v-if="settings.themeMode === option.value" class="h-3.5 w-3.5 text-accent" />
                      </span>
                      <span class="mt-0.5 block text-[13px] leading-snug text-muted">{{ option.desc }}</span>
                    </span>
                  </button>
                </div>
                <p class="mt-2 text-[13px] text-muted">
                  当前生效：{{ settings.resolvedTheme === 'dark' ? '深色' : '浅色' }}
                </p>
              </section>

              <section>
                <h3 class="text-base font-semibold text-title">沉浸播放</h3>
                <label class="mt-3 flex cursor-pointer items-start justify-between gap-4 rounded-xl border border-line bg-surface-2/50 p-3">
                  <span class="min-w-0">
                    <span class="block text-sm font-medium text-title">铺满网页显示封面与歌词</span>
                    <span class="mt-1 block text-[13px] leading-relaxed text-muted">
                      开启后收起顶部栏和常驻列表，底部播放控制仍可用；可随时从底部控制栏退出。只影响本机。
                    </span>
                  </span>
                  <input
                      v-model="settings.isImmersive"
                      type="checkbox"
                      class="mt-0.5 h-4 w-4 flex-shrink-0 cursor-pointer rounded border-line"
                      style="accent-color: rgb(var(--mp-accent));"
                      aria-label="沉浸播放"
                  />
                </label>
              </section>

              <section>
                <h3 class="text-base font-semibold text-title">播放性能</h3>
                <label class="mt-3 flex cursor-pointer items-start justify-between gap-4 rounded-xl border border-line bg-surface-2/50 p-3">
                  <span class="min-w-0">
                    <span class="block text-sm font-medium text-title">后台暂停画面更新</span>
                    <span class="mt-1 block text-[13px] leading-relaxed text-muted">
                      切回窗口时恢复原来的显示模式。音乐和房间同步继续。
                    </span>
                  </span>
                  <input v-model="uiStore.autoLiteMode" type="checkbox"
                         class="mt-0.5 h-4 w-4 flex-shrink-0 cursor-pointer"
                         aria-label="后台暂停画面更新"
                         style="accent-color: rgb(var(--mp-accent));" />
                </label>
                <div class="mt-3 space-y-2 rounded-xl border border-line p-3">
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

              <section v-if="settings.desktopLyricsAvailable">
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

              <section>
                <h3 class="text-base font-semibold text-title">网易云账号</h3>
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

              <section>
                <h3 class="text-base font-semibold text-title">歌词</h3>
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

              <section class="grid grid-cols-1 gap-3 sm:grid-cols-2">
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

          <!-- Footer -->
          <div class="flex flex-shrink-0 items-center justify-between gap-3 border-t border-line px-5 py-2.5 md:px-6">
            <span class="text-[13px] text-muted">ESC 关闭</span>
            <button
                class="rounded-md px-3 py-2 min-h-[36px] text-sm font-medium text-muted transition-colors hover:bg-surface-2 hover:text-title"
                @click="settings.closeSettings()"
            >
              完成
            </button>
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
  Check, Loader2, Lock, Monitor, Moon, Settings, ShieldCheck, Sun, X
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
  { value: 'personal', label: '个人设置', icon: Settings },
  { value: 'room', label: '房间管理', icon: ShieldCheck }
];

const themeOptions = [
  { value: 'system', label: '跟随系统', desc: '随系统明暗自动切换', icon: Monitor },
  { value: 'light', label: '浅色', desc: '明亮背景', icon: Sun },
  { value: 'dark', label: '深色', desc: '低亮背景', icon: Moon }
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
</style>
