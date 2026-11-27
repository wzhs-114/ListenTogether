package org.thornex.musicparty.service.api;

import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;
import org.springframework.http.HttpHeaders;
import org.springframework.http.HttpStatus;
import org.springframework.http.MediaType;
import org.springframework.web.reactive.function.client.ClientResponse;
import org.springframework.web.reactive.function.client.WebClient;
import org.thornex.musicparty.config.AppProperties;
import org.thornex.musicparty.dto.LyricsResponse;
import org.thornex.musicparty.exception.ApiRequestException;
import org.thornex.musicparty.service.LocalCacheService;
import reactor.core.publisher.Mono;

import java.util.concurrent.atomic.AtomicInteger;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;

/**
 * 双轨歌词：网易云一次请求同时返回 lrc.lyric + tlyric.lyric；旧接口保持纯字符串；
 * B 站保持无歌词行为。
 */
class NeteaseLyricsTest {

    private NeteaseMusicApiService serviceWithBody(String jsonBody, AtomicInteger requests) {
        WebClient client = WebClient.builder()
                .exchangeFunction(request -> {
                    requests.incrementAndGet();
                    return Mono.just(ClientResponse.create(HttpStatus.OK)
                            .header(HttpHeaders.CONTENT_TYPE, MediaType.APPLICATION_JSON_VALUE)
                            .body(jsonBody)
                            .build());
                })
                .build();
        AppProperties props = new AppProperties();
        props.getNetease().setCookie("MUSIC_U=test-cookie");
        return new NeteaseMusicApiService(client, props);
    }

    @Test
    void fetchesOriginalAndTranslatedInSingleRequest() {
        AtomicInteger requests = new AtomicInteger();
        NeteaseMusicApiService service = serviceWithBody(
                "{\"lrc\":{\"lyric\":\"[00:01.00]Hello\"},"
                        + "\"tlyric\":{\"lyric\":\"[00:01.00]你好\"}}",
                requests);

        LyricsResponse lyrics = service.getLyrics("123").block();

        assertNotNull(lyrics);
        assertEquals("[00:01.00]Hello", lyrics.original());
        assertEquals("[00:01.00]你好", lyrics.translated());
        assertFalse(lyrics.instrumental(), "有歌词的普通歌曲不是纯音乐");
        assertEquals(1, requests.get(), "双轨歌词必须一次请求取回");
    }

    @Test
    void nolyricMarksInstrumental() {
        AtomicInteger requests = new AtomicInteger();
        NeteaseMusicApiService service = serviceWithBody(
                "{\"nolyric\":true,\"lrc\":{\"lyric\":\"\"},\"tlyric\":{\"lyric\":\"\"}}",
                requests);

        LyricsResponse lyrics = service.getLyrics("123").block();

        assertNotNull(lyrics);
        assertEquals("", lyrics.original());
        assertEquals("", lyrics.translated());
        assertTrue(lyrics.instrumental(), "网易 nolyric=true 必须映射为 instrumental");
    }

    @Test
    void nolyricNumericOneAlsoMarksInstrumental() throws Exception {
        LyricsResponse parsed = NeteaseMusicApiService.parseLyrics(
                new ObjectMapper().readTree("{\"nolyric\":1,\"lrc\":{\"lyric\":\"\"}}"));

        assertTrue(parsed.instrumental());
    }

    @Test
    void missingNolyricDefaultsToNotInstrumental() throws Exception {
        LyricsResponse parsed = NeteaseMusicApiService.parseLyrics(
                new ObjectMapper().readTree("{\"lrc\":{\"lyric\":\"[00:01.00]Hello\"}}"));

        assertFalse(parsed.instrumental(), "未知/缺失 nolyric 必须为 false");
    }

    @Test
    void legacyEndpointStillReturnsOriginalString() {
        AtomicInteger requests = new AtomicInteger();
        NeteaseMusicApiService service = serviceWithBody(
                "{\"lrc\":{\"lyric\":\"[00:01.00]Hello\"},"
                        + "\"tlyric\":{\"lyric\":\"[00:01.00]你好\"}}",
                requests);

        String legacy = service.getLyric("123").block();

        assertEquals("[00:01.00]Hello", legacy);
    }

    @Test
    void missingTranslatedTrackBecomesEmptyString() {
        AtomicInteger requests = new AtomicInteger();
        NeteaseMusicApiService service = serviceWithBody(
                "{\"lrc\":{\"lyric\":\"[00:01.00]Hello\"}}", requests);

        LyricsResponse lyrics = service.getLyrics("123").block();

        assertNotNull(lyrics);
        assertEquals("[00:01.00]Hello", lyrics.original());
        assertEquals("", lyrics.translated());
        assertFalse(lyrics.instrumental());
    }

    @Test
    void missingLyricsSectionReturnsEmptyPair() throws Exception {
        LyricsResponse parsed = NeteaseMusicApiService.parseLyrics(
                new ObjectMapper().readTree("{\"code\":200}"));

        assertEquals("", parsed.original());
        assertEquals("", parsed.translated());
        assertFalse(parsed.instrumental());
    }

    @Test
    void temporaryProviderFailureIsNotAnEmptySuccessForTheNewEndpoint() {
        AtomicInteger requests = new AtomicInteger();
        NeteaseMusicApiService service = serviceWithBody("{\"code\":503}", requests);
        assertThrows(ApiRequestException.class, () -> service.getLyrics("123").block());
        assertEquals("", service.getLyric("123").block(), "old endpoint preserves its empty-string fallback");
        assertEquals(2, requests.get());
    }

    @Test
    void successfulEmptyLyricsRemainEmpty() {
        NeteaseMusicApiService service = serviceWithBody("{\"code\":200}", new AtomicInteger());
        assertEquals(LyricsResponse.EMPTY, service.getLyrics("123").block());
    }

    @Test
    void bilibiliKeepsEmptyLyricsBehavior() {
        BilibiliMusicApiService bilibili = new BilibiliMusicApiService(
                mockWebClient(), new AppProperties(), mock(LocalCacheService.class),
                org.mockito.Mockito.mock(BilibiliWbiService.class),
                org.mockito.Mockito.mock(BilibiliCookieService.class));

        LyricsResponse lyrics = bilibili.getLyrics("BV1xx411c7mD").block();

        assertNotNull(lyrics);
        assertEquals("", lyrics.original());
        assertEquals("", lyrics.translated());
        assertFalse(lyrics.instrumental(), "B 站未知/空歌词不是纯音乐");
    }

    @Test
    void lyricsJsonContractIncludesInstrumental() throws Exception {
        ObjectMapper mapper = new ObjectMapper();

        String normal = mapper.writeValueAsString(new LyricsResponse("a", "b"));
        assertEquals("{\"original\":\"a\",\"translated\":\"b\",\"instrumental\":false}", normal);

        String instrumental = mapper.writeValueAsString(new LyricsResponse("", "", true));
        assertEquals("{\"original\":\"\",\"translated\":\"\",\"instrumental\":true}", instrumental);
    }

    @Test
    void twoArgConstructorDefaultsToNotInstrumental() {
        LyricsResponse response = new LyricsResponse("a", "b");

        assertEquals("a", response.original());
        assertEquals("b", response.translated());
        assertFalse(response.instrumental(), "2 参数构造必须保持兼容并默认非纯音乐");
    }

    private static WebClient mockWebClient() {
        return WebClient.builder().build();
    }
}
