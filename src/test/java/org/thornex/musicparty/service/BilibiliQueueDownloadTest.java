package org.thornex.musicparty.service;

import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.EnumSource;
import org.junit.jupiter.params.provider.ValueSource;
import org.springframework.context.ApplicationEventPublisher;
import org.springframework.http.HttpStatus;
import org.springframework.web.reactive.function.client.ClientResponse;
import org.springframework.web.reactive.function.client.WebClient;
import org.thornex.musicparty.config.AppProperties;
import org.thornex.musicparty.dto.EnqueueRequest;
import org.thornex.musicparty.dto.MusicQueueItem;
import org.thornex.musicparty.dto.PlayableMusic;
import org.thornex.musicparty.dto.User;
import org.thornex.musicparty.enums.CacheStatus;
import org.thornex.musicparty.enums.PlayerAction;
import org.thornex.musicparty.enums.QueueItemStatus;
import org.thornex.musicparty.event.DownloadStatusEvent;
import org.thornex.musicparty.event.SystemMessageEvent;
import org.thornex.musicparty.exception.BilibiliLoadFailure;
import org.thornex.musicparty.service.api.BilibiliCookieService;
import org.thornex.musicparty.service.api.BilibiliMusicApiService;
import org.thornex.musicparty.service.api.BilibiliWbiService;
import org.thornex.musicparty.service.api.NeteaseMusicApiService;
import org.thornex.musicparty.service.stream.LiveStreamService;
import org.thornex.musicparty.util.MessageFormatter;
import reactor.core.publisher.Mono;
import reactor.core.publisher.Sinks;

import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Duration;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.concurrent.CopyOnWriteArrayList;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;
import java.util.concurrent.atomic.AtomicInteger;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;

class BilibiliQueueDownloadTest {
    private static final String TITLE = "【官方】Test MV";
    private static final String BVID = "BVtestSong";
    private static final String COOKIE = "SESSDATA=synthetic-fixture";
    private static final String CDN = "https://cdn.example.invalid";
    private static final String VIEW = """
            {"code":0,"data":{"cid":"123","title":"【官方】Test MV","duration":60,"owner":{"name":"QA"}}}
            """;

    @TempDir Path directory;
    private LocalCacheService cache;
    private MusicPlayerService player;
    private final AtomicInteger resolutions = new AtomicInteger();
    private final List<Integer> downloadedSignatures = new CopyOnWriteArrayList<>();
    private final List<CacheStatus> downloadStates = new CopyOnWriteArrayList<>();
    private final List<SystemMessageEvent> notices = new CopyOnWriteArrayList<>();
    private final CountDownLatch finished = new CountDownLatch(1);
    private final CountDownLatch reachedFirstDownload = new CountDownLatch(1);
    private boolean deliverDownloadEvents = true;

    private enum Fault {
        RECOVER, RIGHTS, NO_STREAMS, RISK, NETWORK, EMPTY, PAID, INVALID
    }

    @AfterEach
    void stopCache() {
        if (cache != null) cache.cleanup();
    }

    @Test
    void stalledPreloadYieldsToQueuedSongBeforeRetryingWithAFreshLink() throws Exception {
        var first = Sinks.<ClientResponse>one();
        var calls = new CopyOnWriteArrayList<String>();
        var web = WebClient.builder().exchangeFunction(request -> {
            String path = request.url().getPath();
            calls.add(path);
            if (path.equals("/slow-1")) {
                reachedFirstDownload.countDown();
                return first.asMono();
            }
            return Mono.just(ClientResponse.create(HttpStatus.OK).body("audio").build());
        }).build();
        cache = new LocalCacheService(web, event -> {
            if (event instanceof DownloadStatusEvent status && status.getMusicId().equals("slow")
                    && cache.getStatus("slow") == CacheStatus.COMPLETED) finished.countDown();
        }, new AppProperties(), directory, Duration.ofMillis(10), Duration.ZERO);
        cache.init();
        cache.submitDownload("slow", Mono.fromSupplier(() -> new LocalCacheService.DownloadSource(
                CDN + "/slow-" + resolutions.incrementAndGet(), ".m4a")), Map.of());
        await(reachedFirstDownload);
        cache.submitDownload("next", Mono.just(new LocalCacheService.DownloadSource(CDN + "/next", ".m4a")), Map.of());
        assertEquals(CacheStatus.PENDING, cache.getStatus("next"));
        first.tryEmitError(new TimeoutException("no media bytes"));
        await(finished);
        assertEquals(List.of("/slow-1", "/next", "/slow-2"), calls);
        assertEquals(CacheStatus.COMPLETED, cache.getStatus("next"));
        assertEquals("audio", Files.readString(directory.resolve("slow.m4a")));
    }

    @Test
    void twoCdnFailuresAreRetriedWithFreshLinksAndTheThirdFileWins() throws Exception {
        setup(Fault.RECOVER, Duration.ofMillis(2));
        enqueueVideo();
        await(finished);
        assertEquals(CacheStatus.COMPLETED, cache.getStatus(BVID));
        assertEquals(List.of(1, 2, 3), downloadedSignatures);
        assertEquals(3, resolutions.get());
        assertEquals("test-audio", Files.readString(directory.resolve(BVID + ".m4a")));
        assertFalse(downloadStates.contains(CacheStatus.FAILED));
        assertEquals(QueueItemStatus.READY, queuedVideo().status());
        assertNull(queuedVideo().failureReason());
        assertTrue(notices.isEmpty());
    }

    @ParameterizedTest
    @EnumSource(names = {"RIGHTS", "NO_STREAMS", "RISK", "NETWORK", "EMPTY", "PAID", "INVALID"})
    void terminalFailureIsSafeAndDeliveredOnlyOnce(Fault fault) throws Exception {
        setup(fault, Duration.ofMillis(2));
        enqueueVideo();
        await(finished);
        var expected = switch (fault) {
            case RIGHTS, NO_STREAMS -> BilibiliLoadFailure.RIGHTS;
            case RISK -> BilibiliLoadFailure.RISK_CONTROL;
            case NETWORK, EMPTY -> BilibiliLoadFailure.NETWORK;
            case PAID -> BilibiliLoadFailure.PAID;
            case INVALID -> BilibiliLoadFailure.UNAVAILABLE;
            default -> throw new AssertionError(fault);
        };
        assertEquals(CacheStatus.FAILED, cache.getStatus(BVID));
        assertEquals(expected, cache.getCacheEntry(BVID).getFailureReason());
        assertEquals(expected.canRetry() ? 2 : 0, cache.getCacheEntry(BVID).getRetryCount());
        assertEquals(fault == Fault.INVALID ? 0 : expected.canRetry() ? 3 : 1, resolutions.get());
        assertEquals(1, downloadStates.stream().filter(s -> s == CacheStatus.FAILED).count());
        assertEquals(expected.label(), queuedVideo().failureReason());
        assertEquals(expected.explanation(), queuedVideo().failureDetail());

        player.handleDownloadEvent(new DownloadStatusEvent(cache, BVID));
        player.broadcastQueueUpdate();
        assertEquals(1, notices.size());
        assertNotice(notices.getFirst(), expected);
        assertEquals(expected.canRetry(), notices.getFirst().getPayload().contains("自动重试后"));

        player.setPositionForTest(60_000);
        player.playerLoop();
        assertTrue(player.getCurrentPlayerState().queue().isEmpty());
        assertEquals(1, notices.size(), "foreground fallback must not repeat an announced failure cycle");
    }

    @Test
    void directFallbackFailureStillNamesTheSkippedSongWhenNoPreloadNoticeWasDelivered() throws Exception {
        setup(Fault.RIGHTS, Duration.ofMillis(2));
        deliverDownloadEvents = false;
        enqueueVideo();
        await(finished);
        player.setPositionForTest(60_000);
        player.playerLoop();
        assertEquals(1, notices.size());
        assertNotice(notices.getFirst(), BilibiliLoadFailure.RIGHTS);
        assertTrue(notices.getFirst().getPayload().contains("已跳过"));
    }

    @ParameterizedTest
    @ValueSource(booleans = {false, true})
    void removingSongOrClearingQueueCancelsTheRetry(boolean clearQueue) throws Exception {
        setup(Fault.NETWORK, Duration.ofMillis(180));
        enqueueVideo();
        await(reachedFirstDownload);
        if (clearQueue) player.clearQueue();
        else player.removeSongFromQueue(queuedVideo().queueId(), "qa-session");
        assertNull(cache.getStatus(BVID));
        assertFalse(finished.await(450, TimeUnit.MILLISECONDS));
        assertEquals(1, resolutions.get());
        assertEquals(1, downloadedSignatures.size());
        assertTrue(notices.isEmpty());
    }

    private void setup(Fault fault, Duration retryDelay) {
        var properties = new AppProperties();
        properties.getBilibili().setBaseUrl("https://bili.example.invalid");
        properties.getBilibili().setEnabled(true);
        properties.getNetease().setEnabled(true);
        properties.getPrivateDj().setMode("OFF");
        WebClient web = WebClient.builder().exchangeFunction(request -> {
            String query = request.url().getRawQuery();
            if (request.url().getPath().equals("/x/web-interface/view")) {
                // Metadata must be accepted first. A later attempt may discover that the video has gone away.
                if (fault == Fault.INVALID && downloadStates.contains(CacheStatus.DOWNLOADING)) {
                    return json("{\"code\":62002}");
                }
                return json(VIEW);
            }
            if (request.url().getPath().equals("/x/player/playurl")) {
                boolean dash = query.contains("fnval=16");
                int signature = dash ? resolutions.incrementAndGet() : 0;
                return switch (fault) {
                    case RIGHTS -> json("{\"code\":-10403,\"message\":\"" + COOKIE + "\"}");
                    case NO_STREAMS -> json("{\"code\":0,\"data\":{}}");
                    case RISK -> status(HttpStatus.PRECONDITION_FAILED);
                    case PAID -> json("{\"code\":87007}");
                    case RECOVER, NETWORK, EMPTY -> dash
                            ? json("{\"code\":0,\"data\":{\"dash\":{\"audio\":[{\"id\":30280,\"baseUrl\":\""
                                    + CDN + "/audio?" + signature + "\"}]}}}")
                            : json("{\"code\":0,\"data\":{}}");
                    default -> throw new AssertionError(fault);
                };
            }
            assertEquals(CDN, request.url().getScheme() + "://" + request.url().getHost());
            assertEquals(CacheStatus.DOWNLOADING, cache.getStatus(BVID));
            assertFalse(request.headers().containsKey("Cookie"), "CDN must not receive the provider cookie");
            int signature = Integer.parseInt(query);
            downloadedSignatures.add(signature);
            reachedFirstDownload.countDown();
            if (fault == Fault.NETWORK) return Mono.error(new TimeoutException("fixture " + CDN + " " + COOKIE));
            if (fault == Fault.EMPTY) return Mono.just(ClientResponse.create(HttpStatus.OK).build());
            if (signature == 1) return status(HttpStatus.FORBIDDEN);
            if (signature == 2) return status(HttpStatus.BAD_GATEWAY);
            return Mono.just(ClientResponse.create(HttpStatus.OK).body("test-audio").build());
        }).build();
        ApplicationEventPublisher events = this::recordEvent;
        var users = mock(UserService.class);
        when(users.getUser("qa-session")).thenReturn(Optional.of(new User("qa", "qa-session", "QA")));
        var cookie = mock(BilibiliCookieService.class);
        when(cookie.hasCookie()).thenReturn(true);
        when(cookie.getCookieHeader()).thenReturn(Mono.just(COOKIE));
        cache = new LocalCacheService(web, events, properties, directory, retryDelay, Duration.ZERO);
        var netease = mock(NeteaseMusicApiService.class);
        when(netease.getPlatformName()).thenReturn("netease");
        when(netease.getPlayableMusic("playing")).thenReturn(Mono.just(new PlayableMusic(
                "playing", "Already playing", List.of(), 60_000, "netease", "https://example.invalid/audio", null, false)));
        var bilibili = new BilibiliMusicApiService(web, properties, cache, mock(BilibiliWbiService.class), cookie);
        player = new MusicPlayerService(List.of(netease, bilibili), users, cache,
                mock(LiveStreamService.class), new MusicQueueManager(properties), events, properties, netease, mock(PrivateDjService.class));
        cache.init();
        player.enqueue(new EnqueueRequest("netease", "playing"), "qa-session");
        player.playNextInQueueForTest();
        assertNotNull(player.getCurrentPlayerState().nowPlaying());
    }

    private void recordEvent(Object raw) {
        if (raw instanceof SystemMessageEvent notice && notice.getAction() == PlayerAction.ERROR_LOAD) notices.add(notice);
        if (raw instanceof DownloadStatusEvent event) {
            CacheStatus state = cache.getStatus(event.getMusicId());
            downloadStates.add(state);
            if (deliverDownloadEvents) player.handleDownloadEvent(event);
            if (state == CacheStatus.COMPLETED || state == CacheStatus.FAILED) finished.countDown();
        }
    }

    private void enqueueVideo() { player.enqueue(new EnqueueRequest("bilibili", BVID), "qa-session"); }
    private MusicQueueItem queuedVideo() { return player.getCurrentPlayerState().queue().getFirst(); }

    private static void await(CountDownLatch latch) throws InterruptedException {
        assertTrue(latch.await(4, TimeUnit.SECONDS), "timed out waiting for a download");
    }

    private static Mono<ClientResponse> json(String body) {
        return Mono.just(ClientResponse.create(HttpStatus.OK).header("Content-Type", "application/json").body(body).build());
    }

    private static Mono<ClientResponse> status(HttpStatus code) {
        return Mono.just(ClientResponse.create(code).body(COOKIE + " " + CDN).build());
    }

    private static void assertNotice(SystemMessageEvent notice, BilibiliLoadFailure reason) {
        String text = MessageFormatter.format(notice, "系统");
        assertEquals("SYSTEM", notice.getUserId());
        assertTrue(text.contains(TITLE));
        assertTrue(text.contains(reason.explanation()));
        assertFalse(text.contains(COOKIE));
        assertFalse(text.contains(CDN));
    }
}
