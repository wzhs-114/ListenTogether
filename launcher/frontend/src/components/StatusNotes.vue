<script setup>
defineProps({ error: String, notice: String, restart: Boolean, biliRestart: Boolean, busy: Boolean });
defineEmits(['apply']);
</script>
<template>
  <div v-if="error" class="note danger" role="alert">{{ error }}</div>
  <div v-if="notice" class="note success" role="status">{{ notice }}</div>
  <div v-if="restart || biliRestart" class="note warning">
    <span>{{ restart ? '配置已保存，需要重启后生效。正在听歌的朋友会暂时断开。' : 'B 站凭证已保存，当前房间可继续播放；重启后使用新凭证。' }}</span>
    <button class="small" :disabled="busy" @click="$emit('apply')">应用并重启</button>
  </div>
</template>
