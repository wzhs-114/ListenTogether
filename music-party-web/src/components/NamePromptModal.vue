<template>
  <div v-if="userStore.showNameModal" class="room-modal-inset fixed inset-0 z-[300] grid place-items-center bg-scrim/45 p-4 backdrop-blur-sm">
    <form class="room-glass w-full max-w-sm rounded-2xl p-6" role="dialog" aria-modal="true"
          aria-labelledby="name-prompt-title" @submit.prevent="confirm" @keydown.esc="cancel">
      <h2 id="name-prompt-title" class="mb-2 text-xl font-bold text-title">给自己取个房间称呼</h2>
      <p class="mb-5 text-sm leading-relaxed text-muted">点歌和聊天时，朋友会看到这个称呼。之后也可以在在线成员里修改。</p>
      <label class="room-field-label" for="room-nickname">房间称呼</label>
      <input id="room-nickname" v-model="inputName" class="room-input" placeholder="输入称呼"
             autocomplete="nickname" maxlength="20" required autofocus />
      <p v-if="errorMsg || userStore.renameError" class="mt-3 text-sm text-danger-ink" role="alert">{{ errorMsg || userStore.renameError }}</p>
      <div class="mt-5 flex justify-end gap-2">
        <button type="button" class="room-secondary" @click="cancel">取消</button>
        <button type="submit" class="room-primary">确认称呼</button>
      </div>
    </form>
  </div>
</template>

<script setup>
import { ref, watch } from 'vue';
import { useUserStore } from '../stores/user';
import { usePlayerStore } from '../stores/player';
import { normalizeNicknameForServer } from '../utils/preferredNickname.js';

const userStore = useUserStore();
const playerStore = usePlayerStore();
const inputName = ref('');
const errorMsg = ref('');

watch(inputName, () => {
  errorMsg.value = '';
  userStore.renameError = '';
});

function cancel() {
  userStore.showNameModal = false;
  userStore.renameError = '';
  inputName.value = '';
  userStore.setPostNameAction(null);
}

function confirm() {
  userStore.renameError = '';
  const name = normalizeNicknameForServer(inputName.value);
  if (!name) {
    errorMsg.value = '请输入有效称呼，不要以 Guest 或「游客」开头。';
    return;
  }
  playerStore.renameUser(name);
}
</script>
