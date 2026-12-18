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

export function usePlaylistPages({ platform, songs, listMode, loading, isOpen, getPage, findCandidates, debounceMs = 240,
    maxSearchPages = MAX_PLAYLIST_SEARCH_PAGES }) {
    const playlist = shallowRef(null);
    const currentPlaylistId = computed(() => playlist.value?.id ?? null);
    const playlistKeyword = ref('');
    const searching = computed(() => playlistKeyword.value.trim() !== '');
    // Keep quick results separate: clearing the box must restore the browsing cursor.
    const candidates = shallowRef([]);
    const lookingUp = ref(false);
    const lookupFailed = ref(false);
    const scanAll = ref(false);
    // An index belongs to this open playlist only. Never persist it or move the browse cursor.
    const fullIndex = shallowRef(null);
    watch(playlist, () => { fullIndex.value = null; }, { flush: 'sync' });
    const visibleSongs = computed(() => {
        if (!searching.value) return songs.value;
        const matches = filterPlaylistSongs(songs.value, playlistKeyword.value);
        if (!candidates.value.length || !hasMore.value) return matches;
        const seen = new Set(songs.value.map(song => String(song.id)));
        for (const song of candidates.value) {
            if (!seen.has(String(song.id))) matches.push(song);
            seen.add(String(song.id));
        }
        return matches;
    });
    const hasMore = ref(false);
    const isLoadingMore = ref(false);
    const pageFailed = ref(false);
    const pagesScanned = ref(0);
    const searchComplete = computed(() => !hasMore.value || fullIndex.value !== null);
    const limitReached = computed(() => searching.value && !searchComplete.value && pagesScanned.value >= maxSearchPages);
    const paused = computed(() => !!findCandidates && searching.value && !searchComplete.value
        && !scanAll.value && !lookingUp.value);
    const autoLoading = computed(() => searching.value && !searchComplete.value && (lookingUp.value
        || (!limitReached.value && !pageFailed.value && (loading.value || isLoadingMore.value))));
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
    const continueSearch = () => {
        if (searchComplete.value || lookingUp.value) return;
        pagesScanned.value = 0;
        scanAll.value = true;
    };

    watch(playlistKeyword, (word, _, onCleanup) => {
        candidates.value = [];
        scanAll.value = false;
        lookingUp.value = false;
        lookupFailed.value = false;
        if (!findCandidates) return;
        pagesScanned.value = 0;
        if (request?.automatic) cancelRequest();
        const current = playlist.value;
        if (!word.trim() || !isCurrent(current) || !hasMore.value) return;

        if (fullIndex.value) {
            candidates.value = filterPlaylistSongs(fullIndex.value, word);
            return;
        }

        const controller = new AbortController();
        const { signal } = controller;
        lookingUp.value = true;
        const timer = setTimeout(async () => {
            try {
                const result = await findCandidates(current, word.trim(), signal);
                if (signal.aborted || !isCurrent(current) || !hasMore.value) return;
                // Older rooms return a plain candidate array. An empty shortlist proves nothing.
                const entries = Array.isArray(result) ? result : result?.songs;
                if (!Array.isArray(entries)) throw new Error('Invalid playlist lookup');
                const valid = entries.filter(song => song?.id && song.id !== 'INVALID_SKIP'
                    && song.platform === current.platform && Array.isArray(song.artists) && song.name);
                if (result.complete === true && valid.length && valid.length === entries.length) {
                    fullIndex.value = valid;
                }
                candidates.value = filterPlaylistSongs(valid, word);
            } catch {
                if (!signal.aborted && isCurrent(current)) lookupFailed.value = true;
            } finally {
                if (!signal.aborted && isCurrent(current)) lookingUp.value = false;
            }
        }, debounceMs);
        onCleanup(() => { clearTimeout(timer); controller.abort(); });
    }, { flush: 'sync' });

    watch([platform, listMode, isOpen], () => {
        if (!isCurrent(playlist.value)) leavePlaylist();
    }, { flush: 'sync' });
    watch(searching, active => {
        if (active) return;
        pagesScanned.value = 0;
        if (request?.automatic) cancelRequest();
    }, { flush: 'sync' });
    watch([searching, playlist, hasMore, pageFailed, loading, isLoadingMore, limitReached, lookingUp, paused, searchComplete], () => {
        if (searchComplete.value || lookingUp.value || paused.value) return;
        if (searching.value && !pageFailed.value && !limitReached.value && !loading.value && !isLoadingMore.value) {
            void loadPages({ automatic: true });
        }
    });
    onScopeDispose(leavePlaylist);

    return { currentPlaylistId, playlistKeyword, searching, visibleSongs, hasMore, isLoadingMore,
        pageFailed, autoLoading, limitReached, lookingUp, lookupFailed, paused, searchComplete,
        loadPlaylist, loadMore, continueSearch, isCurrent, currentPlaylist: () => playlist.value };
}
