import { ref, computed, watch } from 'vue';
import { useUserStore } from '../stores/user.js';
import { usePlayerStore } from '../stores/player.js';
import { musicApi } from '../api/music.js';
import { useDebounceFn } from '@vueuse/core';
import { useToast } from './useToast';

export function usePlaylistLogic(platformRef, songsRef, listModeRef, loadingRef) {
    const userStore = useUserStore();
    const playerStore = usePlayerStore();
    const { error } = useToast();

    // State
    const playlists = ref([]);
    const currentPlaylistId = ref(null);
    const searchUserKeyword = ref('');
    const userSearchResults = ref([]);
    const isSearchingUser = ref(false);
    const isPlaylistsLoading = ref(false);

    // Pagination
    const hasMore = ref(true);
    const isLoadingMore = ref(false);
    const pageFailed = ref(false);
    let activePlaylist;

    const bindings = computed(() => userStore.bindings);

    // 获取用户歌单
    const fetchPlaylists = async () => {
        const uid = bindings.value[platformRef.value];
        if (!uid) {
            playlists.value = [];
            return;
        }
        isPlaylistsLoading.value = true;
        try {
            const data = await musicApi.getUserPlaylists(platformRef.value, uid);
            playlists.value = data;
        } catch (e) {
            console.error(e);
            playlists.value = [];
            if (e.response?.data?.message) {
                error(e.response.data.message);
            }
        } finally {
            isPlaylistsLoading.value = false;
        }
    };

    // 搜索用户 (用于绑定)
    const searchUser = async () => {
        if (!searchUserKeyword.value) return;
        isSearchingUser.value = true;
        userSearchResults.value = [];
        try {
            const data = await musicApi.searchUser(platformRef.value, searchUserKeyword.value);
            userSearchResults.value = data;
        } catch (e) {
            console.error(e);
            if (e.response?.data?.message) {
                error(e.response.data.message);
            } else {
                error('User Search Failed');
            }
        } finally {
            isSearchingUser.value = false;
        }
    };

    // 绑定用户并刷新
    const bindUser = (user) => {
        playerStore.bindAccount(platformRef.value, user.id);
        userSearchResults.value = [];
        searchUserKeyword.value = '';
        fetchPlaylists(); // 立即刷新
    };

    const isCurrent = (playlist) => playlist && activePlaylist === playlist
        && platformRef.value === playlist.platform && listModeRef.value === 'playlist';

    const fetchSongsPage = async (playlist) => {
        pageFailed.value = false;
        const request = () => musicApi.getPlaylistSongs(
            playlist.platform, playlist.id, playlist.offset, playlist.limit
        );
        let added = 0;
        do {
            try {
                const rawSongs = await request().catch((e) => {
                    const { status, data } = e.response || {};
                    if (isCurrent(playlist) && playlist.platform === 'netease'
                        && status === 502 && typeof data?.message === 'string' && data.message.includes('ECONNRESET')) {
                        return request();
                    }
                    throw e;
                });
                if (!isCurrent(playlist)) return;
                const validSongs = rawSongs.filter(song => song.id !== 'INVALID_SKIP');
                songsRef.value.push(...validSongs);
                playlist.offset += playlist.limit;
                hasMore.value = playlist.platform === 'bilibili' ? rawSongs.length > 0 : rawSongs.length >= playlist.limit;
                added += validSongs.length;
            } catch (e) {
                if (isCurrent(playlist)) {
                    console.error('Fetch songs failed', e);
                    pageFailed.value = true;
                }
                return;
            }
        } while (hasMore.value && added < 10);
    };

    // 点击歌单
    const loadPlaylist = async (pid) => {
        listModeRef.value = 'playlist';
        currentPlaylistId.value = pid;
        const platform = platformRef.value;
        const playlist = { id: pid, platform, offset: 0, limit: platform === 'bilibili' ? 20 : 50 };
        activePlaylist = playlist;
        songsRef.value = [];
        hasMore.value = true;
        isLoadingMore.value = false;
        loadingRef.value = true;

        try {
            await fetchSongsPage(playlist);
        } finally {
            if (isCurrent(playlist)) loadingRef.value = false;
        }
    };

    const loadMore = async () => {
        const playlist = activePlaylist;
        if (!isCurrent(playlist) || !hasMore.value || isLoadingMore.value || loadingRef.value) return;
        isLoadingMore.value = true;
        try {
            await fetchSongsPage(playlist);
        } finally {
            if (isCurrent(playlist)) isLoadingMore.value = false;
        }
    };

    // 滚动加载
    const handleScroll = useDebounceFn((el, playlist) => {
        if (!isCurrent(playlist) || pageFailed.value) return;
        const bottom = el.scrollHeight - el.scrollTop - el.clientHeight;
        if (bottom < 100) return loadMore();
    }, 200);

    watch([platformRef, listModeRef], () => {
        if (!activePlaylist || isCurrent(activePlaylist)) return;
        activePlaylist = undefined;
        currentPlaylistId.value = null;
        pageFailed.value = false;
        isLoadingMore.value = false;
        if (listModeRef.value === 'playlist') {
            listModeRef.value = 'search';
            loadingRef.value = false;
        }
    });

    // 监听平台切换 -> 刷新歌单列表
    watch([platformRef, bindings], () => {
        fetchPlaylists();
    }, { immediate: true });

    return {
        playlists,
        currentPlaylistId,
        searchUserKeyword,
        userSearchResults,
        isSearchingUser,
        isPlaylistsLoading,
        hasMore,
        isLoadingMore,
        pageFailed,
        bindings,
        searchUser,
        bindUser,
        loadPlaylist,
        loadMore,
        handleScroll: (event) => handleScroll(event.currentTarget, activePlaylist)
    };
}
