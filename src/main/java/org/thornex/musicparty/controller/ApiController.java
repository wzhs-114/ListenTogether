package org.thornex.musicparty.controller;

import org.springframework.http.CacheControl;
import org.springframework.http.HttpStatus;
import org.springframework.http.MediaType;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.*;
import org.thornex.musicparty.config.AppProperties;
import org.thornex.musicparty.dto.CoverImage;
import org.thornex.musicparty.dto.LyricsResponse;
import org.thornex.musicparty.dto.Music;
import org.thornex.musicparty.dto.Playlist;
import org.thornex.musicparty.dto.UserSearchResult;
import org.thornex.musicparty.exception.ApiRequestException;
import org.thornex.musicparty.exception.CoverProxyException;
import org.thornex.musicparty.service.CoverColorMetadata;
import org.thornex.musicparty.service.CoverProxyService;
import org.thornex.musicparty.service.api.IMusicApiService;
import reactor.core.publisher.Mono;

import java.time.Duration;
import java.util.List;
import java.util.Map;
import java.util.function.Function;
import java.util.stream.Collectors;
@RestController
@RequestMapping("/api")
public class ApiController {

    /** 封面代理的 Servlet 线程等待上限（服务内部 5s 超时，这里留出余量）。 */
    private static final Duration COVER_BLOCK_TIMEOUT = Duration.ofSeconds(8);

    private final Map<String, IMusicApiService> apiServiceMap;
    private final AppProperties appProperties;
    private final CoverProxyService coverProxyService;

    public ApiController(List<IMusicApiService> apiServices, AppProperties appProperties,
                         CoverProxyService coverProxyService) {
        this.apiServiceMap = apiServices.stream()
                .collect(Collectors.toMap(IMusicApiService::getPlatformName, Function.identity()));
        this.appProperties = appProperties;
        this.coverProxyService = coverProxyService;
    }

    @GetMapping("/config")
    public Map<String, String> getConfig() {
        return Map.of(
                "authorName", appProperties.getAuthorName(),
                "backWords", appProperties.getBackWords()
        );
    }

    private IMusicApiService getService(String platform) {
        if ("netease".equalsIgnoreCase(platform) && !appProperties.getNetease().isEnabled()) {
            throw new ApiRequestException("网易云音乐源已被禁用");
        }
        if ("bilibili".equalsIgnoreCase(platform) && !appProperties.getBilibili().isEnabled()) {
            throw new ApiRequestException("Bilibili 源已被禁用");
        }

        IMusicApiService service = apiServiceMap.get(platform);
        if (service == null) {
            throw new ApiRequestException("Platform not supported: " + platform);
        }
        return service;
    }

    private static <T> Mono<T> boundedSearch(Mono<T> search) {
        return search.timeout(Duration.ofSeconds(8), Mono.error(new ApiRequestException("搜索音源超时，请稍后重试")));
    }

    @GetMapping("/search/{platform}/{keyword}")
    public Mono<List<Music>> searchMusic(@PathVariable String platform, @PathVariable String keyword) {
        return boundedSearch(getService(platform).searchMusic(keyword));
    }

    @GetMapping("/user/playlists/{platform}/{userId}")
    public Mono<List<Playlist>> getUserPlaylists(@PathVariable String platform, @PathVariable String userId) {
        return getService(platform).getUserPlaylists(userId);
    }

    @GetMapping("/playlist/songs/{platform}/{playlistId}")
    public Mono<?> getPlaylistSongs(@PathVariable String platform,
                                    @PathVariable String playlistId,
                                    @RequestParam(defaultValue = "0") int offset,
                                    @RequestParam(defaultValue = "20") int limit,
                                    @RequestParam(defaultValue = "false") boolean pageInfo) {
        IMusicApiService service = getService(platform);
        return pageInfo ? service.getPlaylistPage(playlistId, offset, limit)
                : service.getPlaylistMusics(playlistId, offset, limit);
    }

    @GetMapping("/playlist/matches/{platform}/{playlistId}")
    public Mono<?> playlistMatches(@PathVariable String platform, @PathVariable String playlistId,
                                   @RequestParam String keyword,
                                   @RequestParam(defaultValue = "false") boolean includeIndex) {
        String query = keyword.strip();
        if (!playlistId.matches("[0-9]{1,24}") || query.isEmpty() || query.length() > 128) {
            return Mono.just(List.of());
        }
        IMusicApiService service = getService(platform);
        return includeIndex ? boundedSearch(service.lookupPlaylist(playlistId, query))
                : boundedSearch(service.findPlaylistCandidates(playlistId, query));
    }

    @GetMapping("/user/search/{platform}/{keyword}")
    public Mono<List<UserSearchResult>> searchUsers(@PathVariable String platform, @PathVariable String keyword) {
        return boundedSearch(getService(platform).searchUsers(keyword));
    }

    /** 新接口：双轨歌词 JSON {"original":"...","translated":"..."}。 */
    @GetMapping("/music/lyrics/{platform}/{musicId}")
    public Mono<LyricsResponse> getLyrics(@PathVariable String platform, @PathVariable String musicId) {
        return getService(platform).getLyrics(musicId);
    }

    /** 旧接口：保持返回纯原文字符串，兼容既有前端。 */
    @GetMapping("/music/lyric/{platform}/{musicId}")
    public Mono<String> getLyric(@PathVariable String platform, @PathVariable String musicId) {
        return getService(platform).getLyric(musicId);
    }

    /**
     * 同源封面代理：只接受平台 + 曲目 id，封面 URL 必须来自服务端已知的当前歌曲/队列，
     * 不接受任意 URL 参数（防 SSRF / 开放代理）。
     */
    @GetMapping("/music/cover/{platform}/{musicId}")
    public ResponseEntity<?> getCover(@PathVariable String platform, @PathVariable String musicId) {
        // 在 Servlet 线程等待有超时上限的封面代理结果（服务内部 5s，block 8s 兜底），
        // 以便在同一处统一返回成功图片或明确的失败 HTTP 状态。
        try {
            CoverImage image = coverProxyService.fetchCover(platform, musicId)
                    .block(COVER_BLOCK_TIMEOUT);
            if (image == null) {
                return coverError(HttpStatus.BAD_GATEWAY, "封面获取失败");
            }
            ResponseEntity.BodyBuilder response = ResponseEntity.ok()
                    .contentType(MediaType.parseMediaType(image.contentType()))
                    .cacheControl(CacheControl.maxAge(Duration.ofHours(6)).cachePublic());
            // 只透传服务层已严格校验并规范化的颜色串；缺失时省略该头，图片照常返回。
            if (image.colorMetadata() != null && !image.colorMetadata().isEmpty()) {
                response.header(CoverColorMetadata.RESPONSE_HEADER, image.colorMetadata());
            }
            return response.body(image.bytes());
        } catch (CoverProxyException ex) {
            return coverError(ex.getStatus(), ex.getMessage());
        } catch (IllegalStateException ex) {
            // block 超时（服务内部超时通常已先转成 CoverProxyException，这里是最后兜底）
            return coverError(HttpStatus.GATEWAY_TIMEOUT, "封面获取超时");
        }
    }

    private ResponseEntity<?> coverError(HttpStatus status, String message) {
        return ResponseEntity.status(status)
                .contentType(MediaType.APPLICATION_JSON)
                .body(Map.of("message", message, "status", status.value()));
    }
}
