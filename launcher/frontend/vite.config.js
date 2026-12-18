import { fileURLToPath } from 'node:url'
import { defineConfig, searchForWorkspaceRoot } from 'vite'
import vue from '@vitejs/plugin-vue'

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [vue()],
  server: {
    fs: {
      allow: [
        searchForWorkspaceRoot(process.cwd()),
        fileURLToPath(new URL('../../music-party-web/src/assets/coast', import.meta.url)),
        fileURLToPath(new URL('../../music-party-web/public/icons/listen-together.svg', import.meta.url)),
      ],
    },
  },
})
