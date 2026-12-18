// src/stores/settings.js
//
// 个人设置（本机记忆）：
//   - 主题：system（默认）/ light / dark，写入 localStorage，仅影响当前浏览器用户
//   - 歌词译文：默认显示（双语），个人可关闭
//   - 设置面板：侧栏入口打开，personal（个人）/ room（房间管理）两页
//
// 主题解析：system 模式读取 prefers-color-scheme，并把最终值写到
// <html data-theme="light|dark">，样式层只消费语义 token。
import { defineStore } from 'pinia';
import { ref, watch } from 'vue';
import { STORAGE_KEYS } from '../constants/keys';

export const THEME_MODES = ['system', 'light', 'dark'];

function readThemeMode() {
    try {
        const stored = localStorage.getItem(STORAGE_KEYS.THEME_MODE);
        return THEME_MODES.includes(stored) ? stored : 'system';
    } catch (e) {
        return 'system';
    }
}

function readShowTranslation() {
    try {
        // 默认显示译文：只有显式存成 'false' 才关闭
        return localStorage.getItem(STORAGE_KEYS.SHOW_TRANSLATION) !== 'false';
    } catch (e) {
        return true;
    }
}

function readImmersive() {
    try {
        // 默认关闭：只有显式存成 'true' 才开启
        return localStorage.getItem(STORAGE_KEYS.IMMERSIVE) === 'true';
    } catch (e) {
        return false;
    }
}

export const useSettingsStore = defineStore('settings', () => {
    // === 个人偏好 ===
    const themeMode = ref(readThemeMode());      // system | light | dark
    const resolvedTheme = ref('light');          // 实际生效：light | dark
    const showTranslation = ref(readShowTranslation());
    const coverTint = ref(true);
    try { coverTint.value = localStorage.getItem(STORAGE_KEYS.COVER_TINT) !== 'false'; } catch { /* session only */ }
    watch(coverTint, value => {
        try { localStorage.setItem(STORAGE_KEYS.COVER_TINT, String(value)); } catch { /* session only */ }
    });
    const isImmersive = ref(readImmersive());    // 沉浸播放（铺满网页），独立本机记忆
    const desktopLyricsAvailable = ref(false);
    // Only available in the trusted Windows player window. Start closed
    // whenever that window changes room or is reopened.
    const desktopLyricsEnabled = ref(false);
    const desktopLyricsLocked = ref(false);
    const desktopLyricsStatus = ref('off');
    const desktopLyricsRetry = ref(0);

    // === 设置面板 ===
    const isOpen = ref(false);
    const personalSection = ref('appearance');
    const activeTab = ref('personal');           // personal | room

    let mediaQuery = null;

    const systemPrefersDark = () => {
        if (typeof window === 'undefined' || !window.matchMedia) return false;
        return window.matchMedia('(prefers-color-scheme: dark)').matches;
    };

    const applyTheme = () => {
        const next = themeMode.value === 'system'
            ? (systemPrefersDark() ? 'dark' : 'light')
            : themeMode.value;
        resolvedTheme.value = next;
        if (typeof document === 'undefined') return;
        document.documentElement.dataset.theme = next;
        document.documentElement.style.colorScheme = next;
        const meta = document.querySelector('meta[name="theme-color"]');
        if (meta) meta.setAttribute('content', next === 'dark' ? '#0b0e15' : '#f4f6fa');
    };

    /**
     * 在应用挂载前调用，避免首屏主题闪烁。
     * 同时监听系统主题变化：仅在 themeMode === 'system' 时跟随。
     */
    const initTheme = () => {
        applyTheme();
        if (typeof window === 'undefined' || !window.matchMedia) return;
        mediaQuery = window.matchMedia('(prefers-color-scheme: dark)');
        const onChange = () => {
            if (themeMode.value === 'system') applyTheme();
        };
        if (mediaQuery.addEventListener) mediaQuery.addEventListener('change', onChange);
        else if (mediaQuery.addListener) mediaQuery.addListener(onChange); // 旧内核兜底
    };

    const setThemeMode = (mode) => {
        themeMode.value = THEME_MODES.includes(mode) ? mode : 'system';
    };

    const setShowTranslation = (value) => {
        showTranslation.value = !!value;
    };

    const toggleTranslation = () => {
        showTranslation.value = !showTranslation.value;
    };

    const setImmersive = (value) => {
        isImmersive.value = !!value;
    };

    const openSettings = (tab = 'personal') => {
        personalSection.value = tab === 'account' ? 'account' : 'appearance';
        activeTab.value = tab === 'room' ? 'room' : 'personal';
        isOpen.value = true;
    };

    const closeSettings = () => {
        isOpen.value = false;
    };

    watch(themeMode, (mode) => {
        try {
            localStorage.setItem(STORAGE_KEYS.THEME_MODE, mode);
        } catch (e) { /* 隐私模式等场景忽略 */ }
        applyTheme();
    });

    watch(showTranslation, (value) => {
        try {
            localStorage.setItem(STORAGE_KEYS.SHOW_TRANSLATION, value ? 'true' : 'false');
        } catch (e) { /* 忽略 */ }
    });

    watch(isImmersive, (value) => {
        try {
            localStorage.setItem(STORAGE_KEYS.IMMERSIVE, value ? 'true' : 'false');
        } catch (e) { /* 忽略 */ }
    });

    return {
        themeMode,
        resolvedTheme,
        showTranslation,
        coverTint,
        isImmersive,
        desktopLyricsAvailable,
        desktopLyricsEnabled,
        desktopLyricsLocked,
        desktopLyricsStatus,
        desktopLyricsRetry,
        isOpen,
        personalSection,
        activeTab,
        initTheme,
        setThemeMode,
        setShowTranslation,
        toggleTranslation,
        setImmersive,
        openSettings,
        closeSettings
    };
});
