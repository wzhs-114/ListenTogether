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

import java.util.List;
import java.util.concurrent.atomic.AtomicInteger;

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
