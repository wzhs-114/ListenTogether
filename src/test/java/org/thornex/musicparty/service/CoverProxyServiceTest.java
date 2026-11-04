package org.thornex.musicparty.service;

import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.core.io.buffer.DefaultDataBufferFactory;
import org.springframework.http.HttpHeaders;
import org.springframework.http.HttpStatus;
import org.springframework.web.reactive.function.client.ClientResponse;
import org.springframework.web.reactive.function.client.WebClient;
import org.thornex.musicparty.dto.CoverImage;
import org.thornex.musicparty.dto.Music;
import org.thornex.musicparty.dto.MusicQueueItem;
import org.thornex.musicparty.dto.PlayableMusic;
import org.thornex.musicparty.dto.UserSummary;
import org.thornex.musicparty.enums.QueueItemStatus;
import org.thornex.musicparty.exception.CoverProxyException;
import reactor.core.publisher.Flux;
import reactor.core.publisher.Mono;

import java.net.URI;
import java.util.List;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.concurrent.atomic.AtomicReference;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;

/**
 * 封面代理安全边界：只取服务端已知曲目、可信域名、HTTPS、无重定向、图片类型、大小限制。
 */
class CoverProxyServiceTest {

    private MusicPlayerService player;
    private MusicQueueManager queueManager;

    @BeforeEach
    void setUp() {
        player = mock(MusicPlayerService.class);
        queueManager = mock(MusicQueueManager.class);
    }

    private CoverProxyService service(WebClient client) {
        return new CoverProxyService(client, player, queueManager);
    }

    private CoverProxyService service() {
        return service(WebClient.builder().build());
    }

    private WebClient imageClient(byte[] body, String contentType, AtomicInteger calls) {
        return WebClient.builder()
                .exchangeFunction(request -> {
                    calls.incrementAndGet();
                    return Mono.just(ClientResponse.create(HttpStatus.OK)
                            .header(HttpHeaders.CONTENT_TYPE, contentType)
                            .body(Flux.just(DefaultDataBufferFactory.sharedInstance.wrap(body)))
                            .build());
                })
                .build();
    }

    // ---------- 来源解析：只允许服务端已知曲目 ----------

    @Test
    void currentTrackCoverIsResolved() {
        when(player.getCurrentMusicSnapshot()).thenReturn(new PlayableMusic(
                "m1", "Song", List.of("Artist"), 180_000, "netease",
                "https://x/1.mp3", "https://p1.music.126.net/cover.jpg", false));

        assertEquals("https://p1.music.126.net/cover.jpg",
                service().findKnownCoverUrl("netease", "m1"));
    }

    @Test
    void queueTrackCoverIsResolved() {
        MusicQueueItem item = new MusicQueueItem(
                "q1",
                new Music("BV1xx", "Video", List.of("UP"), 60_000, "bilibili",
                        "https://i0.hdslb.com/bfs/archive/cover.jpg"),
                new UserSummary("t1", "s1", "Alice", false),
                QueueItemStatus.READY);
        when(queueManager.getQueueSnapshot()).thenReturn(List.of(item));

        assertEquals("https://i0.hdslb.com/bfs/archive/cover.jpg",
                service().findKnownCoverUrl("bilibili", "BV1xx"));
    }

    @Test
    void unknownTrackOrPlatformMismatchIsNotResolved() {
        when(player.getCurrentMusicSnapshot()).thenReturn(new PlayableMusic(
                "m1", "Song", List.of("Artist"), 180_000, "netease",
                "https://x/1.mp3", "https://p1.music.126.net/cover.jpg", false));

        assertNull(service().findKnownCoverUrl("netease", "other"));
        assertNull(service().findKnownCoverUrl("bilibili", "m1"));
        assertNull(service().findKnownCoverUrl(null, "m1"));
    }

    @Test
    void unknownTrackReturns404WithoutCallingUpstream() {
        AtomicInteger calls = new AtomicInteger();
        CoverProxyService service = service(imageClient(new byte[]{1}, "image/png", calls));

        CoverProxyException ex = assertThrows(CoverProxyException.class,
                () -> service.fetchCover("netease", "unknown").block());

        assertEquals(HttpStatus.NOT_FOUND, ex.getStatus());
        assertEquals(0, calls.get(), "未知曲目不得发起任何外部请求");
    }

    // ---------- URL 校验 ----------

    @Test
    void trustedNeteaseAndBilibiliHostsAreAccepted() {
        CoverProxyService service = service();

        assertEquals("https://p1.music.126.net/a.jpg",
                service.validateImageUrl("https://p1.music.126.net/a.jpg"));
        assertEquals("https://p2.music.126.net/b.jpg",
                service.validateImageUrl("https://p2.music.126.net/b.jpg"));
        assertEquals("https://i0.hdslb.com/bfs/archive/c.jpg",
                service.validateImageUrl("https://i0.hdslb.com/bfs/archive/c.jpg"));
        assertEquals("https://archive.biliimg.com/d.png",
                service.validateImageUrl("https://archive.biliimg.com/d.png"));
    }

    @Test
    void arbitraryAndInternalTargetsAreRejected() {
        CoverProxyService service = service();

        assertRejected(service, "http://p1.music.126.net/a.jpg");        // 非 HTTPS
        assertRejected(service, "https://evil.example.com/a.jpg");       // 非可信域名
        assertRejected(service, "https://p1.music.126.net.evil.com/a.jpg"); // 后缀伪装
        assertRejected(service, "https://127.0.0.1/a.jpg");              // IPv4 字面量
        assertRejected(service, "https://localhost/a.jpg");              // 本机
        assertRejected(service, "https://[::1]/a.jpg");                  // IPv6 字面量
        assertRejected(service, "https://p1.music.126.net:8443/a.jpg");  // 非 443 端口
        assertRejected(service, "https://user:pass@p1.music.126.net/a.jpg"); // userinfo
        assertRejected(service, "not-a-url");
        assertRejected(service, "");
        assertRejected(service, null);
    }

    private void assertRejected(CoverProxyService service, String url) {
        assertThrows(IllegalArgumentException.class, () -> service.validateImageUrl(url),
                "应拒绝: " + url);
    }

    @Test
    void knownButUntrustedCoverUrlIsRejectedBeforeFetch() {
        AtomicInteger calls = new AtomicInteger();
        when(player.getCurrentMusicSnapshot()).thenReturn(new PlayableMusic(
                "m1", "Song", List.of("Artist"), 180_000, "netease",
                "https://x/1.mp3", "https://evil.example.com/cover.jpg", false));
        CoverProxyService service = service(imageClient(new byte[]{1}, "image/png", calls));

        CoverProxyException ex = assertThrows(CoverProxyException.class,
                () -> service.fetchCover("netease", "m1").block());

        assertEquals(HttpStatus.BAD_GATEWAY, ex.getStatus());
        assertEquals(0, calls.get(), "不可信来源不得发起外部请求");
    }

    // ---------- 上游响应约束 ----------

    private CoverProxyService serviceWithKnownCover(WebClient client) {
        when(player.getCurrentMusicSnapshot()).thenReturn(new PlayableMusic(
                "m1", "Song", List.of("Artist"), 180_000, "netease",
                "https://x/1.mp3", "https://p1.music.126.net/cover.png", false));
        return service(client);
    }

    private CoverProxyService serviceWithKnownCover(String platform, String coverUrl, WebClient client) {
        when(player.getCurrentMusicSnapshot()).thenReturn(new PlayableMusic(
                "m1", "Song", List.of("Artist"), 180_000, platform,
                "https://x/1.mp3", coverUrl, false));
        return service(client);
    }

    /** 返回图片并在可选时附带 CDN 颜色头，同时记录实际请求 URL。 */
    private WebClient metaClient(byte[] body, String colorHeader, AtomicReference<URI> seen) {
        return WebClient.builder()
                .exchangeFunction(request -> {
                    if (seen != null) seen.set(request.url());
                    ClientResponse.Builder builder = ClientResponse.create(HttpStatus.OK)
                            .header(HttpHeaders.CONTENT_TYPE, "image/png");
                    if (colorHeader != null) {
                        builder.header(CoverColorMetadata.CDN_HEADER, colorHeader);
                    }
                    return Mono.just(builder
                            .body(Flux.just(DefaultDataBufferFactory.sharedInstance.wrap(body)))
                            .build());
                })
                .build();
    }

    private static final String RAW_COLORS =
            "v:0.3|m:32c8a0;32c8a0|t:ffffff;f8f8f8|b:102030;a0b0c0|l:112233;445566|r:778899;aabbcc";
    private static final String NORMALIZED_COLORS =
            "V:0.3|M:32C8A0;32C8A0|T:FFFFFF;F8F8F8|B:102030;A0B0C0|L:112233;445566|R:778899;AABBCC";

    @Test
    void neteaseCoverRequestsMetaAndReturnsValidatedColors() {
        byte[] png = new byte[]{1, 2, 3, 4};
        AtomicReference<URI> seen = new AtomicReference<>();
        CoverProxyService service = serviceWithKnownCover(metaClient(png, RAW_COLORS, seen));

        CoverImage image = service.fetchCover("netease", "m1").block();

        assertNotNull(image);
        assertArrayEquals(png, image.bytes());
        assertEquals("image/png", image.contentType());
        assertEquals(NORMALIZED_COLORS, image.colorMetadata());
        assertNotNull(seen.get());
        assertEquals("xnos=1&imageView", seen.get().getRawQuery(), "网易云封面需进入提供 metadata 的处理路由");
    }

    @Test
    void missingOrMalformedColorHeaderKeepsTheImage() {
        byte[] png = new byte[]{9};
        for (String header : new String[]{null, "not-a-color-header", "V:0.3|M:32C8A0;32C8A0"}) {
            CoverProxyService service = serviceWithKnownCover(
                    metaClient(png, header, new AtomicReference<>()));
            CoverImage image = service.fetchCover("netease", "m1").block();

            assertNotNull(image, "颜色头异常不得影响图片: " + header);
            assertArrayEquals(png, image.bytes());
            assertNull(image.colorMetadata(), "坏头必须省略: " + header);
        }
    }

    @Test
    void bilibiliCoverDoesNotRequestOrForwardColors() {
        byte[] jpg = new byte[]{7};
        AtomicReference<URI> seen = new AtomicReference<>();
        CoverProxyService service = serviceWithKnownCover("bilibili",
                "https://i0.hdslb.com/bfs/archive/cover.jpg",
                metaClient(jpg, RAW_COLORS, seen));

        CoverImage image = service.fetchCover("bilibili", "m1").block();

        assertNotNull(image);
        assertEquals("https://i0.hdslb.com/bfs/archive/cover.jpg", seen.get().toString());
        assertNull(image.colorMetadata(), "B 站封面不得透传网易云颜色头");
    }

    @Test
    void existingXnosParameterIsReplacedWithoutDuplication() {
        AtomicReference<URI> seen = new AtomicReference<>();
        CoverProxyService service = serviceWithKnownCover("netease",
                "https://p1.music.126.net/cover.png?xnos=0&size=512",
                metaClient(new byte[]{1}, RAW_COLORS, seen));

        CoverImage image = service.fetchCover("netease", "m1").block();

        assertNotNull(image);
        String query = seen.get().getRawQuery();
        assertEquals("size=512&xnos=1&imageView", query);
        assertEquals(1, query.split("xnos=").length - 1, "xnos 只能出现一次");
    }

    @Test
    void validImageIsProxied() {
        byte[] png = new byte[]{1, 2, 3, 4};
        CoverProxyService service = serviceWithKnownCover(imageClient(png, "image/png", new AtomicInteger()));

        CoverImage image = service.fetchCover("netease", "m1").block();

        assertNotNull(image);
        assertArrayEquals(png, image.bytes());
        assertEquals("image/png", image.contentType());
    }

    @Test
    void nonImageContentTypeIsRejected() {
        CoverProxyService service = serviceWithKnownCover(
                imageClient("<html>nope</html>".getBytes(), "text/html", new AtomicInteger()));

        CoverProxyException ex = assertThrows(CoverProxyException.class,
                () -> service.fetchCover("netease", "m1").block());

        assertEquals(HttpStatus.BAD_GATEWAY, ex.getStatus());
    }

    @Test
    void redirectIsRejected() {
        WebClient redirectClient = WebClient.builder()
                .exchangeFunction(request -> Mono.just(ClientResponse.create(HttpStatus.FOUND)
                        .header(HttpHeaders.LOCATION, "https://evil.example.com/x.jpg")
                        .build()))
                .build();
        CoverProxyService service = serviceWithKnownCover(redirectClient);

        CoverProxyException ex = assertThrows(CoverProxyException.class,
                () -> service.fetchCover("netease", "m1").block());

        assertEquals(HttpStatus.BAD_GATEWAY, ex.getStatus());
    }

    @Test
    void existingImageProcessingOptionsArePreserved() {
        assertEquals("https://p1.music.126.net/a.jpg?imageView&thumbnail=1200y1200&quality=95&xnos=1",
                CoverProxyService.withXnosMeta("https://p1.music.126.net/a.jpg?imageView&thumbnail=1200y1200&quality=95&xnos=0"));
    }

    @Test
    void oversizedImageIsRejected() {
        byte[] tooLarge = new byte[CoverProxyService.MAX_IMAGE_BYTES + 1];
        CoverProxyService service = serviceWithKnownCover(
                imageClient(tooLarge, "image/jpeg", new AtomicInteger()));

        CoverProxyException ex = assertThrows(CoverProxyException.class,
                () -> service.fetchCover("netease", "m1").block());

        assertEquals(HttpStatus.BAD_GATEWAY, ex.getStatus());
        assertTrue(ex.getMessage().contains("大小限制"));
    }
}
