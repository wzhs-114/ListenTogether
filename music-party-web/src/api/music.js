import client from './client';

export const musicApi = {
    // 搜索歌曲
    search: (platform, keyword, signal) => client.get(`/api/search/${platform}/${encodeURIComponent(keyword)}`, { signal }),

    // 新版结构化歌词：{ original, translated, instrumental? }
    getLyrics: (platform, musicId, signal) => client.get(`/api/music/lyrics/${platform}/${musicId}`, { signal }),

    // 旧接口：保持字符串返回，兼容历史调用
    getLyric: (platform, songId) => client.get(`/api/music/lyric/${platform}/${songId}`),

    // 获取用户歌单
    getUserPlaylists: (platform, userId) => client.get(`/api/user/playlists/${platform}/${userId}`),

    // 获取歌单详情 (分页)
    getPlaylistSongs: (platform, playlistId, offset, limit, signal) =>
        client.get(`/api/playlist/songs/${platform}/${playlistId}`, { params: { offset, limit, pageInfo: true }, signal }),

    findPlaylistCandidates: (platform, playlistId, keyword, signal) =>
        client.get(`/api/playlist/matches/${platform}/${playlistId}`, { params: { keyword, includeIndex: true }, signal, timeout: 4000 }),

    // 搜索用户
    searchUser: (platform, keyword) => client.get(`/api/user/search/${platform}/${keyword}`)
};
