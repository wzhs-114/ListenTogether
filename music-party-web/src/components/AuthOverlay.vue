<template>
  <div class="coast flex h-full flex-col overflow-hidden">
    <header class="flex shrink-0 items-center px-4 py-4 sm:px-[4vw] sm:py-5">
      <RoomBrand />
    </header>
    <main class="flex min-h-0 flex-1 flex-col items-center overflow-y-auto px-4 pb-10 pt-2 sm:pb-20">
      <section class="entry-form my-auto w-full max-w-[440px] shrink-0" aria-labelledby="entry-title">
        <div class="mb-4 flex items-center justify-center gap-2 text-sm font-medium text-muted">
          <span class="size-2 rounded-full" :class="entrance ? 'bg-live' : 'bg-line-strong'" aria-hidden="true"></span>
          {{ entrance ? connectedLabel : loading ? '正在连接房间入口…' : '房间入口暂未连接' }}
        </div>
        <h1 id="entry-title" class="mb-6 text-center text-2xl font-bold leading-snug tracking-tight text-title sm:text-[32px]">
          {{ isSetupMode ? '初始化听歌房访问方式' : entryTitle }}
        </h1>

        <form class="space-y-4" @submit.prevent="submit">
          <fieldset v-if="isSetupMode" class="access-options" :disabled="loading">
            <legend class="sr-only">房间访问方式</legend>
            <label v-for="option in setupOptions" :key="option.value"
                   class="flex cursor-pointer items-center justify-center gap-2 rounded-xl px-2 py-2.5 text-sm text-content">
              <input v-model="setupType" type="radio" name="room-access" :value="option.value" class="accent-accent-ink" />
              {{ option.label }}
            </label>
          </fieldset>

          <div v-if="needsPassword">
            <label for="entry-password" class="room-field-label">房间访问密码</label>
            <div class="relative">
              <input id="entry-password" v-model="password" :type="showPassword ? 'text' : 'password'"
                     :autocomplete="isSetupMode ? 'new-password' : 'current-password'"
                     :disabled="loading" required placeholder="输入房间访问密码" class="room-input pr-12" />
              <button type="button" class="room-icon absolute inset-y-0 right-1 my-auto"
                      :aria-label="showPassword ? '隐藏密码' : '显示密码'" @click="showPassword = !showPassword">
                <component :is="showPassword ? EyeOff : Eye" class="size-4" />
              </button>
            </div>
          </div>

          <div>
            <label for="entry-name" class="room-field-label">你在房间里的称呼</label>
            <input id="entry-name" v-model="nickname" autocomplete="nickname" :disabled="loading || !entrance"
                   maxlength="20" :placeholder="initialName ? '留空沿用原称呼' : '可以留空'" class="room-input" />
          </div>

          <p v-if="!entrance && message" class="text-xs leading-relaxed text-danger-ink" role="alert">{{ message }}</p>
          <p v-else-if="isLocalRoom" class="flex gap-2 text-xs leading-relaxed text-muted">
            <Link2 class="mt-0.5 size-4 shrink-0" aria-hidden="true" />
            邀请异地朋友时，等启动器显示「远程邀请已就绪」后再复制链接。
          </p>
          <p v-else class="flex gap-2 text-xs leading-relaxed text-muted">
            <Heart class="mt-0.5 size-4 shrink-0 text-heart-ink" aria-hidden="true" />
            {{ isInvited ? '听歌时点亮个人红心仅同步至本机网易云歌单，登录凭证不发给房主' : '个人红心与房间点赞相互独立。' }}
          </p>

          <p v-if="entrance && message" class="text-sm text-danger-ink" role="alert">{{ message }}</p>
          <button v-if="!entrance && !loading" type="button" class="room-primary min-h-11 w-full" @click="checkStatus">重新连接</button>
          <button v-else type="submit" class="room-primary min-h-11 w-full gap-2" :disabled="loading">
            {{ submitLabel }}
            <ArrowRight class="size-4" aria-hidden="true" />
          </button>
        </form>
      </section>
    </main>
  </div>
</template>

<script setup>
import { computed, onMounted, ref, watch } from 'vue';
import { ArrowRight, Eye, EyeOff, Heart, Link2 } from 'lucide-vue-next';
import { authApi } from '../api/auth';
import { STORAGE_KEYS } from '../constants/keys';
import { normalizeNicknameForServer } from '../utils/preferredNickname.js';
import '../assets/coast/coast.css';
import RoomBrand from './RoomBrand.vue';

const props = defineProps({ savedName: { type: String, default: '' } });
const emit = defineEmits(['enter']);
// The launcher knows which entrance opened this page. Room setup/password
// status is shared by every visitor and says nothing about who opened it.
const roomEntry = document.documentElement.dataset.roomEntry;
const isLocalRoom = roomEntry === 'local';
const isInvited = roomEntry === 'remote';
const entryTitle = isLocalRoom ? '进入我的听歌房' : isInvited ? '受邀加入朋友的听歌房' : '进入听歌房';
const connectedLabel = isLocalRoom ? '本机房间已连接' : '房间入口已连接';
const entrance = ref(null); // setup | locked | ready
const isSetupMode = computed(() => entrance.value === 'setup');
const setupType = ref('password');
const setupOptions = [
  { value: 'password', label: '设置访问密码' },
  { value: 'public', label: '公开无密码直接开启' }
];
const needsPassword = computed(() => entrance.value === 'locked' || (isSetupMode.value && setupType.value === 'password'));
const password = ref('');
const showPassword = ref(false);
const initialName = normalizeNicknameForServer(props.savedName) ? props.savedName : '';
const nickname = ref(initialName);
const message = ref('');
const loading = ref(true);
const submitLabel = computed(() => {
  if (!entrance.value) return '正在连接…';
  if (loading.value) return '正在验证…';
  return isSetupMode.value ? '开启并进入听歌房' : '推门进入听歌房';
});

watch([password, nickname, setupType], () => { message.value = ''; });

function rememberPassword(value) {
  if (value) localStorage.setItem(STORAGE_KEYS.ROOM_PASSWORD, value);
  else localStorage.removeItem(STORAGE_KEYS.ROOM_PASSWORD);
}

async function verifyPassword(value) {
  const result = await authApi.verify(value);
  if (result?.valid !== true) throw new Error('Room password was not verified');
}

async function checkStatus() {
  loading.value = true;
  message.value = '';
  try {
    const { isSetup, hasProtection } = await authApi.getStatus();
    if (typeof isSetup !== 'boolean' || typeof hasProtection !== 'boolean') throw new Error('Invalid entry status');
    if (!isSetup || !hasProtection) {
      rememberPassword('');
      entrance.value = isSetup ? 'ready' : 'setup';
      return;
    }
    const cached = localStorage.getItem(STORAGE_KEYS.ROOM_PASSWORD);
    if (!cached) {
      entrance.value = 'locked';
      return;
    }
    try {
      await verifyPassword(cached);
      entrance.value = 'ready';
    } catch (error) {
      entrance.value = 'locked';
      if (error.response?.status === 401) rememberPassword('');
      else message.value = verificationMessage(error);
    }
  } catch {
    entrance.value = null;
    message.value = isLocalRoom
      ? '未能连接本机房间，请确认启动器中的听歌房已启动后重试。'
      : '未能连接房间入口，请检查房间地址和网络后重试。';
  } finally {
    loading.value = false;
  }
}

function verificationMessage(error) {
  if (error.response?.status === 401) return '房间访问密码不正确，请重试。';
  if (error.response?.status === 429) return '尝试次数过多，请稍后再试。';
  return '暂时无法验证房间密码，请重试。';
}

async function authorize() {
  if (entrance.value === 'ready') return true;
  const setup = isSetupMode.value;
  const value = needsPassword.value ? password.value : '';
  loading.value = true;
  try {
    await (setup ? authApi.setup(value) : verifyPassword(value));
    rememberPassword(value);
    return true;
  } catch (error) {
    if (setup && error.response?.status === 403) {
      await checkStatus();
      if (!message.value) message.value = '房间访问方式已变更，请确认后进入。';
    } else {
      message.value = setup ? '未能初始化听歌房，请重试。' : verificationMessage(error);
    }
    return false;
  } finally {
    loading.value = false;
  }
}

function submit() {
  if (loading.value || !entrance.value) return;
  message.value = '';
  const typed = nickname.value.trim();
  const name = typed === initialName.trim() ? '' : normalizeNicknameForServer(typed);
  if (typed && typed !== initialName.trim() && !name) {
    message.value = '房间称呼不能以 Guest 或「游客」开头，也不能包含控制字符。';
    return;
  }
  // 仍在原始提交手势中。App 等验证成功才开启房间连接。
  emit('enter', { authorize, name });
}

onMounted(checkStatus);
</script>

<style scoped>
.entry-form .room-input, .access-options {
  background: var(--coast-input);
  border-color: var(--coast-border);
  border-radius: 15px;
  min-height: 48px;
}
.access-options { display: grid; grid-template-columns: 1fr 1fr; padding: 4px; background: var(--coast-tab); }
.access-options label:has(:checked) { background: var(--coast-active); }
.entry-form .room-primary { height: 50px; border-radius: 15px; background: var(--coast-hot); color: #251b23; font-size: 16px; }
.entry-form .room-primary:hover { filter: brightness(1.06); }
@media (max-height: 650px), (max-width: 680px) {
  .entry-form { border-radius: 22px; padding: 20px; background: var(--coast-veil); backdrop-filter: blur(16px); }
}
</style>
