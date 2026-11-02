package org.thornex.musicparty.service;

import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.context.ApplicationEventPublisher;
import org.thornex.musicparty.config.AppProperties;
import org.thornex.musicparty.dto.Music;
import org.thornex.musicparty.dto.MusicQueueItem;
import org.thornex.musicparty.dto.PlayableMusic;
import org.thornex.musicparty.dto.PlayerState;
import org.thornex.musicparty.dto.PrivateDjSegment;
import org.thornex.musicparty.dto.User;
import org.thornex.musicparty.dto.UserSummary;
import org.thornex.musicparty.enums.QueueItemStatus;
import org.thornex.musicparty.service.api.NeteaseMusicApiService;
import org.thornex.musicparty.service.stream.LiveStreamService;
import reactor.core.publisher.Mono;
import reactor.core.publisher.Sinks;

import java.util.List;
import java.util.Optional;
import java.util.Set;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.Mockito.*;

/**
 * 上一首/下一首导航：独立 50 条时间线（重复保留）、skip/自然结束记入、
 * 回退后优先前进时间线再回原队列、FM/DJ 禁用与语音排除、投票方向独立、
 * skip 锁/游客、异步失败与 stale 结果。
 */
class MusicPlayerServiceNavigationTest {

    private AppProperties props;
    private UserService userService;
    private MusicQueueManager queueManager;
    private NeteaseMusicApiService api;
    private MusicPlayerService service;

    @BeforeEach
    void setUp() {
        props = new AppProperties();
        userService = mock(UserService.class);
        queueManager = mock(MusicQueueManager.class);
        api = mock(NeteaseMusicApiService.class);
        when(api.getPlatformName()).thenReturn("netease");
        when(api.getPlayableMusic(anyString()))
                .thenAnswer(invocation -> Mono.just(playable(invocation.getArgument(0))));
        when(api.getFmDjSongUrl(anyString()))
                .thenAnswer(invocation -> Mono.just("https://x/" + invocation.getArgument(0) + ".mp3"));

        service = new MusicPlayerService(
                List.of(api),
                userService,
                mock(LocalCacheService.class),
                mock(LiveStreamService.class),
                queueManager,
                mock(ApplicationEventPublisher.class),
                props,
                api,
                mock(PrivateDjService.class));
    }

    private static PlayableMusic playable(String id) {
        return new PlayableMusic(id, "Song-" + id, List.of("Artist"), 180_000, "netease",
                "https://x/" + id + ".mp3", "https://p1.music.126.net/" + id + ".jpg", false);
    }

    private static Music music(String id) {
        return new Music(id, "Song-" + id, List.of("Artist"), 180_000, "netease",
                "https://p1.music.126.net/" + id + ".jpg");
    }

    private static UserSummary owner() {
        return new UserSummary("owner", "s-owner", "Owner", false);
    }

    private static MusicQueueItem queueItem(String id) {
        return new MusicQueueItem("q-" + id, music(id), owner(), QueueItemStatus.READY);
    }

    private void start(String id) {
        service.applyNewSongForTest(music(id), playable(id), owner());
    }

    private String currentId() {
        PlayerState state = service.getCurrentPlayerState();
        return state.nowPlaying() == null ? null : state.nowPlaying().music().id();
    }

    private void previousAsAdmin() {
        service.resetRateLimitForTest();
        service.previous("SYSTEM");
    }

    private void nextAsAdmin() {
        service.resetRateLimitForTest();
        service.skipToNext("SYSTEM");
    }

    @Test
    void recordsDuplicatesManualSkipAndNaturalFinish() {
        start("a");
        when(queueManager.pollNext(any(), anyBoolean(), anyBoolean(), anyMap(), anySet()))
                .thenReturn(queueItem("a"), queueItem("b"));

        // 人工 skip → 队列下一首又是 a（重复歌曲必须保留）
        nextAsAdmin();
        assertEquals("a", currentId());
        assertEquals(2, service.navigationHistorySizeForTest());

        // 自然结束 → b
        service.setPositionForTest(200_000);
        service.playerLoop();
        assertEquals("b", currentId());
        assertEquals(3, service.navigationHistorySizeForTest());

        previousAsAdmin();
        assertEquals("a", currentId());
        previousAsAdmin();
        assertEquals("a", currentId());
        assertFalse(service.getCurrentPlayerState().canPrevious(),
                "回到时间线最早一条后 canPrevious=false");
    }

    @Test
    void previousThenNextReplaysForwardTimelineThenContinuesOriginalQueue() {
        when(queueManager.pollNext(any(), anyBoolean(), anyBoolean(), anyMap(), anySet()))
                .thenReturn(queueItem("a"), queueItem("b"), queueItem("c"), queueItem("d"));

        service.playNextInQueueForTest();
        service.clearCurrentPlaybackForTest();
        service.playNextInQueueForTest();
        service.clearCurrentPlaybackForTest();
        service.playNextInQueueForTest();
        assertEquals("c", currentId());

        previousAsAdmin();
        assertEquals("b", currentId());
        previousAsAdmin();
        assertEquals("a", currentId());

        nextAsAdmin();
        assertEquals("b", currentId());
        nextAsAdmin();
        assertEquals("c", currentId());
        nextAsAdmin();
        assertEquals("d", currentId(), "前进时间线走完后继续原队列");

        // 只有 4 次真实队列取歌；回退/前进回放不碰队列
        verify(queueManager, times(4)).pollNext(any(), anyBoolean(), anyBoolean(), anyMap(), anySet());
    }

    @Test
    void navigationHistoryIsCappedAtFifty() {
        for (int i = 1; i <= 55; i++) {
            start("m" + i);
        }

        assertEquals(50, service.navigationHistorySizeForTest());
        assertEquals(49, service.navigationCursorForTest());

        for (int i = 0; i < 49; i++) {
            previousAsAdmin();
        }
        assertEquals("m6", currentId(), "只保留最近 50 条，最早可回到 m6");
        assertFalse(service.getCurrentPlayerState().canPrevious());

        previousAsAdmin();
        assertEquals("m6", currentId());
    }

    @Test
    void autoDjModeDisablesPreviousAndVoiceIsNeverReplayed() {
        start("a");
        start("b");
        props.getPrivateDj().setMode("FM");

        assertFalse(service.getCurrentPlayerState().canPrevious());
        previousAsAdmin();
        assertEquals("b", currentId(), "FM/DJ 运行时上一首禁用");

        service.applyFmDjSegmentForTest(playable("voice"),
                new PrivateDjSegment.Voice("https://x/voice.mp3", "voice", 1000L, "1", null));
        props.getPrivateDj().setMode("OFF");

        assertTrue(service.getCurrentPlayerState().canPrevious());
        previousAsAdmin();
        assertEquals("b", currentId(), "停止自动模式后上一首落在最后一条真实歌曲，不回放语音");
    }

    @Test
    void previousHonorsGuestSkipLockAndAdminBypass() {
        when(userService.getUser("member"))
                .thenReturn(Optional.of(new User("token-m", "member", "Member")));
        when(userService.getUser("guest"))
                .thenReturn(Optional.of(new User("token-g", "guest", "游客")));
        service.setVoteSkipEnabledForTest(true);
        service.setVoteSkipWaitTimeForTest(0);
        start("a");
        start("b");

        // 游客：拒绝，不产生票
        service.resetRateLimitForTest();
        service.previous("guest");
        assertEquals("b", currentId());
        assertEquals(0, service.getCurrentPlayerState().previousVotes());

        // skip 锁：收票前拒绝，不能先收票再借 SYSTEM 绕过
        service.setLock("SKIP", true);
        service.resetRateLimitForTest();
        service.previous("member");
        PlayerState locked = service.getCurrentPlayerState();
        assertEquals("b", currentId());
        assertEquals(0, locked.previousVotes());
        assertNull(locked.navigationVoteDirection());

        // 管理员 PREVIOUS 仍可越过锁
        previousAsAdmin();
        assertEquals("a", currentId());
    }

    @Test
    void lockingSkipClearsCollectedPreviousVotes() {
        when(userService.getUser("s-v1"))
                .thenReturn(Optional.of(new User("token-v1", "s-v1", "V1")));
        when(userService.getOnlineUserSummaries()).thenReturn(List.of(
                new UserSummary("owner", "s-owner", "Owner", false),
                new UserSummary("token-v1", "s-v1", "V1", false),
                new UserSummary("token-v2", "s-v2", "V2", false)));
        when(userService.getRecentlyActiveUserTokens()).thenReturn(Set.of("owner", "token-v1", "token-v2"));
        service.setVoteSkipEnabledForTest(true);
        service.setVoteSkipThresholdForTest(0.9);
        service.setVoteSkipWaitTimeForTest(0);
        start("a");
        start("b");

        service.resetRateLimitForTest();
        service.previous("s-v1");
        assertEquals(1, service.getCurrentPlayerState().previousVotes());

        service.setLock("SKIP", true);
        PlayerState locked = service.getCurrentPlayerState();
        assertEquals(0, locked.previousVotes(), "锁定后已收的上一首票必须清空");
        assertNull(locked.navigationVoteDirection());
        assertEquals("b", currentId(), "锁定后不得因旧票触发上一首");
    }

    @Test
    void previousAndNextVotesAreIndependentAndDirectionSwitches() {
        when(userService.getUser("s-v1"))
                .thenReturn(Optional.of(new User("token-v1", "s-v1", "V1")));
        when(userService.getUser("s-v2"))
                .thenReturn(Optional.of(new User("token-v2", "s-v2", "V2")));
        when(userService.getOnlineUserSummaries()).thenReturn(List.of(
                new UserSummary("owner", "s-owner", "Owner", false),
                new UserSummary("token-v1", "s-v1", "V1", false),
                new UserSummary("token-v2", "s-v2", "V2", false)));
        when(userService.getRecentlyActiveUserTokens()).thenReturn(Set.of("owner", "token-v1", "token-v2"));
        service.setVoteSkipEnabledForTest(true);
        service.setVoteSkipThresholdForTest(0.9);
        service.setVoteSkipWaitTimeForTest(0);
        start("a");
        start("b");

        service.resetRateLimitForTest();
        service.skipToNext("s-v1");
        PlayerState afterNext = service.getCurrentPlayerState();
        assertEquals(1, afterNext.currentVotes());
        assertEquals(0, afterNext.previousVotes());
        assertEquals("NEXT", afterNext.navigationVoteDirection());

        service.resetRateLimitForTest();
        service.previous("s-v2");
        PlayerState afterPrevious = service.getCurrentPlayerState();
        assertEquals(0, afterPrevious.currentVotes(), "切换方向后下一首票必须清零");
        assertEquals(1, afterPrevious.previousVotes());
        assertEquals("PREVIOUS", afterPrevious.navigationVoteDirection());
        assertEquals("b", currentId());
    }

    @Test
    void previousVotesRecomputeWhenVoterGoesOffline() {
        when(userService.getUser("s-v1"))
                .thenReturn(Optional.of(new User("token-v1", "s-v1", "V1")));
        when(userService.getOnlineUserSummaries()).thenReturn(List.of(
                new UserSummary("owner", "s-owner", "Owner", false),
                new UserSummary("token-v1", "s-v1", "V1", false),
                new UserSummary("token-v2", "s-v2", "V2", false)));
        when(userService.getRecentlyActiveUserTokens()).thenReturn(Set.of("owner", "token-v1", "token-v2"));
        service.setVoteSkipEnabledForTest(true);
        service.setVoteSkipThresholdForTest(0.9);
        service.setVoteSkipWaitTimeForTest(0);
        start("a");
        start("b");

        service.resetRateLimitForTest();
        service.previous("s-v1");
        assertEquals(1, service.getCurrentPlayerState().previousVotes());

        // v1 离线：票数与方向必须按在线成员重算
        when(userService.getOnlineUserSummaries()).thenReturn(List.of(
                new UserSummary("owner", "s-owner", "Owner", false),
                new UserSummary("token-v2", "s-v2", "V2", false)));
        when(userService.getRecentlyActiveUserTokens()).thenReturn(Set.of("owner", "token-v2"));
        PlayerState offline = service.getCurrentPlayerState();
        assertEquals(0, offline.previousVotes());
        assertNull(offline.navigationVoteDirection());
        assertEquals("b", currentId());
    }

    @Test
    void previousVotePassesThresholdAndNavigates() {
        when(userService.getUser("s-v1"))
                .thenReturn(Optional.of(new User("token-v1", "s-v1", "V1")));
        when(userService.getOnlineUserSummaries()).thenReturn(List.of(
                new UserSummary("owner", "s-owner", "Owner", false),
                new UserSummary("token-v1", "s-v1", "V1", false)));
        when(userService.getRecentlyActiveUserTokens()).thenReturn(Set.of("owner", "token-v1"));
        service.setVoteSkipEnabledForTest(true);
        service.setVoteSkipThresholdForTest(0.5);
        service.setVoteSkipWaitTimeForTest(0);
        start("a");
        start("b");

        service.resetRateLimitForTest();
        service.previous("s-v1");

        assertEquals("a", currentId());
        PlayerState state = service.getCurrentPlayerState();
        assertEquals(0, state.previousVotes(), "切歌后清票");
        assertNull(state.navigationVoteDirection());
        assertFalse(state.canPrevious());
    }

    @Test
    void previousVoteRespectsWaitTime() {
        when(userService.getUser("s-v1"))
                .thenReturn(Optional.of(new User("token-v1", "s-v1", "V1")));
        when(userService.getOnlineUserSummaries()).thenReturn(List.of(
                new UserSummary("owner", "s-owner", "Owner", false),
                new UserSummary("token-v1", "s-v1", "V1", false)));
        when(userService.getRecentlyActiveUserTokens()).thenReturn(Set.of("owner", "token-v1"));
        service.setVoteSkipEnabledForTest(true);
        service.setVoteSkipThresholdForTest(0.9);
        service.setVoteSkipWaitTimeForTest(15);
        start("a");
        start("b"); // 播放位置 0，未满 15 秒

        service.resetRateLimitForTest();
        service.previous("s-v1");

        PlayerState state = service.getCurrentPlayerState();
        assertEquals(0, state.previousVotes(), "未满 15 秒不得收上一首票");
        assertNull(state.navigationVoteDirection());
        assertEquals("b", currentId());
    }

    @Test
    void enqueuerCanForcePreviousWithoutWaitTime() {
        when(userService.getUser("s-owner"))
                .thenReturn(Optional.of(new User("owner", "s-owner", "Owner")));
        service.setVoteSkipEnabledForTest(true);
        service.setVoteSkipWaitTimeForTest(15);
        start("a");
        start("b"); // 当前曲点歌者 = owner

        service.resetRateLimitForTest();
        service.previous("s-owner");

        assertEquals("a", currentId(), "点歌者上一首特权不受 15 秒限制");
    }

    @Test
    void previousFailureKeepsCurrentPlaybackAndCursor() {
        start("a");
        start("b");
        start("c");
        when(api.getPlayableMusic("b")).thenReturn(Mono.error(new RuntimeException("boom")));

        service.resetRateLimitForTest();
        service.previous("SYSTEM");
        assertEquals("c", currentId(), "上一首失败不得覆盖当前播放");
        assertTrue(service.getCurrentPlayerState().canPrevious(), "失败不得提交游标");

        when(api.getPlayableMusic("b")).thenReturn(Mono.just(playable("b")));
        previousAsAdmin();
        assertEquals("b", currentId());
    }

    @Test
    void stalePreviousResultCannotOverrideNewPlayback() {
        Sinks.One<PlayableMusic> pendingPrevious = Sinks.one();
        start("a");
        start("b");
        start("c");
        when(api.getPlayableMusic("b")).thenReturn(pendingPrevious.asMono());

        service.resetRateLimitForTest();
        service.previous("SYSTEM"); // 异步 pending 目标 b
        when(queueManager.pollNext(any(), anyBoolean(), anyBoolean(), anyMap(), anySet()))
                .thenReturn(queueItem("d"));
        nextAsAdmin(); // 新操作：从队列播放 d
        assertEquals("d", currentId());

        pendingPrevious.tryEmitValue(playable("b"));
        assertEquals("d", currentId(), "stale previous 结果不得覆盖新播放");
    }

    @Test
    void lateNavigationResultWithStaleVersionIsRejectedAfterNewStart() {
        start("a");
        start("b");
        start("c");
        long staleVersion = service.playHeadVersionForTest();

        when(queueManager.pollNext(any(), anyBoolean(), anyBoolean(), anyMap(), anySet()))
                .thenReturn(queueItem("d"));
        nextAsAdmin();
        assertEquals("d", currentId());

        long currentVersion = service.playHeadVersionForTest();
        assertNotEquals(staleVersion, currentVersion, "新开始必须推进 playHeadVersion");

        // 模拟在 check 之后才到达的旧导航成功结果：版本校验与 apply 必须同锁
        boolean applied = service.applyNavigationResultForTest(
                playable("late"), queueItem("late"), staleVersion);

        assertFalse(applied, "过期版本不得应用");
        assertEquals("d", currentId(), "晚到导航结果不得回写新播放");
        assertEquals(currentVersion, service.playHeadVersionForTest());
        assertEquals(4, service.navigationHistorySizeForTest(), "过期结果不得追加时间线");
    }

    @Test
    void lateNavigationErrorDoesNotClearNewLoadingState() {
        start("a");
        start("b");
        start("c");

        Sinks.One<PlayableMusic> pendingPrevious = Sinks.one();
        when(api.getPlayableMusic("b")).thenReturn(pendingPrevious.asMono());
        previousAsAdmin();
        assertTrue(service.getCurrentPlayerState().isLoading());

        // 新的 skip 开始（新的 loading 状态），随后旧 previous 才报错
        Sinks.One<PlayableMusic> pendingNext = Sinks.one();
        when(queueManager.pollNext(any(), anyBoolean(), anyBoolean(), anyMap(), anySet()))
                .thenReturn(queueItem("d"));
        when(api.getPlayableMusic("d")).thenReturn(pendingNext.asMono());
        nextAsAdmin();
        assertTrue(service.getCurrentPlayerState().isLoading(), "新操作应处于 loading");

        pendingPrevious.tryEmitError(new RuntimeException("late navigation error"));

        assertTrue(service.getCurrentPlayerState().isLoading(),
                "旧导航错误不得清掉新操作的 loading");
        assertNull(service.getCurrentPlayerState().nowPlaying());
    }

    @Test
    void naturalFinishAfterPreviousReturnsToForwardTimeline() {
        start("a");
        start("b");
        start("c");
        previousAsAdmin();
        assertEquals("b", currentId());

        service.setPositionForTest(200_000);
        service.playerLoop();

        assertEquals("c", currentId(), "回退后自然结束应优先回到前进时间线");
        verify(queueManager, never()).pollNext(any(), anyBoolean(), anyBoolean(), anyMap(), anySet());
    }

    @Test
    void playerStateExposesNavigationFields() throws Exception {
        start("a");
        start("b");

        PlayerState state = service.getCurrentPlayerState();
        assertTrue(state.canPrevious());
        assertEquals(0, state.previousVotes());
        assertNull(state.navigationVoteDirection());

        String json = new ObjectMapper().writeValueAsString(state);
        assertTrue(json.contains("\"canPrevious\":true"), json);
        assertTrue(json.contains("\"previousVotes\":0"), json);
        assertTrue(json.contains("\"navigationVoteDirection\":null"), json);
    }
}
