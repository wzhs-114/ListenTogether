import { ref, watch } from 'vue';
import { useToast } from './useToast';
import { musicApi } from '../api/music.js';

export function useSearchLogic() {
    const { error } = useToast();

    const platform = ref('netease');
    const keyword = ref('');
    const songs = ref([]);
    const loading = ref(false);
    const listMode = ref('search'); // 'search' | 'playlist'
    let activeRequest;

    const cancelSearch = () => {
        if (!activeRequest) return;
        activeRequest.abort();
        activeRequest = undefined;
        loading.value = false;
    };

    watch([platform, listMode], cancelSearch, { flush: 'sync' });

    const doSearch = async () => {
        const val = keyword.value.trim();
        if (!val) return;

        listMode.value = 'search';
        cancelSearch();
        const request = new AbortController();
        activeRequest = request;
        loading.value = true;
        songs.value = [];
        try {
            const data = await musicApi.search(platform.value, val, request.signal);
            if (activeRequest === request) songs.value = data;
        } catch (e) {
            if (activeRequest !== request) return;
            console.error(e);
            const msg = e.response?.data?.message || 'Search Failed';
            error(msg);
        } finally {
            if (activeRequest === request) {
                activeRequest = undefined;
                loading.value = false;
            }
        }
    };

    return {
        platform,
        keyword,
        songs,
        loading,
        listMode,
        doSearch,
        cancelSearch
    };
}
