import { computed, onScopeDispose, ref, shallowRef, watch } from 'vue';

export const MAX_PLAYLIST_SEARCH_PAGES = 40;

function searchTerms(keyword) {
    return keyword.trim().toLowerCase().split(/\s+/).filter(Boolean);
}

export function filterPlaylistSongs(songs, keyword) {
    const terms = searchTerms(keyword);
    return terms.length ? songs.filter(song => {
        const fields = [song.name, ...(song.artists || []), song.album].map(value => String(value ?? '').toLowerCase());
        return terms.every(term => fields.some(field => field.includes(term)));
    }) : songs;
}

export function usePlaylistPages({ platform, songs, listMode, loading, isOpen, getPage,
    maxSearchPages = MAX_PLAYLIST_SEARCH_PAGES }) {
    const playlist = shallowRef(null);
    const currentPlaylistId = computed(() => playlist.value?.id ?? null);
    const playlistKeyword = ref('');
    const searching = computed(() => playlistKeyword.value.trim() !== '');
    const visibleSongs = computed(() => searching.value ? filterPlaylistSongs(songs.value, playlistKeyword.value) : songs.value);
    const hasMore = ref(false);
    const isLoadingMore = ref(false);
    const pageFailed = ref(false);
    const pagesScanned = ref(0);
    const limitReached = computed(() => searching.value && hasMore.value && pagesScanned.value >= maxSearchPages);
    const autoLoading = computed(() => searching.value && hasMore.value && !limitReached.value && !pageFailed.value
        && (loading.value || isLoadingMore.value));
    let request;

    function isCurrent(current) {
        return !!current && current === playlist.value && current.platform === platform.value
            && listMode.value === 'playlist' && isOpen.value;
    }

    function cancelRequest() {
        if (!request) return;
        const first = request.first;
        request.controller.abort();
        request = undefined;
        if (first) loading.value = false;
        else isLoadingMore.value = false;
    }

    function leavePlaylist() {
        if (!playlist.value) return;
        cancelRequest();
        playlistKeyword.value = '';
        playlist.value = null;
        hasMore.value = false;
        pageFailed.value = false;
        songs.value = [];
        if (listMode.value === 'playlist') listMode.value = 'search';
    }

    async function loadPages({ first = false, automatic = false } = {}) {
        const current = playlist.value;
        if (!isCurrent(current) || !hasMore.value || request) return;
        const pending = { first, automatic, controller: new AbortController() };
        const currentRequest = () => request === pending && isCurrent(current);
        request = pending;
        pageFailed.value = false;
        if (first) loading.value = true;
        else isLoadingMore.value = true;
        try {
            let added = 0;
            // For ordinary browsing, skip over sparse pages (e.g. unavailable Bilibili videos).
            // Search uses one physical page at a time so its scan limit is exact.
            for (let i = 0; i < (automatic ? 1 : 40); i++) {
                const page = await getPage(current, pending.controller.signal, currentRequest);
                if (!currentRequest()) return;
                const rawSongs = Array.isArray(page) ? page : page.songs;
                const validSongs = rawSongs.filter(song => song.id !== 'INVALID_SKIP');
                songs.value.push(...validSongs);
                current.offset += current.limit;
                if (searching.value) pagesScanned.value++;
                hasMore.value = typeof page.hasMore === 'boolean' ? page.hasMore
                    : current.platform === 'bilibili' ? rawSongs.length > 0 : rawSongs.length >= current.limit;
                added += validSongs.length;
                if (!hasMore.value || searching.value || added >= 10) break;
            }
        } catch {
            if (currentRequest()) pageFailed.value = true;
        } finally {
            if (currentRequest()) {
                request = undefined;
                if (first) loading.value = false;
                else isLoadingMore.value = false;
            }
        }
    }

    function loadPlaylist(id) {
        if (!isOpen.value) return;
        cancelRequest();
        playlistKeyword.value = '';
        songs.value = [];
        listMode.value = 'playlist';
        const source = platform.value;
        playlist.value = { id, platform: source, offset: 0, limit: source === 'bilibili' ? 20 : 50 };
        hasMore.value = true;
        return loadPages({ first: true });
    }

    const loadMore = () => loadPages();
    const continueSearch = () => { pagesScanned.value = 0; };

    watch([platform, listMode, isOpen], () => {
        if (!isCurrent(playlist.value)) leavePlaylist();
    }, { flush: 'sync' });
    watch(searching, active => {
        if (active) return;
        pagesScanned.value = 0;
        if (request?.automatic) cancelRequest();
    }, { flush: 'sync' });
    watch([searching, playlist, hasMore, pageFailed, loading, isLoadingMore, limitReached], () => {
        if (searching.value && !pageFailed.value && !limitReached.value && !loading.value && !isLoadingMore.value) {
            void loadPages({ automatic: true });
        }
    });
    onScopeDispose(leavePlaylist);

    return { currentPlaylistId, playlistKeyword, searching, visibleSongs, hasMore, isLoadingMore,
        pageFailed, autoLoading, limitReached, loadPlaylist, loadMore, continueSearch, isCurrent,
        currentPlaylist: () => playlist.value };
}
