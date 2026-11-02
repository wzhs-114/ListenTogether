import { createApp } from 'vue'
import { createPinia } from 'pinia'
import './style.css'
import App from './App.vue'
import { APP_VERSION } from './constants/version.js'
import { useSettingsStore } from './stores/settings'

window.__APP_VERSION__ = APP_VERSION

const pinia = createPinia()
const app = createApp(App)

app.use(pinia)

// 挂载前解析并应用主题（system → light/dark），避免首屏主题闪烁
useSettingsStore(pinia).initTheme()

// 开发预览入口：只有显式 ?preview=fixtures 才加载 fixtures 模块。
// 生产构建中 import.meta.env.DEV 为 false，该分支与 fixtures 模块都会被移除。
if (import.meta.env.DEV) {
  import('./dev/preview.js')
    .then(({ maybeBootDevPreview }) => maybeBootDevPreview(pinia))
    .catch((error) => console.warn('[dev] preview bootstrap failed:', error))
    .finally(() => app.mount('#app'))
} else {
  app.mount('#app')
}
