package org.thornex.musicparty.service.api;

import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.CsvSource;
import org.springframework.http.HttpHeaders;
import org.springframework.http.HttpStatus;
import org.springframework.http.MediaType;
import org.springframework.web.reactive.function.client.ClientResponse;
import org.springframework.web.reactive.function.client.WebClient;
import org.thornex.musicparty.config.AppProperties;
import org.thornex.musicparty.exception.ApiRequestException;
import reactor.core.publisher.Mono;

import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.IntFunction;

import static org.junit.jupiter.api.Assertions.*;

class NeteaseMusicApiServiceTest {

    private static final String RESET = """
            {"code":502,"msg":"read ECONNRESET"}
            """;
    private static final String PLAYABLE_URL = "https://example.test/song.mp3";

    private AppProperties props;
    private NeteaseMusicApiService service;

    @BeforeEach
    void setUp() {
        props = new AppProperties();
        props.getNetease().setQuality("exhigh");
        service = new NeteaseMusicApiService(WebClient.builder().build(), props);
    }

    @Test
    void quickSearchReturnsOnlyIndexedSongsWithoutScanningPages() {
        props.getNetease().setCookie("fixture");
        props.getNetease().setBaseUrl("http://localhost");
        var calls = new AtomicInteger();
        var client = WebClient.builder().exchangeFunction(req -> {
            calls.incrementAndGet();
            String body = switch (req.url().getPath()) {
                case "/playlist/detail" -> """
                        {"code":200,"playlist":{"trackIds":[{"id":1197},{"id":201},{"id":201}]}}
                        """;
                case "/search" -> """
                        {"result":{"songs":[{"id":201},{"id":42},{"id":1197,"name":"回声","duration":42000}]}}
                        """;
                default -> throw new AssertionError("unexpected playlist request");
            };
            return Mono.just(ClientResponse.create(HttpStatus.OK)
                    .header(HttpHeaders.CONTENT_TYPE, MediaType.APPLICATION_JSON_VALUE).body(body).build());
        }).build();
        var hits = new NeteaseMusicApiService(client, props).findPlaylistCandidates("10", "回声").block();
        assertEquals(2, calls.get());
        assertEquals(2, hits.size());
        assertEquals("1197", hits.getFirst().id());
        assertEquals(42000, hits.getFirst().duration());
        assertEquals("201", hits.getLast().id());
    }

    @Test
    void completeIndexSkipsGlobalSearchAndUsesPlaylistOrderEvenForAMiss() {
        var api = indexedPlaylist("""
                {"trackCount":2,"trackIds":[{"id":2},{"id":1}],"tracks":[
                  {"id":1,"name":"山","ar":[{"name":"甲"}]},
                  {"id":2,"name":"海","ar":[{"name":"乙"}]},
                  {"id":9,"name":"歌单外","ar":[{"name":"丙"}]}]}
                """, null);
        var result = api.lookupPlaylist("10", "不存在").block();
        assertTrue(result.complete());
        assertEquals(2, result.songs().size());
        assertEquals("海", result.songs().getFirst().name());
        assertEquals("山", result.songs().getLast().name());
    }

    @Test
    void partialIndexRetainsLocalMatchesMissingFromRankedSearchAndRejectsOutsiders() {
        var api = indexedPlaylist("""
                {"trackCount":3,"trackIds":[{"id":1},{"id":2},{"id":3}],
                 "tracks":[{"id":1,"name":"回声现场版","ar":[{"name":"乙"}]}]}
                """, """
                {"result":{"songs":[{"id":9,"name":"回声"},{"id":3,"name":"回声","artists":[{"name":"甲"}]}]}}
                """);
        var result = api.lookupPlaylist("10", "回声").block();
        assertFalse(result.complete());
        assertEquals(2, result.songs().size());
        assertEquals("1", result.songs().getFirst().id());
        assertEquals("3", result.songs().getLast().id());
    }

    @Test
    void unavailableGlobalSearchStillReturnsKnownTitles() {
        var api = indexedPlaylist("""
                {"trackCount":2,"trackIds":[{"id":1},{"id":2}],
                 "tracks":[{"id":1,"name":"回声","ar":[{"name":"甲"}]}]}
                """, "offline");
        var result = api.lookupPlaylist("10", "甲　回声").block();
        assertFalse(result.complete());
        assertEquals("1", result.songs().getFirst().id());
    }

    @Test
    void truncatedIdsAndMissingTitlesCannotProveAnAbsence() {
        for (var playlist : new String[]{
                """
                {"trackCount":2,"trackIds":[{"id":1}],"tracks":[{"id":1,"name":"山","ar":[{"name":"甲"}]}]}
                """, """
                {"trackCount":1,"trackIds":[{"id":1}],"tracks":[{"id":1,"ar":[{"name":"甲"}]}]}
                """, """
                {"trackCount":1,"trackIds":[{"id":1}],"tracks":[{"id":2,"name":"山","ar":[{"name":"甲"}]}]}
                """}) {
            var api = indexedPlaylist(playlist, "{\"result\":{}}");
            assertFalse(api.lookupPlaylist("10", "不存在").block().complete());
        }
    }

    private NeteaseMusicApiService indexedPlaylist(String playlist, String search) {
        props.getNetease().setCookie("fixture");
        props.getNetease().setBaseUrl("http://localhost");
        var client = WebClient.builder().exchangeFunction(req -> {
            String body = switch (req.url().getPath()) {
                case "/playlist/detail" -> "{\"code\":200,\"playlist\":" + playlist + "}";
                case "/search" -> {
                    if (search == null) throw new AssertionError("unnecessary global search");
                    yield search;
                }
                default -> throw new AssertionError("unexpected request");
            };
            if ("offline".equals(body)) return Mono.error(new ApiRequestException("search unavailable"));
            return Mono.just(ClientResponse.create(HttpStatus.OK)
                    .header(HttpHeaders.CONTENT_TYPE, MediaType.APPLICATION_JSON_VALUE).body(body).build());
        }).build();
        return new NeteaseMusicApiService(client, props);
    }

    @Test
    void isCookieConfiguredReflectsCookieState() {
        assertFalse(service.isCookieConfigured(), "未配置应为 false");
        props.getNetease().setCookie("MUSIC_U=abc; __csrf=def");
        assertTrue(service.isCookieConfigured(), "已配置应为 true");
        props.getNetease().setCookie("YOUR_NETEASE_COOKIE_STRING_HERE");
        assertFalse(service.isCookieConfigured(), "占位符不算配置");
    }

    @Test
    void resolveBrMapsLevelToBitrate() {
        assertEquals(320_000, service.resolveBr("exhigh"));
        assertEquals(320_000, service.resolveBr("EXHIGH"));
        assertEquals(128_000, service.resolveBr("standard"));
        assertEquals(192_000, service.resolveBr("higher"));
        assertEquals(999_000, service.resolveBr("lossless"));
        assertEquals(999_000, service.resolveBr("hires"));
        assertEquals(320_000, service.resolveBr("unknown"));
        assertEquals(320_000, service.resolveBr(null));
    }

    @Test
    void distinguishesPlaylistBusinessErrorFromAnEmptyPage() {
        props.getNetease().setBaseUrl("http://localhost");
        props.getNetease().setCookie("MUSIC_U=fixture");
        WebClient client = WebClient.builder().exchangeFunction(request -> {
            String body = request.url().getQuery().contains("offset=50") ? """
                    {"code":403,"msg":"access denied"}
                    """ : """
                    {"code":200,"songs":[]}
                    """;
            return Mono.just(response(HttpStatus.OK, body));
        }).build();
        NeteaseMusicApiService api = new NeteaseMusicApiService(client, props);

        assertFalse(api.getPlaylistPage("123", 0, 50).block().hasMore());
        assertThrows(ApiRequestException.class, () -> api.getPlaylistPage("123", 50, 50).block());
    }

    @Test
    void recoversSongUrlAfterTwoConsecutiveFallbackResets() {
        AtomicInteger details = new AtomicInteger();
        AtomicInteger primary = new AtomicInteger();
        AtomicInteger fallback = new AtomicInteger();
        NeteaseMusicApiService api = withSongUrlResponses(details, primary, fallback, attempt ->
                attempt <= 2 ? response(HttpStatus.BAD_GATEWAY, RESET) : playableResponse());

        assertEquals(PLAYABLE_URL, api.getPlayableMusic("123").block().url());
        assertEquals(1, details.get());
        assertEquals(1, primary.get());
        assertEquals(3, fallback.get());
    }

    @Test
    void capsFallbackRetriesAndPreservesTheOriginalFailure() {
        AtomicInteger fallback = new AtomicInteger();
        NeteaseMusicApiService api = withSongUrlResponses(new AtomicInteger(), new AtomicInteger(), fallback,
                attempt -> response(HttpStatus.BAD_GATEWAY, RESET));

        ApiRequestException error = assertThrows(ApiRequestException.class, () -> api.getPlayableMusic("123").block());
        assertTrue(error.getMessage().contains("已自动重试 3 次"));
        assertTrue(error.getCause().getMessage().contains("ECONNRESET"));
        assertEquals(4, fallback.get());
    }

    @ParameterizedTest
    @CsvSource({"BAD_GATEWAY, ETIMEDOUT", "INTERNAL_SERVER_ERROR, ECONNRESET", "FORBIDDEN, Forbidden"})
    void doesNotRetryOtherFallbackErrors(HttpStatus status, String message) {
        AtomicInteger fallback = new AtomicInteger();
        NeteaseMusicApiService api = withSongUrlResponses(new AtomicInteger(), new AtomicInteger(), fallback,
                attempt -> response(status, message));

        ApiRequestException error = assertThrows(ApiRequestException.class, () -> api.getPlayableMusic("123").block());
        assertTrue(error.getMessage().contains(message));
        assertEquals(1, fallback.get());
    }

    @Test
    void retriesPlaylistListAndRequestedPageAfterConsecutiveResets() {
        AtomicInteger listAttempts = new AtomicInteger();
        AtomicInteger pageAttempts = new AtomicInteger();
        configureFixture();
        WebClient client = WebClient.builder().exchangeFunction(request -> {
            switch (request.url().getPath()) {
                case "/user/playlist" -> {
                    if (listAttempts.incrementAndGet() <= 2) return Mono.just(response(HttpStatus.BAD_GATEWAY, RESET));
                    return Mono.just(response(HttpStatus.OK, """
                            {"code":200,"playlist":[{"id":8,"name":"Fixture","trackCount":51}]}
                            """));
                }
                case "/playlist/track/all" -> {
                    assertTrue(request.url().getQuery().contains("offset=50"));
                    if (pageAttempts.incrementAndGet() <= 2) return Mono.just(response(HttpStatus.OK, RESET));
                    return Mono.just(response(HttpStatus.OK, """
                            {"code":200,"songs":[{"id":51,"name":"Track 51"}]}
                            """));
                }
                default -> throw new AssertionError("Unexpected request: " + request.url().getPath());
            }
        }).build();
        var api = new NeteaseMusicApiService(client, props);
        assertEquals("8", api.getUserPlaylists("1").block().getFirst().id());
        assertEquals("51", api.getPlaylistPage("8", 50, 50).block().songs().getFirst().id());
        assertEquals(3, listAttempts.get());
        assertEquals(3, pageAttempts.get());
    }

    private NeteaseMusicApiService withSongUrlResponses(
            AtomicInteger details, AtomicInteger primary, AtomicInteger fallback,
            IntFunction<ClientResponse> fallbackResult) {
        configureFixture();
        WebClient client = WebClient.builder().exchangeFunction(request -> switch (request.url().getPath()) {
            case "/song/detail" -> {
                details.incrementAndGet();
                yield Mono.just(response(HttpStatus.OK, """
                        {"songs":[{"id":123,"name":"Test Song","ar":[{"name":"Artist"}],"dt":60000,
                                   "al":{"picUrl":"https://example.test/cover.png"}}]}
                        """));
            }
            case "/song/url/v1" -> {
                primary.incrementAndGet();
                yield Mono.just(response(HttpStatus.BAD_GATEWAY, RESET));
            }
            case "/song/url" -> Mono.just(fallbackResult.apply(fallback.incrementAndGet()));
            default -> throw new AssertionError("Unexpected request: " + request.url().getPath());
        }).build();
        return new NeteaseMusicApiService(client, props);
    }

    private void configureFixture() {
        props.getNetease().setBaseUrl("http://localhost");
        props.getNetease().setCookie("MUSIC_U=fixture");
    }

    private static ClientResponse playableResponse() {
        return response(HttpStatus.OK, """
                {"data":[{"url":"%s"}]}
                """.formatted(PLAYABLE_URL));
    }

    private static ClientResponse response(HttpStatus status, String body) {
        return ClientResponse.create(status)
                .header(HttpHeaders.CONTENT_TYPE, MediaType.APPLICATION_JSON_VALUE)
                .body(body)
                .build();
    }
}
