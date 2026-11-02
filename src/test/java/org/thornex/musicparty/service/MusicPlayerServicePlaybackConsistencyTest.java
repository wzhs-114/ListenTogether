package org.thornex.musicparty.service;

import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.context.ApplicationEventPublisher;
import org.thornex.musicparty.config.AppProperties;
import org.thornex.musicparty.dto.Music;
import org.thornex.musicparty.dto.PlayableMusic;
import org.thornex.musicparty.dto.PlayerState;
import org.thornex.musicparty.dto.PrivateDjSegment;
import org.thornex.musicparty.dto.SeekResult;
import org.thornex.musicparty.enums.PlayMode;
import org.thornex.musicparty.service.api.NeteaseMusicApiService;
import org.thornex.musicparty.service.stream.LiveStreamService;

import java.util.List;
import java.util.Set;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicReference;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;

/**
 * 并发一致性回归：getCurrentPlayerState 的播放字段快照必须原子；playerLoop 的
 * 到尾判定/单曲循环重启必须与 seek/换歌共用同一把锁，不能按旧进度提前切歌。
 */
class MusicPlayerServicePlaybackConsistencyTest {

    private UserService userService;
    private MusicQueueManager queueManager;
    private MusicPlayerService service;

    @BeforeEach
    void setUp() {
        userService = mock(UserService.class);
        queueManager = mock(MusicQueueManager.class);
        service = new MusicPlayerService(
                List.of(),
                userService,
                mock(LocalCacheService.class),
                mock(LiveStreamService.class),
                queueManager,
                mock(ApplicationEventPublisher.class),
                new AppProperties(),
                mock(NeteaseMusicApiService.class),
                mock(PrivateDjService.class));
    }

    private static PlayableMusic song(String id, long durationMs) {
        return new PlayableMusic(id, "Song-" + id, List.of("Artist"), durationMs, "netease",
                "https://x/" + id + ".mp3", "https://p1.music.126.net/" + id + ".jpg", false);
    }

    private static PrivateDjSegment segment(String id, long durationMs) {
        return new PrivateDjSegment.Song(id, "Song-" + id, List.of("Artist"), durationMs,
                "https://p1.music.126.net/" + id + ".jpg");
    }

    private void startSong(String id, long durationMs) {
        service.applyFmDjSegmentForTest(song(id, durationMs), segment(id, durationMs));
    }

    /**
     * 确定性复现原缺陷：读者在取得歌曲快照后、读取 playbackId 前被用户数据组装阻塞；
     * 此时换歌。修复后 music 与 playbackId 来自同一临界区，必须仍是旧歌 + 旧 id。
     */
    @Test
    void stateSnapshotDoesNotMixOldSongWithNewPlaybackId() throws Exception {
        startSong("m1", 180_000);
        String idA = service.getCurrentPlayerState().playbackId();
        assertNotNull(idA);
        assertFalse(idA.isBlank());

        AtomicBoolean firstCall = new AtomicBoolean(true);
        CountDownLatch entered = new CountDownLatch(1);
        CountDownLatch release = new CountDownLatch(1);
        doAnswer(invocation -> {
            if (firstCall.compareAndSet(true, false)) {
                entered.countDown();
                if (!release.await(5, TimeUnit.SECONDS)) {
                    throw new IllegalStateException("state reader was not released");
                }
            }
            return Set.of();
        }).when(userService).getRecentlyActiveUserTokens();

        AtomicReference<PlayerState> observed = new AtomicReference<>();
        Thread reader = new Thread(() -> observed.set(service.getCurrentPlayerState()), "state-reader");
        reader.start();
        assertTrue(entered.await(5, TimeUnit.SECONDS),
                "reader 应已取得播放快照并进入锁外组装阶段");

        // 读者已取完播放快照（修复后）但尚未组装完用户数据：此时换歌
        startSong("m2", 180_000);
        String idB = service.getCurrentPlayerState().playbackId();
        assertNotEquals(idA, idB);

        release.countDown();
        reader.join(5_000);
        assertFalse(reader.isAlive(), "state reader should finish");

        PlayerState state = observed.get();
        assertNotNull(state);
        assertNotNull(state.nowPlaying());
        assertEquals("m1", state.nowPlaying().music().id(),
                "music 必须来自与快照相同的临界区");
        assertEquals(idA, state.playbackId(),
                "playbackId 必须属于同一首歌的快照，不能混入换歌后的新 id");
    }

    /**
     * 确定性复现"判定已到尾但尚未清空"的窗口：修复后清空在锁内先于历史记录发生，
     * 因此阻塞在 addToHistory 时状态已经是"无当前曲 + playbackId 为空"，旧 id 的 seek 被拒绝。
     */
    @Test
    void finishDecisionClearsPlaybackAtomicallyBeforeHistoryAndNext() throws Exception {
        startSong("m1", 1_000);
        String oldId = service.getCurrentPlayerState().playbackId();
        service.setPositionForTest(5_000);
        service.setPausedForTest(false);

        CountDownLatch entered = new CountDownLatch(1);
        CountDownLatch release = new CountDownLatch(1);
        doAnswer(invocation -> {
            entered.countDown();
            if (!release.await(5, TimeUnit.SECONDS)) {
                throw new IllegalStateException("player loop was not released");
            }
            return null;
        }).when(queueManager).addToHistory(any(Music.class));
        clearInvocations(queueManager);

        Thread loop = new Thread(service::playerLoop, "player-loop");
        loop.start();
        assertTrue(entered.await(5, TimeUnit.SECONDS),
                "playerLoop 应在清空播放后进入历史记录写入");

        PlayerState during = service.getCurrentPlayerState();
        assertNull(during.nowPlaying(),
                "到尾判定后必须原子清空当前曲，不能继续广播旧歌");
        assertEquals("", during.playbackId(),
                "清空后 playbackId 必须立即失效");
        SeekResult seek = service.adminSeek(oldId, 0L);
        assertFalse(seek.success(), "已判定结束的旧曲不能再接受 seek");
        assertEquals("SEEK_NO_TRACK", seek.errorCode());

        release.countDown();
        loop.join(5_000);
        assertFalse(loop.isAlive());
        verify(queueManager, atLeastOnce()).pollNext(any(), anyBoolean(), anyBoolean(), anyMap(), anySet());
    }

    /** seek 回拖到 0 后，playerLoop 不得再按回拖前的旧进度切歌。 */
    @Test
    void seekRewindBeforeLoopPreventsPrematureSkip() {
        startSong("m1", 60_000);
        String playbackId = service.getCurrentPlayerState().playbackId();
        service.setPositionForTest(120_000);
        service.setPausedForTest(false);
        clearInvocations(queueManager);

        SeekResult result = service.adminSeek(playbackId, 0L);
        assertTrue(result.success());

        service.playerLoop();

        assertNotNull(service.getCurrentPlayerState().nowPlaying(),
                "回拖后歌曲必须继续播放，不能被旧进度提前切歌");
        verify(queueManager, never()).addToHistory(any(Music.class));
    }

    /** 单曲循环重启与 seek 共用锁：重启后旧 playbackId 立即失效。 */
    @Test
    void repeatOneRestartPublishesNewPlaybackIdAndRejectsOldSeek() {
        service.setPlayModeForTest(PlayMode.REPEAT_ONE);
        startSong("m1", 1_000);
        String oldId = service.getCurrentPlayerState().playbackId();
        service.setPositionForTest(5_000);
        service.setPausedForTest(false);

        service.playerLoop();

        PlayerState state = service.getCurrentPlayerState();
        assertNotNull(state.nowPlaying());
        assertNotEquals(oldId, state.playbackId(),
                "单曲循环重启必须发布新的 playbackId");
        assertFalse(service.adminSeek(oldId, 0L).success(),
                "携带重启前 playbackId 的 seek 必须被拒绝");
    }
}
