package org.thornex.musicparty.service;

import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.context.ApplicationEventPublisher;
import org.thornex.musicparty.config.AppProperties;
import org.thornex.musicparty.dto.PlayableMusic;
import org.thornex.musicparty.dto.PlayerState;
import org.thornex.musicparty.dto.PrivateDjSegment;
import org.thornex.musicparty.dto.SeekRequest;
import org.thornex.musicparty.dto.SeekResult;
import org.thornex.musicparty.dto.SettingsSnapshot;
import org.thornex.musicparty.dto.User;
import org.thornex.musicparty.event.PlayerStateEvent;
import org.thornex.musicparty.service.api.NeteaseMusicApiService;
import org.thornex.musicparty.service.stream.LiveStreamService;

import java.util.List;
import java.util.Optional;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;

/**
 * 进度调整（seek）的服务端逻辑：默认锁 / 解锁 / 游客 / 管理员 / 旧 playbackId /
 * 非法位置 / 暂停保持 / 广播边界。
 */
class MusicPlayerServiceSeekTest {

    private UserService userService;
    private ApplicationEventPublisher publisher;
    private MusicPlayerService service;

    @BeforeEach
    void setUp() {
        AppProperties props = new AppProperties();
        userService = mock(UserService.class);
        publisher = mock(ApplicationEventPublisher.class);
        service = new MusicPlayerService(
                List.of(),
                userService,
                mock(LocalCacheService.class),
                mock(LiveStreamService.class),
                mock(MusicQueueManager.class),
                publisher,
                props,
                mock(NeteaseMusicApiService.class),
                mock(PrivateDjService.class));

        when(userService.getUser("member"))
                .thenReturn(Optional.of(new User("token-member", "member", "Alice")));
        when(userService.getUser("guest"))
                .thenReturn(Optional.of(new User("token-guest", "guest", "游客")));
    }

    /** 通过 FM 片段测试入口开始一首歌，返回新生成的 playbackId。 */
    private String startSong(long durationMs) {
        service.applyFmDjSegmentForTest(
                new PlayableMusic("m1", "Song", List.of("Artist"), durationMs, "netease",
                        "https://x/1.mp3", "https://p1.music.126.net/1.jpg", false),
                new PrivateDjSegment.Song("m1", "Song", List.of("Artist"), durationMs,
                        "https://p1.music.126.net/1.jpg"));
        return service.getCurrentPlayerState().playbackId();
    }

    private void unlockSeek() {
        service.applyPlayerSettings(new SettingsSnapshot.PlayerSettings(
                null, null, null, null, null, null, null, null, null, false));
    }

    @Test
    void seekIsLockedByDefault() {
        String playbackId = startSong(180_000);
        clearInvocations(publisher);

        SeekResult result = service.requestSeek("member", new SeekRequest(playbackId, 30_000L));

        assertFalse(result.success());
        assertEquals("SEEK_LOCKED", result.errorCode());
        assertTrue(service.getCurrentPlayerState().isSeekLocked());
        // 失败不得广播全房状态
        verify(publisher, never()).publishEvent(any());
    }

    @Test
    void unlockedMemberCanSeekAndKeepsPauseState() {
        unlockSeek();
        String playbackId = startSong(180_000);
        service.setPausedForTest(true);
        clearInvocations(publisher);

        SeekResult result = service.requestSeek("member", new SeekRequest(playbackId, 30_000L));

        assertTrue(result.success());
        PlayerState state = service.getCurrentPlayerState();
        assertEquals(30_000L, state.nowPlaying().currentPosition());
        assertTrue(state.isPaused(), "seek 不得改变暂停状态");
        assertEquals(playbackId, state.playbackId(), "seek 不得更新 playbackId");
        verify(publisher, times(1)).publishEvent(any(PlayerStateEvent.class));
    }

    @Test
    void guestIsAlwaysForbiddenEvenWhenUnlocked() {
        unlockSeek();
        String playbackId = startSong(180_000);
        clearInvocations(publisher);

        SeekResult result = service.requestSeek("guest", new SeekRequest(playbackId, 1_000L));

        assertFalse(result.success());
        assertEquals("SEEK_GUEST_FORBIDDEN", result.errorCode());
        verify(publisher, never()).publishEvent(any());
    }

    @Test
    void unknownSessionIsRejected() {
        String playbackId = startSong(180_000);

        SeekResult result = service.requestSeek("nobody", new SeekRequest(playbackId, 1_000L));

        assertFalse(result.success());
        assertEquals("SEEK_UNAUTHORIZED", result.errorCode());
    }

    @Test
    void adminSeekBypassesLockAndUpdatesAnchor() {
        String playbackId = startSong(180_000);
        service.setPausedForTest(true);
        clearInvocations(publisher);

        SeekResult result = service.adminSeek(playbackId, 12_000L);

        assertTrue(result.success());
        PlayerState state = service.getCurrentPlayerState();
        assertEquals(12_000L, state.nowPlaying().currentPosition());
        assertTrue(state.isPaused());
        assertTrue(state.isSeekLocked(), "管理员 seek 不应顺带解锁");
        verify(publisher, times(1)).publishEvent(any(PlayerStateEvent.class));
    }

    @Test
    void adminSeekWhilePlayingAnchorsAtRequestedPosition() {
        String playbackId = startSong(180_000);

        SeekResult result = service.adminSeek(playbackId, 60_000L);

        assertTrue(result.success());
        long position = service.getCurrentPlayerState().nowPlaying().currentPosition();
        assertTrue(position >= 60_000L && position < 65_000L,
                "seek 后服务器锚点应贴近目标位置，实际=" + position);
    }

    @Test
    void successfulSeekIncrementsSeekRevision() {
        String playbackId = startSong(180_000);
        assertEquals(0L, service.getCurrentPlayerState().seekRevision(),
                "初始 seekRevision 必须为 0");

        assertTrue(service.adminSeek(playbackId, 500L).success());
        assertEquals(1L, service.getCurrentPlayerState().seekRevision(),
                "一次成功 seek 必须自增一次（几百毫秒的小跳转也要可见）");
        assertEquals(playbackId, service.getCurrentPlayerState().playbackId(),
                "seekRevision 不能替代/改变 playbackId");

        assertTrue(service.adminSeek(playbackId, 1_000L).success());
        assertEquals(2L, service.getCurrentPlayerState().seekRevision());
    }

    @Test
    void failedSeekPauseAndPeriodicBroadcastDoNotIncrementSeekRevision() {
        String playbackId = startSong(180_000);
        long baseline = service.getCurrentPlayerState().seekRevision();
        assertEquals(0L, baseline);

        // 失败 seek：旧 playbackId
        assertFalse(service.adminSeek("stale-playback-id", 500L).success());
        // 普通广播、周期心跳、播放循环（歌曲未到尾）
        service.broadcastFullPlayerState();
        service.broadcastSyncHeartbeat();
        service.playerLoop();
        // pause（SYSTEM 入口）
        service.togglePause("SYSTEM");

        assertEquals(baseline, service.getCurrentPlayerState().seekRevision(),
                "失败 seek、普通广播、心跳与 pause 都不得推进 seekRevision");
        assertEquals(playbackId, service.getCurrentPlayerState().playbackId());
    }

    @Test
    void stalePlaybackIdIsRejected() {
        startSong(180_000);
        clearInvocations(publisher);

        SeekResult result = service.adminSeek("stale-playback-id", 1_000L);

        assertFalse(result.success());
        assertEquals("SEEK_STALE_PLAYBACK", result.errorCode());
        verify(publisher, never()).publishEvent(any());
    }

    @Test
    void seekIsRejectedWhenNoTrackIsPlaying() {
        SeekResult result = service.adminSeek("anything", 1_000L);

        assertFalse(result.success());
        assertEquals("SEEK_NO_TRACK", result.errorCode());
    }

    @Test
    void oldPlaybackIdIsRejectedDuringSongSwitchWindow() {
        String oldId = startSong(180_000);
        // 模拟切歌窗口：当前曲目已清空、旧 playbackId 立即失效
        service.clearCurrentPlaybackForTest();

        SeekResult result = service.adminSeek(oldId, 1_000L);

        assertFalse(result.success());
        assertEquals("SEEK_NO_TRACK", result.errorCode());
    }

    @Test
    void invalidPositionsAreRejected() {
        String playbackId = startSong(100_000);

        assertEquals("SEEK_INVALID_POSITION", service.adminSeek(playbackId, -1L).errorCode());
        assertEquals("SEEK_INVALID_POSITION", service.adminSeek(playbackId, 100_001L).errorCode());
        assertEquals("SEEK_INVALID_POSITION", service.adminSeek(playbackId, null).errorCode());
        assertEquals("SEEK_INVALID_REQUEST", service.adminSeek("", 1_000L).errorCode());
        assertEquals("SEEK_INVALID_REQUEST", service.adminSeek(null, 1_000L).errorCode());
    }

    @Test
    void seekRejectedWhileLoadingOrWhenDurationUnknown() {
        String playbackId = startSong(100_000);
        service.setLoadingForTest(true);
        assertEquals("SEEK_NOT_READY", service.adminSeek(playbackId, 1_000L).errorCode());
        service.setLoadingForTest(false);

        String zeroDurationId = startSong(0L);
        assertEquals("SEEK_NOT_READY", service.adminSeek(zeroDurationId, 1_000L).errorCode());
    }

    @Test
    void seekLockCanBeToggledIndividuallyAndByAllLocks() {
        assertTrue(service.getCurrentPlayerState().isSeekLocked());

        service.setLock("SEEK", false);
        assertFalse(service.getCurrentPlayerState().isSeekLocked());

        service.setAllLocks(true);
        assertTrue(service.getCurrentPlayerState().isSeekLocked());

        service.setAllLocks(false);
        assertFalse(service.getCurrentPlayerState().isSeekLocked());
    }

    @Test
    void playerStateJsonExposesPlaybackIdAndSeekLock() throws Exception {
        String playbackId = startSong(180_000);

        String json = new ObjectMapper().writeValueAsString(service.getCurrentPlayerState());

        assertTrue(json.contains("\"playbackId\":\"" + playbackId + "\""),
                "PlayerState 根必须序列化 playbackId: " + json);
        assertTrue(json.contains("\"isSeekLocked\":true"),
                "PlayerState 根必须序列化 isSeekLocked: " + json);
        assertTrue(json.contains("\"seekRevision\":0"),
                "PlayerState 根必须序列化 seekRevision: " + json);
    }

    @Test
    void newSongGetsNewPlaybackIdButPauseDoesNot() {
        String firstId = startSong(180_000);
        service.setPausedForTest(true);
        service.setPausedForTest(false);
        assertEquals(firstId, service.getCurrentPlayerState().playbackId(),
                "pause/resume 不应更新 playbackId");

        String secondId = startSong(180_000);
        assertNotEquals(firstId, secondId, "开始新片段必须更新 playbackId");
    }
}
