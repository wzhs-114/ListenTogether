package org.thornex.musicparty.service.api;

import jakarta.annotation.PostConstruct;
import lombok.extern.slf4j.Slf4j;
import org.springframework.http.HttpStatus;
import org.springframework.http.HttpStatusCode;
import org.springframework.stereotype.Service;
import org.springframework.util.StringUtils;
import org.springframework.web.reactive.function.client.WebClient;
import org.thornex.musicparty.config.AppProperties;
import org.thornex.musicparty.dto.LyricsResponse;
import org.thornex.musicparty.dto.Music;
import org.thornex.musicparty.dto.PlayableMusic;
import org.thornex.musicparty.dto.Playlist;
import org.thornex.musicparty.dto.PlaylistLookup;
import org.thornex.musicparty.dto.UserSearchResult;
import org.thornex.musicparty.exception.ApiRequestException;
import reactor.core.publisher.Mono;
import reactor.util.retry.Retry;
import com.fasterxml.jackson.databind.JsonNode;

import java.net.URI;
import java.time.Duration;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.stream.StreamSupport;

@Service
@Slf4j
public class NeteaseMusicApiService implements IMusicApiService {

    private final WebClient webClient;
    private final String baseUrl;
    private final AppProperties.NeteaseApiConfig neteaseConfig;
    private final String initialCookieFromConfig;
    private final String quality;
    private volatile String currentCookie;
    private static final String PLATFORM = "netease";
    private static final int RESET_RETRIES = 3;
    private static final Retry RETRY_CONNECTION_RESET = Retry.backoff(RESET_RETRIES, Duration.ofMillis(300))
            .maxBackoff(Duration.ofMillis(1200))
            .jitter(0.2)
            .filter(UpstreamConnectionResetException.class::isInstance)
            .onRetryExhaustedThrow((spec, signal) -> new ApiRequestException(
                    "网易云连接不稳定，已自动重试 " + RESET_RETRIES + " 次，请稍后重试", signal.failure()));

    public NeteaseMusicApiService(WebClient webClient, AppProperties appProperties) {
        this.webClient = webClient;
        this.baseUrl = appProperties.getNetease().getBaseUrl();
        this.neteaseConfig = appProperties.getNetease();
        this.initialCookieFromConfig = appProperties.getNetease().getCookie();
        this.quality = appProperties.getNetease().getQuality();
        // 初始化时先使用配置文件的内容
        this.currentCookie = initialCookieFromConfig;
    }

    @PostConstruct
    public void initialize() {
        log.info("Initializing NeteaseCloudMusic API client with quality: {}...", quality);
        if (!StringUtils.hasText(currentCookie) || "YOUR_NETEASE_COOKIE_STRING_HERE".equals(currentCookie)) {
            log.info("Netease Cookie is empty. Service running in passive mode (waiting for config).");
        } else {
            log.info("Netease Cookie configured.");
        }
    }

    private void ensureConfigured() {
        if (!StringUtils.hasText(currentCookie) || "YOUR_NETEASE_COOKIE_STRING_HERE".equals(currentCookie)) {
            throw new ApiRequestException("尚未配置网易云 Cookie，请联系管理员设置");
        }
    }

    public void updateCookie(String newCookie) {
        this.currentCookie = newCookie;
        this.neteaseConfig.setCookie(newCookie);
        checkCookie(newCookie).subscribe(isValid -> {
            if (isValid) {
                log.info("Netease cookie updated and verified successfully.");
            } else {
                log.warn("The newly updated Netease cookie appears to be invalid.");
            }
        });
    }

    private Mono<Boolean> checkCookie(String cookie) {
        return webClient.get()
                .uri(baseUrl + "/user/account?cookie={cookie}", cookie)
                .retrieve()
                .bodyToMono(JsonNode.class)
                .map(jsonNode -> jsonNode.has("profile") && !jsonNode.get("profile").isNull())
                .onErrorReturn(false);
    }

    // UPDATED: Renamed method and removed encoding.
    private String getCookie() {
        return currentCookie != null ? currentCookie : "";
    }

    /** 是否已配置可用的网易云 cookie（非空且非占位符） */
    public boolean isCookieConfigured() {
        return StringUtils.hasText(neteaseConfig.getCookie())
                && !"YOUR_NETEASE_COOKIE_STRING_HERE".equals(neteaseConfig.getCookie());
    }

    /** 拉取私人FM 推荐（返回原始 JSON，解析在 PrivateDjService） */
    public Mono<JsonNode> fetchPersonalFm() {
        ensureConfigured();
        return webClient.get()
                .uri(baseUrl + "/personal_fm?cookie={cookie}", getCookie())
                .retrieve()
                .bodyToMono(JsonNode.class);
    }

    /** 拉取私人DJ 推荐（经纬度可选，可为 null） */
    public Mono<JsonNode> fetchAidjRcmd(Double latitude, Double longitude) {
        ensureConfigured();
        if (latitude != null) {
            return webClient.get()
                    .uri(baseUrl + "/aidj/content/rcmd?cookie={cookie}&latitude={lat}&longitude={lon}",
                            getCookie(), latitude, longitude)
                    .retrieve()
                    .bodyToMono(JsonNode.class);
        }
        return webClient.get()
                .uri(baseUrl + "/aidj/content/rcmd?cookie={cookie}", getCookie())
                .retrieve()
                .bodyToMono(JsonNode.class);
    }

    // Helper to force HTTPS
    private String upgradeToHttps(String url) {
        if (url != null && url.startsWith("http://")) {
            return url.replace("http://", "https://");
        }
        return url;
    }


    @Override
    public String getPlatformName() {
        return PLATFORM;
    }

    private Mono<ApiRequestException> handleApiError(String apiName, org.springframework.web.reactive.function.client.ClientResponse response) {
        return response.bodyToMono(String.class)
                .defaultIfEmpty("")
                .map(errorBody -> {
                    String message = String.format("Netease API '%s' failed with status %d: %s",
                            apiName, response.statusCode().value(), errorBody);
                    if (response.statusCode().isSameCodeAs(HttpStatus.BAD_GATEWAY) && errorBody.contains("ECONNRESET")) {
                        return new UpstreamConnectionResetException(message);
                    }
                    return new ApiRequestException(message);
                });
    }

    private Mono<JsonNode> getJson(String apiName, String endpoint, Object... uriVariables) {
        return webClient.get()
                .uri(baseUrl + endpoint, uriVariables)
                .retrieve()
                .onStatus(HttpStatusCode::isError, response -> handleApiError(apiName, response))
                .bodyToMono(JsonNode.class)
                .doOnNext(json -> {
                    if (json.path("code").asInt() == 502
                            && (json.path("msg").asText().contains("ECONNRESET")
                            || json.path("message").asText().contains("ECONNRESET"))) {
                        throw new UpstreamConnectionResetException(
                                "Netease API '" + apiName + "' returned code 502: ECONNRESET");
                    }
                });
    }

    private static final class UpstreamConnectionResetException extends ApiRequestException {
        private UpstreamConnectionResetException(String message) {
            super(message);
        }
    }

    @Override
    public Mono<List<Music>> findPlaylistCandidates(String playlistId, String keyword) {
        // Keep the original array contract for clients that only understand ranked hits.
        return lookup(playlistId, keyword, false).map(PlaylistLookup::songs);
    }

    @Override
    public Mono<PlaylistLookup> lookupPlaylist(String playlistId, String keyword) {
        return lookup(playlistId, keyword, true);
    }

    private Mono<PlaylistLookup> lookup(String playlistId, String keyword, boolean includeIndex) {
        ensureConfigured();
        return getJson("playlist index", "/playlist/detail?id={id}&cookie={cookie}", playlistId, getCookie())
                .flatMap(json -> {
                    JsonNode playlist = json.path("playlist");
                    JsonNode ids = playlist.path("trackIds");
                    if (json.path("code").asInt(200) != 200 || !ids.isArray()) {
                        return Mono.error(new ApiRequestException("网易云未返回歌单索引"));
                    }

                    // A large playlist can have thousands of IDs but only the first 1000 titles.
                    var entries = new HashMap<String, Music>();
                    if (includeIndex) {
                        for (JsonNode track : playlist.path("tracks")) {
                            Music song = playlistTrack(track);
                            if (!song.id().isBlank() && !song.name().isBlank() && !song.artists().isEmpty()
                                    && song.artists().stream().noneMatch(String::isBlank)) {
                                entries.put(song.id(), song);
                            }
                        }
                    }
                    if (!ids.isEmpty() && ids.size() == playlist.path("trackCount").asInt(-1)
                            && entries.size() >= ids.size()) {
                        List<Music> ordered = inPlaylistOrder(ids, new HashMap<>(entries));
                        if (ordered.size() == ids.size()) {
                            return Mono.just(new PlaylistLookup(ordered, true));
                        }
                    }

                    // Bound the partial response. The client applies its full multi-term filter.
                    String first = keyword.strip().split("(?U)\\s+", 2)[0].toLowerCase(Locale.ROOT);
                    entries.values().removeIf(song -> !song.name().toLowerCase(Locale.ROOT).contains(first)
                            && song.artists().stream().noneMatch(a -> a.toLowerCase(Locale.ROOT).contains(first)));
                    Mono<List<Music>> ranked = searchMusic(keyword);
                    if (!entries.isEmpty()) {
                        // A slow global search must not discard titles already present in the index.
                        ranked = ranked.timeout(Duration.ofMillis(1500)).onErrorReturn(List.of());
                    }
                    return ranked.map(candidates -> {
                        for (Music song : candidates) {
                            if (!song.id().isBlank()) entries.putIfAbsent(song.id(), song);
                        }
                        return new PlaylistLookup(inPlaylistOrder(ids, entries), false);
                    });
                });
    }

    private static List<Music> inPlaylistOrder(JsonNode ids, Map<String, Music> entries) {
        List<Music> matches = new ArrayList<>();
        for (JsonNode item : ids) {
            if (entries.isEmpty()) break;
            Music match = entries.remove(item.path("id").asText());
            if (match != null) matches.add(match);
        }
        return matches;
    }

    @Override
    public Mono<List<Music>> searchMusic(String keyword) {
        ensureConfigured();
        return webClient.get()
                .uri(baseUrl + "/search?keywords={keyword}&cookie={cookie}", keyword, getCookie())
                .retrieve()
                .onStatus(HttpStatusCode::isError, response -> handleApiError("search", response))
                .bodyToMono(JsonNode.class)
                .map(jsonNode -> {
                    List<Music> musicList = new ArrayList<>();
                    JsonNode songs = jsonNode.path("result").path("songs");
                    if (songs.isArray()) {
                        for (JsonNode song : songs) {
                            List<String> artists = new ArrayList<>();
                            JsonNode artistNode = song.has("artists") ? song.path("artists") : song.path("ar");
                            artistNode.forEach(artist -> artists.add(artist.path("name").asText()));
                            musicList.add(new Music(
                                    song.path("id").asText(),
                                    song.path("name").asText(),
                                    artists,
                                    song.path("dt").asLong(song.path("duration").asLong()),
                                    PLATFORM,
                                    upgradeToHttps(song.path("al").path("picUrl").asText(
                                            song.path("album").path("picUrl").asText()))
                            ));
                        }
                    }
                    return musicList;
                });
    }

    @Override
    public Mono<PlayableMusic> getPlayableMusic(String musicId) {
        ensureConfigured();
        Mono<Music> musicDetailsMono = getMusicDetails(musicId);
        // 优先 xeapi /song/url/v1（支持更高音质），失败（404 或空 url）自动回退 eapi /song/url
        Mono<String> musicUrlMono = resolveSongUrl(musicId);

        return Mono.zip(musicDetailsMono, musicUrlMono)
                .map(tuple -> new PlayableMusic(
                        tuple.getT1().id(),
                        tuple.getT1().name(),
                        tuple.getT1().artists(),
                        tuple.getT1().duration(),
                        tuple.getT1().platform(),
                        upgradeToHttps(tuple.getT2()),
                        upgradeToHttps(tuple.getT1().coverUrl()),
                        false
                ));
    }

    /**
     * 私人FM/DJ 推荐歌曲的播放直链（与普通点播一致的回退策略：xeapi 优先、eapi 兜底）。
     * 从段信息直接构造，省一次 /song/detail。
     */
    public Mono<String> getFmDjSongUrl(String musicId) {
        return resolveSongUrl(musicId).map(this::upgradeToHttps);
    }

    /**
     * 歌曲直链：先尝试 xeapi /song/url/v1（高音质档位），
     * 出错或返回空 url 时回退到 eapi /song/url（br 码率，稳定）。
     * 部署环境的 api-enhanced 若 xeapi 公钥未就绪，/song/url/v1 会一律 404，这里自动降级不影响播放。
     */
    private Mono<String> resolveSongUrl(String musicId) {
        return songUrl("/song/url/v1?id={id}&level={quality}&cookie={cookie}", musicId, quality)
                .timeout(Duration.ofSeconds(5))
                .onErrorResume(error -> songUrl("/song/url?id={id}&br={quality}&cookie={cookie}",
                        musicId, resolveBr(quality)).retryWhen(RETRY_CONNECTION_RESET));
    }

    private Mono<String> songUrl(String endpoint, String id, Object level) {
        ensureConfigured();
        return getJson("get song URL", endpoint, id, level, getCookie())
                .map(json -> json.path("data").path(0).path("url").asText("").trim())
                .filter(url -> {
                    try {
                        var uri = URI.create(url);
                        return uri.getHost() != null && ("https".equalsIgnoreCase(uri.getScheme()) || "http".equalsIgnoreCase(uri.getScheme()));
                    } catch (IllegalArgumentException ignored) { return false; }
                })
                .switchIfEmpty(Mono.error(new ApiRequestException("未取得可播放的网易云音频地址")));
    }

    /** 将 level 音质档位映射为 eapi /song/url 的 br 码率（exhigh≈320k 高音质） */
    int resolveBr(String level) {
        if (level == null) return 320_000;
        return switch (level.toLowerCase()) {
            case "standard" -> 128_000;
            case "higher" -> 192_000;
            case "lossless", "hires", "jymaster", "sky", "jyeffect" -> 999_000;
            default -> 320_000;
        };
    }

    private Mono<Music> getMusicDetails(String musicId) {
        ensureConfigured();
        return getJson("get song detail", "/song/detail?ids={musicId}&cookie={cookie}", musicId, getCookie())
                .retryWhen(RETRY_CONNECTION_RESET)
                .map(jsonNode -> {
                    JsonNode song = jsonNode.path("songs").get(0);
                    List<String> artists = new ArrayList<>();
                    JsonNode artistNode = song.has("artists") ? song.path("artists") : song.path("ar");
                    artistNode.forEach(artist -> artists.add(artist.path("name").asText()));
                    return new Music(
                            song.path("id").asText(),
                            song.path("name").asText(),
                            artists,
                            song.path("dt").asLong(),
                            PLATFORM,
                            upgradeToHttps(song.path("al").path("picUrl").asText())
                    );
                });
    }

    @Override
    public Mono<List<Playlist>> getUserPlaylists(String userId) {
        ensureConfigured();
        return getJson("get user playlists", "/user/playlist?uid={userId}&cookie={cookie}", userId, getCookie())
                .retryWhen(RETRY_CONNECTION_RESET)
                .switchIfEmpty(Mono.error(new ApiRequestException("网易云歌单列表没有返回数据，请重试")))
                .map(jsonNode -> {
                    int code = jsonNode.path("code").asInt(200);
                    if (code != 200 || !jsonNode.path("playlist").isArray()) {
                        throw new ApiRequestException("网易云歌单列表加载失败（" + code + "）");
                    }
                    List<Playlist> playlists = new ArrayList<>();
                    jsonNode.path("playlist").forEach(pl -> playlists.add(new Playlist(
                            pl.path("id").asText(),
                            pl.path("name").asText(),
                            upgradeToHttps(pl.path("coverImgUrl").asText()),
                            pl.path("trackCount").asInt(),
                            PLATFORM
                    )));
                    return playlists;
                });
    }

    @Override
    public Mono<List<Music>> getPlaylistMusics(String playlistId, int offset, int limit) {
        ensureConfigured();
        return getJson("get playlist tracks", "/playlist/track/all?id={playlistId}&limit={limit}&offset={offset}&cookie={cookie}",
                playlistId, limit, offset, getCookie())
                .retryWhen(RETRY_CONNECTION_RESET)
                .switchIfEmpty(Mono.error(new ApiRequestException("网易云歌单接口没有返回数据，请重试")))
                .map(jsonNode -> {
                    int code = jsonNode.path("code").asInt(200);
                    if (code != 200 || !jsonNode.path("songs").isArray()) {
                        throw new ApiRequestException("网易云歌单加载失败（" + code + "）");
                    }
                    return StreamSupport.stream(jsonNode.path("songs").spliterator(), false)
                            .map(this::playlistTrack).toList();
                });
    }

    private Music playlistTrack(JsonNode song) {
        JsonNode artistNode = song.has("artists") ? song.path("artists") : song.path("ar");
        List<String> artists = StreamSupport.stream(artistNode.spliterator(), false)
                .map(artist -> artist.path("name").asText("")).toList();
        return new Music(song.path("id").asText(""), song.path("name").asText(""), artists,
                song.path("dt").asLong(), PLATFORM, upgradeToHttps(song.path("al").path("picUrl").asText()));
    }

    @Override
    public Mono<List<UserSearchResult>> searchUsers(String keyword) {
        ensureConfigured();
        // type=1002 表示搜索用户
        return webClient.get()
                .uri(baseUrl + "/search?keywords={keyword}&type=1002&cookie={cookie}", keyword, getCookie())
                .retrieve()
                .bodyToMono(JsonNode.class)
                .map(jsonNode -> {
                    List<UserSearchResult> users = new ArrayList<>();
                    // 网易云返回结构: result.userprofiles
                    JsonNode profiles = jsonNode.path("result").path("userprofiles");
                    if (profiles.isArray()) {
                        profiles.forEach(u -> users.add(new UserSearchResult(
                                u.path("userId").asText(),
                                u.path("nickname").asText(),
                                upgradeToHttps(u.path("avatarUrl").asText()),
                                PLATFORM
                        )));
                    }
                    return users;
                });
    }

    /**
     * 一次 /lyric 请求同时取原文（lrc.lyric）与翻译（tlyric.lyric）。
     * 网易云接口两个字段在同一次响应里，禁止为翻译再发一次请求。
     */
    @Override
    public Mono<LyricsResponse> getLyrics(String musicId) {
        ensureConfigured();
        return webClient.get()
                .uri(baseUrl + "/lyric?id={id}", musicId)
                .retrieve()
                .bodyToMono(JsonNode.class)
                .filter(json -> json.isObject() && (!json.has("code") || json.path("code").asInt() == 200))
                .switchIfEmpty(Mono.error(new ApiRequestException("网易云歌词服务暂不可用")))
                .map(NeteaseMusicApiService::parseLyrics)
                .onErrorMap(error -> new ApiRequestException("网易云歌词服务暂不可用"));
    }

    /** 兼容旧接口：GET /api/music/lyric/... 仍然只返回原文字符串。 */
    @Override
    public Mono<String> getLyric(String musicId) {
        return getLyrics(musicId).map(LyricsResponse::original).onErrorReturn("");
    }

    /** 解析 /lyric 响应；缺失/为 null 的轨道返回空字符串。 */
    static LyricsResponse parseLyrics(JsonNode json) {
        if (json == null) return LyricsResponse.EMPTY;
        JsonNode noLyric = json.path("nolyric");
        // 网易用 nolyric=true 标记纯音乐；兼容少数返回 1 的旧响应
        boolean instrumental = noLyric.asBoolean(false) || noLyric.asInt(0) == 1;
        return new LyricsResponse(
                textOrEmpty(json.path("lrc").path("lyric")),
                textOrEmpty(json.path("tlyric").path("lyric")),
                instrumental);
    }

    private static String textOrEmpty(JsonNode node) {
        if (node == null || node.isMissingNode() || node.isNull()) return "";
        return node.asText("");
    }
}
