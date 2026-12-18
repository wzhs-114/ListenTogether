package org.thornex.musicparty.service.api;

import org.thornex.musicparty.dto.LyricsResponse;
import org.thornex.musicparty.dto.Music;
import org.thornex.musicparty.dto.PlayableMusic;
import org.thornex.musicparty.dto.Playlist;
import org.thornex.musicparty.dto.PlaylistPage;
import org.thornex.musicparty.dto.PlaylistLookup;
import org.thornex.musicparty.dto.UserSearchResult;
import reactor.core.publisher.Mono;

import java.util.List;

public interface IMusicApiService {
    String getPlatformName();
    Mono<List<Music>> searchMusic(String keyword);
    Mono<PlayableMusic> getPlayableMusic(String musicId);
    default Mono<PlayableMusic> getMusicForQueue(String musicId) { return getPlayableMusic(musicId); }
    Mono<List<Playlist>> getUserPlaylists(String userId);
    Mono<List<Music>> getPlaylistMusics(String playlistId, int offset, int limit);

    default Mono<PlaylistPage> getPlaylistPage(String playlistId, int offset, int limit) {
        return getPlaylistMusics(playlistId, offset, limit)
                .map(songs -> new PlaylistPage(songs, songs.size() >= limit));
    }

    default Mono<List<Music>> getPlaylistImportTracks(String playlistId, int limit) {
        return getPlaylistMusics(playlistId, 0, limit);
    }

    // Partial fast path only. Ordinary pagination remains authoritative.
    default Mono<List<Music>> findPlaylistCandidates(String playlistId, String keyword) {
        return Mono.just(List.of());
    }

    default Mono<PlaylistLookup> lookupPlaylist(String playlistId, String keyword) {
        return findPlaylistCandidates(playlistId, keyword).map(hits -> new PlaylistLookup(hits, false));
    }

    Mono<List<UserSearchResult>> searchUsers(String keyword);
    Mono<String> getLyric(String musicId);

    /**
     * 双轨歌词（原文 + 翻译）。默认实现复用旧 {@link #getLyric(String)}，
     * 因此不支持翻译的平台（如 B 站）自然返回 {"original":"","translated":""}。
     */
    default Mono<LyricsResponse> getLyrics(String musicId) {
        return getLyric(musicId)
                .defaultIfEmpty("")
                .map(original -> new LyricsResponse(original, ""));
    }

    default void prefetchMusic(String musicId) {};
}
