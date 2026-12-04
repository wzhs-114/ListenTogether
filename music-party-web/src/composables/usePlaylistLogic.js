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
    const playlistsFailed = ref(false);

    // Pagination
    const hasMore = ref(true);
    const isLoadingMore = ref(false);
    const pageFailed = ref(false);
    let activePlaylist;

    const bindings = computed(() => userStore.bindings);
    const boundUserId = computed(() => bindings.value[platformRef.value]);
    let playlistsRequest = 0;

    async function requestPlaylist(platform, isCurrentRequest, request) {
        try {
            return await request();
        } catch (e) {
            const { status, data } = e.response || {};
            // 兼容仍直接返回连接重置的旧房间。新版服务已自行重试。
            if (platform === 'netease' && status === 502 && typeof data?.message === 'string'
                && data.message.includes('ECONNRESET') && isCurrentRequest()) {
                return request();
            }
            throw e;
        }
    }

    // 获取用户歌单
    const fetchPlaylists = async () => {
        const requestId = ++playlistsRequest;
        const platform = platformRef.value;
        const uid = boundUserId.value;
        playlistsFailed.value = false;
        if (!uid) {
            playlists.value = [];
            isPlaylistsLoading.value = false;
            return;
        }
        isPlaylistsLoading.value = true;
        try {
            const data = await requestPlaylist(platform, () => requestId === playlistsRequest,
                () => musicApi.getUserPlaylists(platform, uid));
            if (requestId !== playlistsRequest) return;
            playlists.value = data;
        } catch (e) {
            if (requestId !== playlistsRequest) return;
            console.error(e);
            playlists.value = [];
            playlistsFailed.value = true;
            if (e.response?.data?.message) {
                error(e.response.data.message);
            }
        } finally {
            if (requestId === playlistsRequest) isPlaylistsLoading.value = false;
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
                const page = await requestPlaylist(playlist.platform, () => isCurrent(playlist), request);
                if (!isCurrent(playlist)) return;
                // 旧房间仍可能只返回数组。
                const rawSongs = Array.isArray(page) ? page : page.songs;
                const validSongs = rawSongs.filter(song => song.id !== 'INVALID_SKIP');
                songsRef.value.push(...validSongs);
                playlist.offset += playlist.limit;
                hasMore.value = typeof page.hasMore === 'boolean' ? page.hasMore
                    : playlist.platform === 'bilibili' ? rawSongs.length > 0 : rawSongs.length >= playlist.limit;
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
    watch([platformRef, boundUserId], fetchPlaylists, { immediate: true, flush: 'sync' });

    return {
        playlists,
        currentPlaylistId,
        searchUserKeyword,
        userSearchResults,
        isSearchingUser,
        isPlaylistsLoading,
        playlistsFailed,
        hasMore,
        isLoadingMore,
        pageFailed,
        bindings,
        searchUser,
        bindUser,
        fetchPlaylists,
        loadPlaylist,
        loadMore,
        handleScroll: (event) => handleScroll(event.currentTarget, activePlaylist)
    };
}
