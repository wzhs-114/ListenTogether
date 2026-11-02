<template>
  <div class="relative overflow-hidden bg-medical-200 flex items-center justify-center">
    <img
        v-if="activeSrc && !failed"
        :key="activeSrc"
        :src="activeSrc"
        class="w-full h-full transition-opacity duration-500"
        :class="fit === 'contain' ? 'object-contain' : 'object-cover'"
        @load="handleLoad"
        @error="handleError"
    />

    <!-- 本地占位：正常图与同源代理都失败/超时后显示，避免无限占位加载 -->
    <div v-else class="flex flex-col items-center justify-center w-full h-full text-medical-400/80 p-1">
      <ImageOff class="w-1/2 h-1/2" :stroke-width="1.5" />
    </div>

    <!-- 扫描线装饰：默认显示（播放器/中间视觉区大封面保留）；
         搜索页等小缩略图通过 :scanline="false" 关闭 -->
    <div v-if="scanline" class="absolute inset-0 bg-[url('data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAADCAYAAABS3WWCAAAAE0lEQVQYV2NkYGD4zwABjFAQAwBATgMJy2B8NAAAAABJRU5ErkJggg==')] opacity-10 pointer-events-none"></div>
  </div>
</template>

<script setup>
import { ref, watch } from 'vue';
import { ImageOff } from 'lucide-vue-next';

const props = defineProps({
  src: String,
  // 正常封面加载失败/超时时尝试同源代理地址；代理也失败则显示本地占位
  fallbackSrc: { type: String, default: '' },
  // 是否显示扫描线横纹：播放器/中间视觉区默认保留，小缩略图关闭
  scanline: { type: Boolean, default: true },
  // cover: 裁切铺满；contain: 完整方图（主封面使用）
  fit: { type: String, default: 'cover' },
  // 加载超时：避免图片请求挂起导致无限 loading
  timeoutMs: { type: Number, default: 8000 }
});

const emit = defineEmits(['resolved', 'failed']);

const activeSrc = ref('');
const failed = ref(false);
const loaded = ref(false);
let timer = null;

const clearTimer = () => {
  if (timer) {
    clearTimeout(timer);
    timer = null;
  }
};

const startTimer = () => {
  clearTimer();
  if (!activeSrc.value) return;
  timer = setTimeout(() => {
    handleError();
  }, props.timeoutMs);
};

const reset = () => {
  clearTimer();
  failed.value = false;
  loaded.value = false;
  activeSrc.value = props.src || props.fallbackSrc || '';
  if (activeSrc.value) startTimer();
};

const handleLoad = () => {
  loaded.value = true;
  clearTimer();
  emit('resolved', activeSrc.value);
};

const handleError = () => {
  clearTimer();
  // 主封面失败 → 尝试同源代理；代理也失败 → 本地占位
  if (!failed.value && props.fallbackSrc && activeSrc.value !== props.fallbackSrc) {
    failed.value = false;
    loaded.value = false;
    activeSrc.value = props.fallbackSrc;
    startTimer();
    return;
  }
  failed.value = true;
  loaded.value = false;
  activeSrc.value = '';
  emit('failed');
};

watch(() => [props.src, props.fallbackSrc], reset, { immediate: true });

defineExpose({ activeSrc, failed, loaded });
</script>
