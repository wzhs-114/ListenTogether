import { ref, computed, watch } from 'vue';
import { useUserStore } from '../stores/user.js';
import { usePlayerStore } from '../stores/player.js';
import { musicApi } from '../api/music.js';
import { useDebounceFn } from '@vueuse/core';
import { useToast } from './useToast';
import { usePlaylistPages } from './usePlaylistPages.js';

export function usePlaylistLogic(platformRef, songsRef, listModeRef, loadingRef, isOpen) {
    const userStore = useUserStore();
    const playerStore = usePlayerStore();
    const { error } = useToast();

    // State
    const playlists = ref([]);
    const searchUserKeyword = ref('');
    const userSearchResults = ref([]);
    const isSearchingUser = ref(false);
    const isPlaylistsLoading = ref(false);
    const playlistsFailed = ref(false);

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

    const pages = usePlaylistPages({
        platform: platformRef, songs: songsRef, listMode: listModeRef, loading: loadingRef, isOpen,
        findCandidates: (playlist, keyword, signal) =>
            musicApi.findPlaylistCandidates(playlist.platform, playlist.id, keyword, signal),
        getPage: (playlist, signal, isCurrentRequest) => requestPlaylist(playlist.platform, isCurrentRequest,
            () => musicApi.getPlaylistSongs(playlist.platform, playlist.id, playlist.offset, playlist.limit, signal))
    });
    const currentPlaylistInfo = computed(() => playlists.value.find(({ id }) => String(id) === String(pages.currentPlaylistId.value)));

    const handleScroll = useDebounceFn((el, playlist) => {
        if (!pages.isCurrent(playlist) || pages.pageFailed.value || pages.searching.value) return;
        const bottom = el.scrollHeight - el.scrollTop - el.clientHeight;
        if (bottom < 100) return pages.loadMore();
    }, 200);

    // 监听平台切换 -> 刷新歌单列表
    watch([platformRef, boundUserId], fetchPlaylists, { immediate: true, flush: 'sync' });

    return {
        ...pages,
        playlists,
        currentPlaylistInfo,
        searchUserKeyword,
        userSearchResults,
        isSearchingUser,
        isPlaylistsLoading,
        playlistsFailed,
        bindings,
        searchUser,
        bindUser,
        fetchPlaylists,
        handleScroll: (event) => handleScroll(event.currentTarget, pages.currentPlaylist())
    };
}
