// src/stores/ui.js
import { defineStore } from 'pinia';
import { computed, onScopeDispose, ref, watch } from 'vue';
import { useDocumentVisibility } from '@vueuse/core';
import { STORAGE_KEYS } from '../constants/keys';
import client from '../api/client';
import { useUserStore } from './user';
import { createPreferredVolume } from '../utils/preferredVolume.js';

export const useUiStore = defineStore('ui', () => {
    const isLiteMode = ref(false);
    const volume = ref(0.5);
    const volumePreference = createPreferredVolume({ onChange: state => { volume.value = state.volume; } });
    volume.value = volumePreference.volume;
    void volumePreference.initialize();
    window.addEventListener('pagehide', volumePreference.flush);
    onScopeDispose(() => {
        window.removeEventListener('pagehide', volumePreference.flush);
        void volumePreference.flush();
    });
    const autoLiteMode = ref(localStorage.getItem('mp_auto_lite_mode') !== 'false'); // 默认 true
    const visibility = useDocumentVisibility();
    // 后台只暂停画面，不改用户手动选择的显示模式。
    const visualsSuspended = computed(() => autoLiteMode.value && visibility.value === 'hidden');
    const authorName = ref('ThorNex');
    const backWords = ref('THORNEX');

    // 全局临时抽屉与搜索面板（底栏/头部/沉浸入口共用）
    const activeDrawer = ref(null);   // 'queue' | 'users' | 'members' | null
    const isSearchOpen = ref(false);

    const toggleLiteMode = () => {
        isLiteMode.value = !isLiteMode.value;
    };

    const toggleDrawer = (name) => {
        activeDrawer.value = activeDrawer.value === name ? null : name;
    };

    const closeDrawer = () => {
        activeDrawer.value = null;
    };

    const openSearch = () => {
        const userStore = useUserStore();
        if (userStore.isGuest) {
            userStore.setPostNameAction(() => { isSearchOpen.value = true; });
            userStore.showNameModal = true;
            return;
        }
        isSearchOpen.value = true;
    };

    const closeSearch = () => {
        isSearchOpen.value = false;
    };

    const fetchConfig = async () => {
        try {
            const config = await client.get('/api/config');
            authorName.value = config.authorName;
            backWords.value = config.backWords;
        } catch (e) {
            console.error('Failed to fetch config', e);
        }
    };

    watch(autoLiteMode, (newVal) => {
        localStorage.setItem('mp_auto_lite_mode', newVal.toString());
    });

    return {
        isLiteMode,
        toggleLiteMode,
        volume: computed(() => volume.value),
        setVolume: volumePreference.setVolume,
        toggleMute: volumePreference.toggleMute,
        autoLiteMode,
        visualsSuspended,
        authorName,
        backWords,
        activeDrawer,
        isSearchOpen,
        toggleDrawer,
        closeDrawer,
        openSearch,
        closeSearch,
        fetchConfig
    };
});
