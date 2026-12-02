/** @type {import('tailwindcss').Config} */
export default {
  content: [
    "./index.html",
    "./src/**/*.{vue,js,ts,jsx,tsx}",
  ],
  theme: {
    extend: {
      colors: {
        // === 语义色板（由 style.css 中的 CSS 变量驱动，明/暗主题切换变量值） ===
        // canvas      页面底色
        // surface     卡片/面板底色
        // surface-2   次级面板/凹陷区域
        // surface-3   封面底衬等更深的层级
        // line        常规分隔线
        // line-strong 强分隔线/输入框边
        // title       主标题文字
        // content     正文文字
        // muted       次级文字
        // subtle      弱提示文字
        // strong      高对比反色块（主按钮），on-strong 为其前景
        // deep        深色块（管理员区块头、浮层），on-deep 为其前景
        // scrim       遮罩底色（配合 /xx 透明度）
        canvas: 'rgb(var(--mp-bg) / <alpha-value>)',
        surface: 'rgb(var(--mp-surface) / <alpha-value>)',
        'surface-2': 'rgb(var(--mp-surface-2) / <alpha-value>)',
        'surface-3': 'rgb(var(--mp-surface-3) / <alpha-value>)',
        line: 'rgb(var(--mp-line) / <alpha-value>)',
        'line-strong': 'rgb(var(--mp-line-strong) / <alpha-value>)',
        title: 'rgb(var(--mp-title) / <alpha-value>)',
        content: 'rgb(var(--mp-content) / <alpha-value>)',
        muted: 'rgb(var(--mp-muted) / <alpha-value>)',
        subtle: 'rgb(var(--mp-subtle) / <alpha-value>)',
        strong: 'rgb(var(--mp-strong) / <alpha-value>)',
        'on-strong': 'rgb(var(--mp-on-strong) / <alpha-value>)',
        deep: 'rgb(var(--mp-deep) / <alpha-value>)',
        'on-deep': 'rgb(var(--mp-on-deep) / <alpha-value>)',
        scrim: 'rgb(var(--mp-scrim) / <alpha-value>)',

        'accent-ink': 'rgb(var(--mp-accent-ink) / <alpha-value>)',
        'on-accent': 'rgb(var(--mp-on-accent) / <alpha-value>)',
        heart: 'rgb(var(--mp-heart) / <alpha-value>)',
        'heart-ink': 'rgb(var(--mp-heart-ink) / <alpha-value>)',
        'room-like': 'rgb(var(--mp-room-like) / <alpha-value>)',
        'room-like-ink': 'rgb(var(--mp-room-like-ink) / <alpha-value>)',
        live: 'rgb(var(--mp-live) / <alpha-value>)',
        'live-ink': 'rgb(var(--mp-live-ink) / <alpha-value>)',
        'sync-ink': 'rgb(var(--mp-sync-ink) / <alpha-value>)',
        'danger-ink': 'rgb(var(--mp-danger-ink) / <alpha-value>)',

        // === 兼容旧类名 ===
        // 项目里历史组件大量使用 medical-*，这里把它们映射到语义 token，
        // 这样未重写的组件在暗色主题下也能跟随配色变化。
        'medical': {
          50: 'rgb(var(--mp-bg) / <alpha-value>)',
          100: 'rgb(var(--mp-surface-2) / <alpha-value>)',
          200: 'rgb(var(--mp-line) / <alpha-value>)',
          300: 'rgb(var(--mp-line-strong) / <alpha-value>)',
          400: 'rgb(var(--mp-subtle) / <alpha-value>)',
          500: 'rgb(var(--mp-muted) / <alpha-value>)',
          600: 'rgb(var(--mp-muted-strong) / <alpha-value>)',
          700: 'rgb(var(--mp-deep) / <alpha-value>)',
          800: 'rgb(var(--mp-content) / <alpha-value>)',
          900: 'rgb(var(--mp-title) / <alpha-value>)',
        },
        'accent': {
          DEFAULT: 'rgb(var(--mp-accent) / <alpha-value>)', // 暖珊瑚
          hover: 'rgb(var(--mp-accent-hover) / <alpha-value>)',
        }
      },
      fontFamily: {
        mono: ['"JetBrains Mono"', 'ui-monospace', 'SFMono-Regular', 'Menlo', 'Monaco', 'Consolas', '"Liberation Mono"', '"Courier New"', 'monospace', '"PingFang SC"', '"Microsoft YaHei"'],
        sans: [
          '"Noto Sans SC"',
          '"PingFang SC"',
          '"Hiragino Sans GB"',
          '"Microsoft YaHei"',
          '"微软雅黑"',
          'system-ui',
          '-apple-system',
          'BlinkMacSystemFont',
          '"Segoe UI"',
          'Roboto',
          '"Helvetica Neue"',
          'Arial',
          'sans-serif'
        ],
      }
    },
  },
  plugins: [],
}
