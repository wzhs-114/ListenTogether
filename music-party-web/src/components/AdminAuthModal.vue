<template>
  <Transition
      enter-active-class="transition duration-300 ease-out"
      enter-from-class="opacity-0 scale-95"
      enter-to-class="opacity-100 scale-100"
      leave-active-class="transition duration-200 ease-in"
      leave-from-class="opacity-100 scale-100"
      leave-to-class="opacity-0 scale-95"
  >
    <div v-if="adminStore.showAuthModal" class="room-modal-inset fixed inset-0 z-[110] flex items-center justify-center p-4 bg-scrim/60 backdrop-blur-sm">
      <div role="dialog" aria-modal="true" aria-labelledby="admin-auth-title" class="room-glass w-full max-w-sm overflow-hidden rounded-2xl">
        <div class="p-4 bg-canvas border-b border-line flex justify-between items-center">
          <h3 id="admin-auth-title" class="text-sm font-bold font-sans text-title flex items-center gap-2">
            <Lock class="w-4 h-4 text-accent" /> 管理员验证
          </h3>
          <button @click="adminStore.showAuthModal = false" class="room-icon" aria-label="关闭管理员验证">
            <X class="w-4 h-4" />
          </button>
        </div>

        <div class="p-6">
          <div class="mb-4">
            <label for="admin-auth-password" class="room-field-label">管理员密码</label>
            <input
                id="admin-auth-password"
                ref="inputRef"
                v-model="password"
                type="password"
                placeholder="输入管理员密码"
                class="room-input"
                @keyup.enter="handleVerify"
            />
          </div>

          <button
              @click="handleVerify"
              :disabled="loading"
              class="room-primary w-full gap-2"
          >
            <Loader2 v-if="loading" class="w-4 h-4 animate-spin" />
            <span v-else>验证并进入</span>
            <ChevronRight v-if="!loading" class="w-4 h-4 group-hover:translate-x-1 transition-transform" />
          </button>
        </div>
      </div>
    </div>
  </Transition>
</template>

<script setup>
import { ref, watch, nextTick } from 'vue';
import { useAdminStore } from '../stores/admin';
import { adminApi } from '../api/admin';
import { useToast } from '../composables/useToast';
import { Lock, X, ChevronRight, Loader2 } from 'lucide-vue-next';

const adminStore = useAdminStore();
const { error, success } = useToast();
const password = ref('');
const loading = ref(false);
const inputRef = ref(null);

const handleVerify = async () => {
  if (!password.value.trim() || loading.value) return;

  loading.value = true;
  try {
    await adminApi.verify(password.value);
    adminStore.setAdminPassword(password.value);
    adminStore.isVerified = true;
    adminStore.showAuthModal = false;
    adminStore.showDashboard = true;
    success('管理员验证成功');
    password.value = '';
  } catch (e) {
    error(e.response?.data?.message || '管理员密码不正确');
  } finally {
    loading.value = false;
  }
};

watch(() => adminStore.showAuthModal, (val) => {
  if (val) {
    nextTick(() => inputRef.value?.focus());
  }
});
</script>