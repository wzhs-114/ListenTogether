package org.thornex.musicparty.service;

import org.junit.jupiter.api.Test;
import org.springframework.context.ApplicationEventPublisher;
import org.thornex.musicparty.config.AppProperties;
import org.thornex.musicparty.dto.EnqueueRequest;
import org.thornex.musicparty.dto.PlayableMusic;
import org.thornex.musicparty.dto.User;
import org.thornex.musicparty.enums.CacheStatus;
import org.thornex.musicparty.enums.PlayMode;
import org.thornex.musicparty.service.api.IMusicApiService;
import org.thornex.musicparty.service.api.NeteaseMusicApiService;
import org.thornex.musicparty.service.stream.LiveStreamService;
import reactor.core.publisher.Mono;

import java.util.HashSet;
import java.util.List;
import java.util.Optional;
import java.util.Set;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;

class MusicPlayerServiceMixedQueueTest {
    @Test
    void fairShuffleAlternatesPeopleAcrossBothProvidersAndWaitsForBilibiliCache() {
        AppProperties properties = new AppProperties();
        properties.getNetease().setEnabled(true);
        properties.getBilibili().setEnabled(true);
        properties.getPrivateDj().setMode("OFF");
        var users = mock(UserService.class);
        when(users.getUser("session-a")).thenReturn(Optional.of(new User("a", "session-a", "甲")));
        when(users.getUser("session-b")).thenReturn(Optional.of(new User("b", "session-b", "乙")));
        when(users.getRecentlyActiveUserTokens()).thenReturn(Set.of("a", "b"));
        var cache = mock(LocalCacheService.class);
        when(cache.getStatus("bili-a")).thenReturn(CacheStatus.DOWNLOADING);
        when(cache.getStatus("bili-b")).thenReturn(CacheStatus.COMPLETED);
        var netease = mock(NeteaseMusicApiService.class);
        var bilibili = mock(IMusicApiService.class);
        provider(netease, "netease", "net-a", "net-b");
        provider(bilibili, "bilibili", "bili-a", "bili-b");
        doCallRealMethod().when(bilibili).getMusicForQueue(anyString());
        var player = new MusicPlayerService(List.of(netease, bilibili), users, cache,
                mock(LiveStreamService.class), new MusicQueueManager(properties),
                mock(ApplicationEventPublisher.class), properties, netease, mock(PrivateDjService.class));
        player.setPlayModeForTest(PlayMode.SHUFFLE);
        for (String user : List.of("a", "b")) {
            player.enqueue(new EnqueueRequest("bilibili", "bili-" + user), "session-" + user);
            player.enqueue(new EnqueueRequest("netease", "net-" + user), "session-" + user);
        }
        assertEquals(4, player.getCurrentPlayerState().queue().size());
        verify(bilibili).prefetchMusic("bili-a");
        verify(bilibili).prefetchMusic("bili-b");

        Set<String> played = new HashSet<>();
        player.playNextInQueueForTest();
        List<String> turns = List.of("a", "b", "a", "b");
        for (int turn = 0; turn < turns.size(); turn++) {
            var now = player.getCurrentPlayerState().nowPlaying();
            assertNotNull(now);
            assertEquals(turns.get(turn), now.enqueuedById());
            String id = now.music().id();
            assertEquals(id.startsWith("bili-") ? "bilibili" : "netease", now.music().platform());
            if (played.isEmpty()) {
                assertEquals("net-a", id, "甲的 B 站音频仍在下载");
                when(cache.getStatus("bili-a")).thenReturn(CacheStatus.COMPLETED);
            }
            assertTrue(played.add(id), "待播项只能消耗一次");
            if (turn + 1 < turns.size()) {
                player.setPositionForTest(now.music().duration());
                player.playerLoop();
            }
        }
        assertEquals(Set.of("net-a", "net-b", "bili-a", "bili-b"), played);
        assertTrue(player.getCurrentPlayerState().queue().isEmpty());
    }

    private static void provider(IMusicApiService service, String platform, String... ids) {
        when(service.getPlatformName()).thenReturn(platform);
        for (String id : ids) {
            when(service.getPlayableMusic(id)).thenReturn(Mono.just(new PlayableMusic(
                    id, id, List.of("QA"), 60_000, platform, "https://qa.example.invalid/" + id + ".mp3", null, false)));
        }
    }
}
