package org.thornex.musicparty.service;

import jakarta.annotation.PostConstruct;
import lombok.extern.slf4j.Slf4j;
import org.springframework.context.ApplicationEventPublisher;
import org.springframework.context.event.EventListener;
import org.springframework.scheduling.annotation.Scheduled;
import org.springframework.stereotype.Service;
import org.thornex.musicparty.config.AppProperties;
import org.thornex.musicparty.dto.*;
import org.thornex.musicparty.dto.SettingsSnapshot;
import org.thornex.musicparty.dto.PrivateDjSegment;
import org.thornex.musicparty.enums.CacheStatus;
import org.thornex.musicparty.enums.PlayerAction;
import org.thornex.musicparty.enums.PlayMode;
import org.thornex.musicparty.enums.QueueItemStatus;
import org.thornex.musicparty.enums.TopResult;
import org.thornex.musicparty.event.*;
import org.thornex.musicparty.exception.ApiRequestException;
import org.thornex.musicparty.exception.BilibiliLoadFailure;
import org.thornex.musicparty.service.api.IMusicApiService;
import org.thornex.musicparty.service.api.NeteaseMusicApiService;
import org.thornex.musicparty.service.stream.LiveStreamService;
import reactor.core.publisher.Mono;

import java.time.Duration;
import java.util.*;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.CopyOnWriteArrayList;
import java.util.concurrent.TimeoutException;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.concurrent.atomic.AtomicLong;
import java.util.concurrent.atomic.AtomicReference;
import java.util.function.Function;
import java.util.stream.Collectors;

@Service
@Slf4j
public class MusicPlayerService {

    private final Map<String, IMusicApiService> apiServiceMap;
    private final UserService userService;
    private final LocalCacheService localCacheService;
    // ChatService dependency removed to break circular reference
    private final LiveStreamService liveStreamService;

    // --- Refactored Dependencies ---
    private final MusicQueueManager queueManager;
    private final ApplicationEventPublisher eventPublisher;
    private final AppProperties appProperties;
    private final NeteaseMusicApiService neteaseMusicApiService;
    private final PrivateDjService privateDjService;

    // --- Player State ---
    private final AtomicReference<PlayableMusic> currentMusic = new AtomicReference<>(null);
    private final AtomicReference<String> currentEnqueuerId = new AtomicReference<>(null);
    private final AtomicReference<String> currentEnqueuerName = new AtomicReference<>(null);

    // 核心计时逻辑
    private final AtomicLong positionAnchor = new AtomicLong(0); // 上一次更新状态时的进度(ms)
    private final AtomicLong timestampAnchor = new AtomicLong(0); // 上一次更新状态时的系统时间(ms)


    private final AtomicBoolean isShuffle = new AtomicBoolean(false);
    private final AtomicReference<PlayMode> playMode = new AtomicReference<>(PlayMode.SEQUENTIAL);
    private final AtomicBoolean isFairShuffle;
    private final AtomicBoolean allowOfflineShuffle;
    private final AtomicBoolean isPaused = new AtomicBoolean(false);
    private final AtomicBoolean isPauseLocked = new AtomicBoolean(false);
    private final AtomicBoolean isSkipLocked = new AtomicBoolean(false);
    private final AtomicBoolean isPlayModeLocked = new AtomicBoolean(false);
    // 进度调整锁：默认锁定（旧持久化数据没有该字段时也保持锁定）
    private final AtomicBoolean isSeekLocked = new AtomicBoolean(true);
    private final AtomicBoolean isLoading = new AtomicBoolean(false);
    private final AtomicBoolean isStreamActive = new AtomicBoolean(false);

    // 当前播放标识：每开始一首新歌/新片段生成一次；seek/pause 不更新。
    // 客户端 seek 必须携带它，切歌期间的旧请求会因标识不匹配被拒绝。
    private final AtomicReference<String> playbackId = new AtomicReference<>("");

    // 成功 seek 的单调版本号：初始 0，仅 applySeek 成功时在 playbackLock 内自增。
    // 前台用它识别"几百毫秒/1 秒"的小幅明确跳转（低于 2 秒纠偏阈值时也不会被忽略）。
    private final AtomicLong seekRevision = new AtomicLong(0);

    // 播放状态（currentMusic / 锚点 / 暂停 / playbackId）的互斥锁：
    // 保证 seek 的"校验 + 更新锚点"与异步换歌的"应用新歌"不会交错。
    private final Object playbackLock = new Object();

    // 独立导航时间线：最近 50 次成功开始播放（重复歌曲保留），仅内存、不持久化，
    // 与 queueManager 的去重播放历史完全无关。cursor 指向当前正在播放的条目；
    // cursor=-1 表示当前播放不在时间线内（例如 DJ 语音段）。
    private static final int NAVIGATION_HISTORY_LIMIT = 50;
    private final List<NavigationEntry> navigationHistory = new ArrayList<>();
    private int navigationCursor = -1;

    // 投票切歌状态
    private final AtomicBoolean isVoteSkipEnabled = new AtomicBoolean(false);
    private final AtomicReference<Double> voteSkipThreshold = new AtomicReference<>(0.5);
    private final AtomicReference<Integer> voteSkipWaitTime = new AtomicReference<>(15);
    private final Set<String> skipVotes = ConcurrentHashMap.newKeySet();       // 下一首票
    private final Set<String> previousVotes = ConcurrentHashMap.newKeySet();   // 上一首票（独立）
    private final AtomicReference<String> navigationVoteDirection = new AtomicReference<>(null);

    private final Map<String, Object> likeLock = new HashMap<>();
    private Set<String> currentLikedUserIds;
    private List<Long> currentLikeMarkers;

    private final AtomicLong lastControlTimestamp = new AtomicLong(0);
    private static final long GLOBAL_COOLDOWN_MS = 1000;
    private static final long IDLE_RESET_TIMEOUT_MS = Duration.ofMinutes(20).toMillis();

    private final AtomicLong playHeadVersion = new AtomicLong(0);
    private record QueueLoad(long version, MusicQueueItem item) {}
    private volatile QueueLoad queueLoad;

    // 私人FM/DJ 播放失败指数退避（5s→10s→20s→40s→80s，封顶 80s）
    private final AtomicLong fmDjRetryAt = new AtomicLong(0);
    private final AtomicInteger fmDjFailCount = new AtomicInteger(0);
    private static final long FM_DJ_MAX_BACKOFF_MS = 80_000L;

    // 当前播放段是否为 DJ 语音（语音段播完不进历史记录）
    private final AtomicBoolean currentIsVoice = new AtomicBoolean(false);

    /** 导航时间线条目：只保存重播所需元数据，播放直链在回放时重新解析。 */
    private record NavigationEntry(Music music, String enqueuerToken, String enqueuerName, boolean fmDj) {}

    public MusicPlayerService(List<IMusicApiService> apiServices, UserService userService,
                              LocalCacheService localCacheService,
                              LiveStreamService liveStreamService,
                              MusicQueueManager queueManager,
                              ApplicationEventPublisher eventPublisher,
                              AppProperties appProperties,
                              NeteaseMusicApiService neteaseMusicApiService,
                              PrivateDjService privateDjService) {
        this.apiServiceMap = apiServices.stream()
                .collect(Collectors.toMap(IMusicApiService::getPlatformName, Function.identity()));
        this.userService = userService;
        this.localCacheService = localCacheService;
        this.liveStreamService = liveStreamService;
        this.queueManager = queueManager;
        this.eventPublisher = eventPublisher;
        this.appProperties = appProperties;
        this.neteaseMusicApiService = neteaseMusicApiService;
        this.privateDjService = privateDjService;
        this.isFairShuffle = new AtomicBoolean(true);
        this.allowOfflineShuffle = new AtomicBoolean(false);
        this.currentLikedUserIds = ConcurrentHashMap.newKeySet();
        this.currentLikeMarkers = new CopyOnWriteArrayList<>();
    }

    @PostConstruct
    public void init() {
        log.info("MusicPlayerService initialized with {} API services: {}", apiServiceMap.size(), apiServiceMap.keySet());
        
        // 从配置初始化投票参数
        AppProperties.PlayerConfig playerConfig = appProperties.getPlayer();
        isVoteSkipEnabled.set(playerConfig.isVoteSkipEnabled());
        voteSkipThreshold.set(playerConfig.getVoteSkipThreshold());
        voteSkipWaitTime.set(playerConfig.getVoteSkipWaitTime());
    }

    @Scheduled(fixedRate = 1000)
    public void playerLoop() {
        PlayableMusic finishedMusic = null;
        boolean finishedIsVoice = false;
        boolean repeatOneRestart = false;
        String repeatOneName = null;
        boolean noCurrentTrack;

        // 到尾判定 / 单曲循环重启 / 清空当前曲必须与 seek、异步换歌共用同一把锁：
        // 否则 seek 可能落在"已读到旧进度"与"清空/切歌"之间，被旧进度提前切歌。
        synchronized (playbackLock) {
            if (isPaused.get()) {
                return;
            }

            PlayableMusic music = currentMusic.get();
            noCurrentTrack = music == null;

            if (music != null) {
                long currentPos = calculateCurrentPosition();

                // 检查是否播放结束
                if (currentPos >= music.duration() && music.duration() > 0) {
                    if (playMode.get() == PlayMode.REPEAT_ONE) {
                        // 单曲循环模式：原子地重置进度并发布新 playbackId
                        // 前端 AudioEngine 通过 @seeked 事件检测进度跳变并自动重启播放
                        positionAnchor.set(0);
                        timestampAnchor.set(System.currentTimeMillis());
                        playbackId.set(UUID.randomUUID().toString());
                        repeatOneRestart = true;
                        repeatOneName = music.name();
                    } else {
                        // 原子地做"到尾"判定 + 清空：旧 playbackId 立即失效，
                        // 判定与清空之间不会插入一个针对旧曲的 seek。
                        finishedMusic = music;
                        finishedIsVoice = currentIsVoice.get();
                        currentMusic.set(null);
                        positionAnchor.set(0);
                        playbackId.set("");
                        isLoading.set(false);
                    }
                }
            }
        }

        if (repeatOneRestart) {
            log.info("Repeat-one mode: restarting {}", repeatOneName);
            broadcastFullPlayerState();
            return;
        }

        if (finishedMusic != null) {
            log.info("Song finished: {}", finishedMusic.name());
            // DJ 语音段不进历史记录（spec/plan 明确要求；否则空队时会从历史取到语音并被当作真实网易云歌曲导致 NPE）
            if (!finishedIsVoice) {
                queueManager.addToHistory(new Music(
                        finishedMusic.id(),
                        finishedMusic.name(),
                        finishedMusic.artists(),
                        finishedMusic.duration(),
                        finishedMusic.platform(),
                        finishedMusic.coverUrl()
                ));
            }
            // 历史记录 / 下一首调度都在锁外执行，避免把队列锁带进播放锁。
            // 若用户回退过，自然结束优先回到前进时间线，再继续原队列。
            playNextAfterCurrent();
            return;
        }

        if (noCurrentTrack) {
            if (userService.getOnlineUserSummaries().isEmpty() && !isStreamActive.get()) {
                return;
            }
            if (System.currentTimeMillis() >= fmDjRetryAt.get()
                    && (shouldPlayPrivateFmDj() || !queueManager.getQueueSnapshot().isEmpty())) {
                playNextInQueue();
            }
        }
    }

    private synchronized void playNextInQueue() {
        if (currentMusic.get() != null || isLoading.get()) {
            return;
        }

        // 加入队列功能：按条件同步 FM 标记（SHUFFLE + 模式非关闭 + 加入队列且非托管 → 在队，否则移除）
        syncFmMarker();

        // 播放源决策：托管 > (队列有有效歌曲则队列) > 填充空白
        if (shouldPlayPrivateFmDj()) {
            playFmDjNext();
            return;
        }

        Map<String, QueueItemStatus> statusMap = buildStatusMap();

        Set<String> onlineUserTokens = userService.getRecentlyActiveUserTokens();

        MusicQueueItem nextItem = queueManager.pollNext(playMode.get(), isFairShuffle.get(), allowOfflineShuffle.get(), statusMap, onlineUserTokens);

        if (isFmMarker(nextItem)) {
            playFmMarkerNext(nextItem);
            return;
        }
        if (nextItem == null) {
            if (isLoading.get()) {
                isLoading.set(false);
            }
            broadcastFullPlayerState();
            return;
        }

        // Handle failed items
        if (nextItem.status() == QueueItemStatus.FAILED ||
                (statusMap.get(nextItem.music().id()) == QueueItemStatus.FAILED)) {
            // B站下载失败不直接跳过：getPlayableMusic 会尝试 html5 直连兜底，
            // 兜底也失败时再由下方 getPlayableMusic 的错误处理器跳过该曲。
            if (!"bilibili".equalsIgnoreCase(nextItem.music().platform())) {
                log.warn("Skipping failed song: {}", nextItem.music().name());
                publishLoadNotice("《" + nextItem.music().name() + "》加载失败，已跳过：音源暂不可用");
                playNextInQueue(); // Recursively try next
                return;
            }
            log.warn("Bilibili download failed for {}, attempting html5 direct-play rescue.", nextItem.music().name());
        }

        // 增加版本号，这表示"开始一次新的播放尝试"；与导航 apply 的版本校验共用同一把锁
        long currentVersion;
        synchronized (playbackLock) {
            currentVersion = playHeadVersion.incrementAndGet();
            queueLoad = new QueueLoad(currentVersion, nextItem);
            isLoading.set(true);
        }
        broadcastFullPlayerState();
        isPaused.set(false);

        log.info("Playing next: {}", nextItem.music().name());

        var failedCache = "bilibili".equals(nextItem.music().platform())
                ? localCacheService.getCacheEntry(nextItem.music().id()) : null;
        try {
            IMusicApiService service = getApiService(nextItem.music().platform());
            requirePlayable(service.getPlayableMusic(nextItem.music().id()))
                    .subscribe(song -> applyNewSong(song, nextItem, null, currentVersion),
                            error -> failQueueLoad(currentVersion, nextItem, failedCache, error));
        } catch (Exception e) {
            failQueueLoad(currentVersion, nextItem, failedCache, e);
        }
    }

    private Mono<PlayableMusic> requirePlayable(Mono<PlayableMusic> source) {
        return source.switchIfEmpty(Mono.error(new IllegalStateException("音源返回了空结果")))
                .timeout(Duration.ofSeconds(10), Mono.error(new IllegalStateException("获取音源超时，请稍后重试")));
    }

    private void failQueueLoad(long version, MusicQueueItem item, LocalCacheService.CacheEntry cached, Throwable error) {
        if (!clearLoadingIfCurrent(version)) return;
        log.warn("Play failed for {}: {}", item.music().name(), error.getClass().getSimpleName());
        if ("bilibili".equals(item.music().platform())) {
            if (cached == null || cached.getStatus() != CacheStatus.FAILED) {
                publishLoadNotice("《" + item.music().name() + "》加载失败，已跳过：" + BilibiliLoadFailure.classify(error).explanation());
            } else if (cached.claimFailureNotice()) {
                publishLoadNotice("《" + item.music().name() + "》加载失败，已跳过：" + cached.getFailureReason().explanation());
            }
        } else {
            publishLoadNotice("《" + item.music().name() + "》加载失败，已跳过：音源暂不可用");
        }
        broadcastFullPlayerState();
        playNextInQueue();
    }

    /** 播放源决策：托管 > (队列有有效歌曲则队列) > 填充空白 */
    boolean shouldPlayPrivateFmDj() {
        AppProperties.PrivateDjConfig c = appProperties.getPrivateDj();
        if ("OFF".equals(c.getMode())) return false;
        if (c.isCustodyEnabled()) return true;
        if (c.isFillBlankEnabled()) {
            return !queueManager.hasPlayableItems(buildStatusMap());
        }
        return false;
    }

    /** 从私人FM/DJ 内容提供器取下一段并播放（托管 / 填充空白共用） */
    private void playFmDjNext() {
        long version;
        synchronized (playbackLock) {
            version = playHeadVersion.incrementAndGet();
            isLoading.set(true);
        }
        broadcastFullPlayerState();
        Mono.defer(privateDjService::nextSegment)
                .switchIfEmpty(Mono.error(new IllegalStateException("私人电台返回了空结果")))
                .timeout(Duration.ofSeconds(15))
                .subscribe(
                        segment -> {
                            if (playHeadVersion.get() != version) return;
                            loadFmDjPlayable(segment, version, false);
                        },
                        error -> handleFmDjError(version, error));
    }

    /** FM 标记被选中 → 强制取私人FM 段播放 */
    private void playFmMarkerNext(MusicQueueItem marker) {
        // 选中即移除（pollNext），这里立刻补回，保证"私人FM"在播放期间也常驻队列可见
        syncFmMarker();
        long version;
        synchronized (playbackLock) {
            version = playHeadVersion.incrementAndGet();
            isLoading.set(true);
        }
        broadcastFullPlayerState();
        Mono.defer(privateDjService::nextFmSegment)
                .switchIfEmpty(Mono.error(new IllegalStateException("私人电台返回了空结果")))
                .timeout(Duration.ofSeconds(15))
                .subscribe(
                        segment -> {
                            if (playHeadVersion.get() != version) return;
                            loadFmDjPlayable(segment, version, true);
                        },
                        error -> handleFmDjError(version, error));
    }

    private boolean isFmMarker(MusicQueueItem item) {
        return item != null && MusicQueueManager.FM_MARKER_ID.equals(item.music().platform());
    }

    /**
     * 加入队列功能：SHUFFLE + 模式非关闭(OFF) + 加入队列且非托管时确保 FM 标记在队；
     * 任一条件不满足时移除标记（对称清理，防止陈旧标记在 SEQUENTIAL 等路径被选中触发 FM 播放）。
     */
    void syncFmMarker() {
        AppProperties.PrivateDjConfig c = appProperties.getPrivateDj();
        boolean shouldPresent = !"OFF".equals(c.getMode()) && c.isJoinQueueEnabled()
                && !c.isCustodyEnabled() && playMode.get() == PlayMode.SHUFFLE;
        if (shouldPresent) {
            queueManager.ensureFmMarker();
        } else {
            queueManager.removeFmMarker();
        }
    }

    // ---- 测试辅助（仅测试使用）----
    void setPlayModeForTest(PlayMode mode) { playMode.set(mode); }
    void syncFmMarkerForTest() { syncFmMarker(); }
    void playFmMarkerNextForTest(MusicQueueItem marker) { playFmMarkerNext(marker); }
    void setPositionForTest(long positionMs) { positionAnchor.set(positionMs); }
    void applyFmDjSegmentForTest(PlayableMusic music, PrivateDjSegment segment) { applyFmDjSegment(music, segment, false); }
    void setPausedForTest(boolean paused) { isPaused.set(paused); }
    void setLoadingForTest(boolean loading) { isLoading.set(loading); }
    void clearCurrentPlaybackForTest() { clearCurrentPlayback(); }
    void resetRateLimitForTest() { lastControlTimestamp.set(0); }
    void playNextInQueueForTest() { playNextInQueue(); }
    void setVoteSkipEnabledForTest(boolean enabled) { isVoteSkipEnabled.set(enabled); }
    void setVoteSkipThresholdForTest(double threshold) { voteSkipThreshold.set(threshold); }
    void setVoteSkipWaitTimeForTest(int seconds) { voteSkipWaitTime.set(seconds); }
    int navigationHistorySizeForTest() { synchronized (playbackLock) { return navigationHistory.size(); } }
    int navigationCursorForTest() { synchronized (playbackLock) { return navigationCursor; } }
    long playHeadVersionForTest() { return playHeadVersion.get(); }

    /** 测试用：模拟携带 expectedVersion 的导航成功结果（版本过期时不得应用）。 */
    boolean applyNavigationResultForTest(PlayableMusic playable, MusicQueueItem item, long expectedVersion) {
        return applyNewSong(playable, item, null, expectedVersion);
    }

    /** 测试用：直接应用一次普通（非导航回放）的成功播放。 */
    void applyNewSongForTest(Music music, PlayableMusic playable, UserSummary enqueuer) {
        applyNewSong(playable, new MusicQueueItem(UUID.randomUUID().toString(), music, enqueuer, QueueItemStatus.READY));
    }

    private void loadFmDjPlayable(PrivateDjSegment segment, long version, boolean forceFm) {
        Mono<PlayableMusic> playableMono;
        if (segment instanceof PrivateDjSegment.Song s) {
            // FM/DJ 推荐歌曲用 eapi /song/url 取直链（普通点播的 getPlayableMusic 用 /song/url/v1，
            // 对 fee=1/8 推荐歌曲会 404），并从段信息直接构造，省一次 /song/detail。
            playableMono = neteaseMusicApiService.getFmDjSongUrl(s.songId())
                    .map(url -> new PlayableMusic(
                            s.songId(), s.name(), s.artists(), s.durationMs(),
                            "netease", url, s.coverUrl(), false));
        } else if (segment instanceof PrivateDjSegment.Voice v) {
            playableMono = Mono.just(new PlayableMusic(
                    v.voiceId(), "AI DJ", List.of("私人DJ"), v.durationMs(),
                    "netease", v.voiceUrl(), v.relatedCoverUrl(), false));
        } else {
            handleFmDjError(version, new IllegalStateException("Unknown segment"));
            return;
        }
        requirePlayable(playableMono).subscribe(
                pm -> {
                    if (playHeadVersion.get() != version) return;
                    applyFmDjSegment(pm, segment, forceFm);
                },
                error -> handleFmDjError(version, error));
    }

    private void applyFmDjSegment(PlayableMusic music, PrivateDjSegment segment, boolean forceFm) {
        boolean djMode = "DJ".equals(appProperties.getPrivateDj().getMode());
        // 新片段开始：在同一把锁内同时发布 playbackId 与新锚点，seek 不会看到"半切换"状态
        synchronized (playbackLock) {
            currentLikedUserIds.clear();
            currentLikeMarkers.clear();
            skipVotes.clear();
            previousVotes.clear();
            navigationVoteDirection.set(null);
            currentMusic.set(music);
            currentIsVoice.set(segment instanceof PrivateDjSegment.Voice);
            currentEnqueuerId.set(MusicQueueManager.FM_MARKER_USER_TOKEN);
            currentEnqueuerName.set(forceFm ? "私人FM" : (djMode ? "私人DJ" : "私人FM"));
            positionAnchor.set(0);
            timestampAnchor.set(System.currentTimeMillis());
            isPaused.set(false);
            isLoading.set(false);
            playbackId.set(UUID.randomUUID().toString());

            if (segment instanceof PrivateDjSegment.Voice) {
                // DJ 语音不属于"歌曲"：不进入导航时间线，并丢弃已回退产生的前进分支。
                // 停止自动模式后上一首会落在最后一条真实歌曲上，绝不会回放语音。
                discardForwardNavigationLocked();
                navigationCursor = -1;
            } else {
                recordNavigationEntryLocked(
                        new Music(music.id(), music.name(), music.artists(), music.duration(),
                                music.platform(), music.coverUrl()),
                        MusicQueueManager.FM_MARKER_USER_TOKEN,
                        currentEnqueuerName.get(),
                        true);
            }
        }
        fmDjFailCount.set(0);
        fmDjRetryAt.set(0);

        if (segment instanceof PrivateDjSegment.Song s) {
            queueManager.addToHistory(new Music(s.songId(), s.name(), s.artists(),
                    s.durationMs(), "netease", s.coverUrl()));
        }

        log.info("Now playing (private {}): {}", djMode ? "DJ" : "FM", music.name());
        broadcastFullPlayerState();
        broadcastQueueUpdate();
        eventPublisher.publishEvent(new SystemMessageEvent(this,
                SystemMessageEvent.Level.INFO, PlayerAction.PLAY_START, "__FM__", music.name()));
    }

    private void handleFmDjError(long version, Throwable error) {
        if (playHeadVersion.get() != version) return;
        log.error("Private FM/DJ segment failed: {}", error.getMessage());
        int fails = fmDjFailCount.incrementAndGet();
        long backoff = Math.min(5_000L << Math.min(fails - 1, 4), FM_DJ_MAX_BACKOFF_MS);
        fmDjRetryAt.set(System.currentTimeMillis() + backoff);
        isLoading.set(false);
        broadcastFullPlayerState();
        eventPublisher.publishEvent(new SystemMessageEvent(this,
                SystemMessageEvent.Level.ERROR, PlayerAction.SYSTEM_MESSAGE, "SYSTEM", "私人FM/DJ 获取失败，稍后自动重试"));
    }

    private long calculateCurrentPosition() {
        if (currentMusic.get() == null) return 0;
        if (isPaused.get()) {
            return positionAnchor.get();
        } else {
            long now = System.currentTimeMillis();
            long elapsed = now - timestampAnchor.get();
            return positionAnchor.get() + elapsed;
        }
    }

    /**
     * 清空当前播放（换歌/重置）：同一把锁内让旧 playbackId 立即失效，
     * 保证切歌窗口内到达的旧 seek 请求不会作用到下一首。
     */
    private void clearCurrentPlayback() {
        synchronized (playbackLock) {
            currentMusic.set(null);
            positionAnchor.set(0);
            playbackId.set("");
            isLoading.set(false);
        }
    }

    // ==================== 上一首/下一首导航时间线 ====================

    private boolean isAutoDjModeActive() {
        return !"OFF".equals(appProperties.getPrivateDj().getMode());
    }

    /**
     * 追加一条"成功开始播放"的时间线记录（调用方必须持有 playbackLock）。
     * 若当前游标处于历史中间，说明开始了一次新的播放分支，先丢弃原来的前进分支。
     */
    private void recordNavigationEntryLocked(Music music, String enqueuerToken, String enqueuerName, boolean fmDj) {
        if (music == null) return;
        if (navigationCursor >= 0 && navigationCursor < navigationHistory.size() - 1) {
            navigationHistory.subList(navigationCursor + 1, navigationHistory.size()).clear();
        }
        navigationHistory.add(new NavigationEntry(music, enqueuerToken, enqueuerName, fmDj));
        if (navigationHistory.size() > NAVIGATION_HISTORY_LIMIT) {
            int overflow = navigationHistory.size() - NAVIGATION_HISTORY_LIMIT;
            navigationHistory.subList(0, overflow).clear();
        }
        navigationCursor = navigationHistory.size() - 1;
    }

    /** 丢弃游标之后的前进分支（调用方必须持有 playbackLock）。 */
    private void discardForwardNavigationLocked() {
        if (navigationCursor >= 0 && navigationCursor < navigationHistory.size() - 1) {
            navigationHistory.subList(navigationCursor + 1, navigationHistory.size()).clear();
        }
    }

    /** 按对象身份查找条目（重复歌曲的 record 值相等，不能用 equals）。 */
    private int indexOfNavigationEntryLocked(NavigationEntry target) {
        for (int i = 0; i < navigationHistory.size(); i++) {
            if (navigationHistory.get(i) == target) return i;
        }
        return -1;
    }

    /** 调用方必须持有 playbackLock。 */
    private boolean computeCanPreviousLocked() {
        if (isAutoDjModeActive()) return false;
        if (navigationHistory.isEmpty()) return false;
        if (navigationCursor < 0) return true; // 当前是未记录的语音段 → 上一条真实歌曲可回
        return navigationCursor > 0 && navigationCursor < navigationHistory.size();
    }

    /** 调用方必须持有 playbackLock。 */
    private int previousTargetIndexLocked() {
        if (isAutoDjModeActive() || navigationHistory.isEmpty()) return -1;
        if (navigationCursor < 0) return navigationHistory.size() - 1;
        if (navigationCursor >= navigationHistory.size()) return -1;
        return navigationCursor > 0 ? navigationCursor - 1 : -1;
    }

    private void applyNewSong(PlayableMusic music, MusicQueueItem queueItem) {
        applyNewSong(music, queueItem, null, null);
    }

    private boolean applyNewSong(PlayableMusic music, MusicQueueItem queueItem, NavigationEntry navigationTarget) {
        return applyNewSong(music, queueItem, navigationTarget, null);
    }

    /**
     * 应用一首新歌。
     * @param navigationTarget 非 null 表示这是上一首/前进时间线回放：成功后把游标提交到该条目，
     *                         且不重复追加时间线；为 null 表示普通新播放，成功后追加并移动游标。
     * @param expectedVersion 导航异步结果携带的 playHeadVersion；非 null 时在同一把锁内先校验，
     *                        版本已被新导航/skip 推进则直接丢弃，避免 check 与 apply 之间被插入新状态。
     * @return 是否真正应用（版本过期/导航目标已被截断/替换时返回 false，不覆盖新状态）
     */
    private boolean applyNewSong(PlayableMusic music, MusicQueueItem queueItem,
                                NavigationEntry navigationTarget, Long expectedVersion) {
        // 新歌开始：版本校验、状态写入与导航游标提交必须在同一把锁内完成
        synchronized (playbackLock) {
            if (expectedVersion != null && playHeadVersion.get() != expectedVersion) {
                return false;
            }
            int targetIndex = -1;
            if (navigationTarget != null) {
                targetIndex = indexOfNavigationEntryLocked(navigationTarget);
                if (targetIndex < 0) {
                    // 目标条目已被新的播放分支/50 条上限截断，丢弃这次结果
                    return false;
                }
            }

            currentLikedUserIds.clear();
            currentLikeMarkers.clear();
            skipVotes.clear(); // 切歌时清空投票
            previousVotes.clear();
            navigationVoteDirection.set(null);

            // 重置计时器
            currentMusic.set(music);
            currentIsVoice.set(false);
            currentEnqueuerId.set(queueItem.enqueuedBy().token());
            currentEnqueuerName.set(queueItem.enqueuedBy().name());

            positionAnchor.set(0);
            timestampAnchor.set(System.currentTimeMillis());
            isPaused.set(false);
            isLoading.set(false);
            playbackId.set(UUID.randomUUID().toString());

            if (targetIndex >= 0) {
                // 仅成功播放后才提交游标；前进时间线保持不动
                navigationCursor = targetIndex;
            } else {
                recordNavigationEntryLocked(queueItem.music(), queueItem.enqueuedBy().token(),
                        queueItem.enqueuedBy().name(), false);
            }
        }

        log.info("Now playing: {}", music.name());
        broadcastFullPlayerState();
        broadcastQueueUpdate();

        // 发布开始播放事件 (用于聊天栏展示)
        eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.INFO, PlayerAction.PLAY_START, queueItem.enqueuedBy().token(), queueItem.enqueuedBy().name(), music.name()));
        return true;
    }

    public PlayerState getCurrentPlayerState() {
        // 1) 在 playbackLock 内一次性取得播放相关字段的一致快照。
        //    music / 进度 / paused / loading / enqueuer / playbackId 必须来自同一个临界区，
        //    否则换歌并发时可能广播"旧歌曲 + 新 playbackId/新进度"，破坏 seek 旧请求防护。
        final NowPlayingInfo infoSnapshot;
        final boolean pausedSnapshot;
        final boolean loadingSnapshot;
        final boolean seekLockedSnapshot;
        final String playbackIdSnapshot;
        final String enqueuerTokenSnapshot;
        final long seekRevisionSnapshot;
        final boolean canPreviousSnapshot;

        synchronized (playbackLock) {
            PlayableMusic music = currentMusic.get();
            pausedSnapshot = isPaused.get();
            loadingSnapshot = isLoading.get();
            seekLockedSnapshot = isSeekLocked.get();
            playbackIdSnapshot = playbackId.get();
            enqueuerTokenSnapshot = currentEnqueuerId.get();
            seekRevisionSnapshot = seekRevision.get();
            canPreviousSnapshot = computeCanPreviousLocked();

            if (music != null) {
                infoSnapshot = new NowPlayingInfo(
                        music,
                        calculateCurrentPosition(), // 同一临界区内计算，进度与歌曲严格对应
                        enqueuerTokenSnapshot,
                        currentEnqueuerName.get(),
                        Set.copyOf(currentLikedUserIds),
                        List.copyOf(currentLikeMarkers)
                );
            } else {
                infoSnapshot = null;
            }
        }

        // 2) 锁外组装队列 / 用户 / 投票 / 配置等剩余数据；这些读取不参与 seek 一致性。
        Set<String> onlineTokens = userService.getRecentlyActiveUserTokens();
        int currentVoteCount = (int) skipVotes.stream().filter(onlineTokens::contains).count();
        int previousVoteCount = (int) previousVotes.stream().filter(onlineTokens::contains).count();
        String voteDirection = resolveNavigationVoteDirection(currentVoteCount, previousVoteCount);
        int eligibleCount = calculateEligibleUsers(onlineTokens, enqueuerTokenSnapshot);

        PlayMode currentPlayMode = playMode.get();
        List<UserSummary> members = userService.getRoomMembers();
        return new PlayerState(
                infoSnapshot,
                getQueueWithUpdatedStatus(),
                currentPlayMode.name(),
                currentPlayMode == PlayMode.SHUFFLE,
                isFairShuffle.get(),
                allowOfflineShuffle.get(),
                members.stream().filter(member -> member.sessionId() != null).toList(),
                members.stream().filter(member -> member.sessionId() == null).toList(),
                pausedSnapshot,
                isPauseLocked.get(),
                isSkipLocked.get(),
                isPlayModeLocked.get(),
                loadingSnapshot,
                liveStreamService.getStreamListenerCount(),
                liveStreamService.isEnabled(),
                isVoteSkipEnabled.get(),
                voteSkipThreshold.get(),
                voteSkipWaitTime.get(),
                currentVoteCount,
                eligibleCount,
                new PlayerState.AppConfigSummary(
                        appProperties.getQueue().getMaxSize(),
                        appProperties.getQueue().getHistorySize(),
                        appProperties.getQueue().getMaxUserSongs(),
                        appProperties.getPlayer().getMaxPlaylistImportSize(),
                        appProperties.getChat().getMaxHistorySize(),
                        appProperties.getChat().getMinIntervalMs(),
                        appProperties.getChat().getMaxMessageLength(),
                        appProperties.getNetease().isEnabled(),
                        appProperties.getBilibili().isEnabled(),
                        appProperties.getBilibili().getMaxDurationMinutes(),
                        isVoteSkipEnabled.get(),
                        voteSkipThreshold.get(),
                        voteSkipWaitTime.get(),
                        neteaseMusicApiService.isCookieConfigured(),
                        new PlayerState.AppConfigSummary.PrivateDjConfigSummary(
                                appProperties.getPrivateDj().getMode(),
                                appProperties.getPrivateDj().isFillBlankEnabled(),
                                appProperties.getPrivateDj().isJoinQueueEnabled(),
                                appProperties.getPrivateDj().isCustodyEnabled()
                        )
                ),
                playbackIdSnapshot,
                seekLockedSnapshot,
                seekRevisionSnapshot,
                canPreviousSnapshot,
                voteDirection,
                previousVoteCount
        );
    }

    /** 方向票数独立；方向字段只反映当前活动方向且在线票数 > 0。 */
    private String resolveNavigationVoteDirection(int nextVotes, int prevVotes) {
        String direction = navigationVoteDirection.get();
        if ("PREVIOUS".equals(direction) && prevVotes > 0) return "PREVIOUS";
        if ("NEXT".equals(direction) && nextVotes > 0) return "NEXT";
        return null;
    }

    private int calculateEligibleUsers(Set<String> onlineTokens) {
        return calculateEligibleUsers(onlineTokens, currentEnqueuerId.get());
    }

    /** enqueuerToken 由调用方传入：getCurrentPlayerState 使用与 nowPlaying 同一快照的 enqueuer。 */
    private int calculateEligibleUsers(Set<String> onlineTokens, String enqueuerToken) {
        // 必须是在线、活跃、非游客、且不是点歌者
        return (int) userService.getOnlineUserSummaries().stream()
                .filter(u -> !u.isGuest())
                .filter(u -> onlineTokens.contains(u.token()))
                .filter(u -> !u.token().equals(enqueuerToken))
                .count();
    }

    public void toggleFairShuffle(String sessionId) {
        if (isRateLimited(sessionId)) return;
        boolean current;
        boolean newState;
        do {
            current = isFairShuffle.get();
            newState = !current;
        } while (!isFairShuffle.compareAndSet(current, newState));

        log.info("Fair shuffle mode set to {} by {}", newState, getUserName(sessionId));
        broadcastFullPlayerState();
        broadcastQueueUpdate(); // 可能会影响前端展示
    }

    public void toggleAllowOfflineShuffle(String sessionId) {
        if (isRateLimited(sessionId)) return;
        boolean current;
        boolean newState;
        do {
            current = allowOfflineShuffle.get();
            newState = !current;
        } while (!allowOfflineShuffle.compareAndSet(current, newState));

        log.info("Allow offline shuffle set to {} by {}", newState, getUserName(sessionId));
        broadcastFullPlayerState();
    }

    public int clearOfflineSongs() {
        Set<String> onlineTokens = userService.getRecentlyActiveUserTokens();
        List<MusicQueueItem> snapshot = queueManager.getQueueSnapshot();
        int removedCount = 0;
        for (MusicQueueItem item : snapshot) {
            if (!onlineTokens.contains(item.enqueuedBy().token())) {
                queueManager.remove(item.queueId());
                removedCount++;
            }
        }
        log.info("Cleared {} songs from offline users.", removedCount);
        broadcastQueueUpdate();
        eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.WARN, PlayerAction.SYSTEM_MESSAGE, "SYSTEM", "管理员已清理 " + removedCount + " 首离线成员的点播歌曲"));
        return removedCount;
    }

    public void setLock(String type, boolean locked) {
        AtomicBoolean targetLock;
        String desc;
        switch (type.toUpperCase()) {
            case "PAUSE" -> { targetLock = isPauseLocked; desc = "暂停"; }
            case "SKIP" -> { targetLock = isSkipLocked; desc = "切歌"; }
            case "SHUFFLE" -> { targetLock = isPlayModeLocked; desc = "播放模式"; }
            case "SEEK" -> { targetLock = isSeekLocked; desc = "进度调整"; }
            default -> throw new IllegalArgumentException("Unknown lock type");
        }

        boolean old = targetLock.getAndSet(locked);
        if ("SKIP".equalsIgnoreCase(type) && locked) {
            // 锁定切歌时清掉已收到的上一首票：锁定后不允许借 SYSTEM 阈值执行
            previousVotes.clear();
            if ("PREVIOUS".equals(navigationVoteDirection.get())) {
                navigationVoteDirection.set(null);
            }
        }
        if (old != locked) {
            log.info("{} lock set to: {}", desc, locked);
            broadcastFullPlayerState();
            eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.WARN, PlayerAction.SYSTEM_MESSAGE, "SYSTEM",
                    locked ? "管理员锁定了" + desc : "管理员解锁了" + desc));
        }
    }

    public void setAllLocks(boolean locked) {
        isPauseLocked.set(locked);
        isSkipLocked.set(locked);
        isPlayModeLocked.set(locked);
        isSeekLocked.set(locked);
        if (locked) {
            previousVotes.clear();
            if ("PREVIOUS".equals(navigationVoteDirection.get())) {
                navigationVoteDirection.set(null);
            }
        }
        broadcastFullPlayerState();
        eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.WARN, PlayerAction.SYSTEM_MESSAGE, "SYSTEM",
                locked ? "管理员锁定了所有控制" : "管理员解锁了所有控制"));
    }

    // ==================== 进度调整（seek） ====================

    /**
     * 普通成员入口（STOMP /app/control/seek）：服务端自行解析会话身份，
     * 绝不信任客户端 payload 中任何"我是管理员"的声明。
     * 游客禁止；正式成员仅在 seek 锁已解锁时允许。
     */
    public SeekResult requestSeek(String sessionId, SeekRequest request) {
        Optional<User> userOpt = userService.getUser(sessionId);
        if (userOpt.isEmpty()) {
            return SeekResult.fail("SEEK_UNAUTHORIZED", "未识别的会话，无法调整播放进度");
        }
        if (userOpt.get().isGuest()) {
            return SeekResult.fail("SEEK_GUEST_FORBIDDEN", "游客不能调整播放进度");
        }
        return applySeek(request != null ? request.playbackId() : null,
                request != null ? request.positionMs() : null, false);
    }

    /**
     * 管理员入口（POST /api/admin/player/action action=SEEK，密码已在 Controller 校验）。
     * 与成员入口共用同一套校验/锚点/广播逻辑，仅跳过 seek 锁检查。
     */
    public SeekResult adminSeek(String playbackId, Long positionMs) {
        return applySeek(playbackId, positionMs, true);
    }

    private SeekResult applySeek(String requestedPlaybackId, Long positionMs, boolean admin) {
        if (requestedPlaybackId == null || requestedPlaybackId.isBlank()) {
            return SeekResult.fail("SEEK_INVALID_REQUEST", "缺少播放标识");
        }
        if (positionMs == null) {
            return SeekResult.fail("SEEK_INVALID_POSITION", "缺少目标播放位置");
        }

        long target;
        // 校验 + 写锚点必须在同一把锁内完成：期间不能插入异步换歌
        synchronized (playbackLock) {
            PlayableMusic music = currentMusic.get();
            if (music == null) {
                return SeekResult.fail("SEEK_NO_TRACK", "当前没有正在播放的歌曲");
            }
            if (!requestedPlaybackId.equals(playbackId.get())) {
                return SeekResult.fail("SEEK_STALE_PLAYBACK", "播放已切换，请稍后重试");
            }
            if (!admin && isSeekLocked.get()) {
                return SeekResult.fail("SEEK_LOCKED", "管理员已锁定进度调整");
            }
            if (isLoading.get()) {
                return SeekResult.fail("SEEK_NOT_READY", "歌曲正在加载，暂时无法调整进度");
            }
            long duration = music.duration();
            if (duration <= 0) {
                return SeekResult.fail("SEEK_NOT_READY", "当前歌曲时长无效，无法调整进度");
            }
            if (positionMs < 0 || positionMs > duration) {
                return SeekResult.fail("SEEK_INVALID_POSITION", "播放位置超出有效范围");
            }

            target = positionMs;
            // 只移动锚点，不改变 isPaused（暂停中 seek 后仍保持暂停）
            positionAnchor.set(target);
            timestampAnchor.set(System.currentTimeMillis());
            // 只有真正成功的 seek 才推进版本号（在锁内与锚点一起提交）
            seekRevision.incrementAndGet();
        }

        log.info("Seek to {} ms ({})", target, admin ? "ADMIN" : "MEMBER");
        // 立即广播新锚点；失败路径不广播，避免把个人失败当成全房状态
        broadcastFullPlayerState();
        return SeekResult.ok("已调整播放进度");
    }

    /** 封面代理用：当前正在播放的曲目快照（不构建完整 PlayerState）。 */
    public PlayableMusic getCurrentMusicSnapshot() {
        return currentMusic.get();
    }

    /** 捕获当前播放相关运行时设置（持久化用）。只读 Atomic 字段——它们是 updateConfig 的运行时真相。 */
    public SettingsSnapshot.PlayerSettings getPlayerSettings() {
        return new SettingsSnapshot.PlayerSettings(
                playMode.get().name(),
                isFairShuffle.get(),
                allowOfflineShuffle.get(),
                isVoteSkipEnabled.get(),
                voteSkipThreshold.get(),
                voteSkipWaitTime.get(),
                isPauseLocked.get(),
                isSkipLocked.get(),
                isPlayModeLocked.get(),
                isSeekLocked.get());
    }

    /** 回填持久化的播放设置。逐字段判空；playMode 恢复时同步 isShuffle 保持派生一致。 */
    public void applyPlayerSettings(SettingsSnapshot.PlayerSettings s) {
        if (s == null) return;
        if (s.playMode() != null) {
            try {
                PlayMode mode = PlayMode.valueOf(s.playMode());
                playMode.set(mode);
                isShuffle.set(mode == PlayMode.SHUFFLE);
            } catch (IllegalArgumentException e) {
                log.warn("Ignored invalid persisted playMode: {}", s.playMode());
            }
        }
        if (s.fairShuffle() != null) isFairShuffle.set(s.fairShuffle());
        if (s.allowOfflineShuffle() != null) allowOfflineShuffle.set(s.allowOfflineShuffle());
        if (s.voteSkipEnabled() != null) isVoteSkipEnabled.set(s.voteSkipEnabled());
        if (s.voteSkipThreshold() != null) voteSkipThreshold.set(s.voteSkipThreshold());
        if (s.voteSkipWaitTime() != null) voteSkipWaitTime.set(s.voteSkipWaitTime());
        if (s.pauseLocked() != null) isPauseLocked.set(s.pauseLocked());
        if (s.skipLocked() != null) isSkipLocked.set(s.skipLocked());
        if (s.playModeLocked() != null) isPlayModeLocked.set(s.playModeLocked());
        // 旧数据没有 seekLocked（null）→ 保持运行时默认 true，不覆盖用户记录
        if (s.seekLocked() != null) isSeekLocked.set(s.seekLocked());
    }

    public void enqueue(EnqueueRequest request, String sessionId) {
        Optional<User> userOpt = userService.getUser(sessionId);
        if (userOpt.isEmpty()) return;
        User enqueuer = userOpt.get();

        // Check platform enabled
        if ("netease".equalsIgnoreCase(request.platform()) && !appProperties.getNetease().isEnabled()) {
            eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.ERROR, PlayerAction.SYSTEM_MESSAGE, enqueuer.getToken(), "添加失败: 网易云音乐源已被禁用"));
            return;
        }
        if ("bilibili".equalsIgnoreCase(request.platform()) && !appProperties.getBilibili().isEnabled()) {
            eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.ERROR, PlayerAction.SYSTEM_MESSAGE, enqueuer.getToken(), "添加失败: Bilibili 源已被禁用"));
            return;
        }

        // Check user song limit
        long userSongCount = queueManager.getQueueSnapshot().stream()
                .filter(item -> item.enqueuedBy().token().equals(enqueuer.getToken()))
                .count();

        if (userSongCount >= appProperties.getQueue().getMaxUserSongs()) {
            eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.ERROR, PlayerAction.SYSTEM_MESSAGE, enqueuer.getToken(), "添加失败: 您的点歌数量已达上限 (" + appProperties.getQueue().getMaxUserSongs() + "首)"));
            return;
        }

        IMusicApiService service = getApiService(request.platform());
        boolean bilibili = "bilibili".equalsIgnoreCase(request.platform());
        requirePlayable(Mono.defer(() -> bilibili ? service.getMusicForQueue(request.musicId()) : service.getPlayableMusic(request.musicId())))
                .subscribe(playableMusic -> {
                            Music music = new Music(playableMusic.id(), playableMusic.name(), playableMusic.artists(), playableMusic.duration(), playableMusic.platform(), playableMusic.coverUrl());

                            QueueItemStatus initialStatus = bilibili ? QueueItemStatus.PENDING : QueueItemStatus.READY;

                            MusicQueueItem newItem = queueManager.add(music, new UserSummary(enqueuer.getToken(), enqueuer.getSessionId(), enqueuer.getName(), enqueuer.isGuest()), initialStatus);

                            if (newItem != null) {
                                if (bilibili) service.prefetchMusic(music.id());
                                log.info("{} enqueued: {}", enqueuer.getName(), music.name());
                                broadcastQueueUpdate();
                                eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.SUCCESS, PlayerAction.ADD, enqueuer.getToken(), music.name()));
                            }
                        },
                        error -> {
                            log.warn("Enqueue failed for musicId {}: {}", request.musicId(), error.getClass().getSimpleName());
                            String msg = bilibili ? BilibiliLoadFailure.classify(error).explanation() : error.getMessage();
                            eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.ERROR, PlayerAction.SYSTEM_MESSAGE, enqueuer.getToken(), "添加失败: " + msg));
                        });
    }

    // 点赞逻辑
    public void likeSong(String sessionId, Long clientPositionMs) {
        PlayableMusic music = currentMusic.get();
        if (music == null) return;

        String token = getUserToken(sessionId);

        // 1. 检查去重 (单人单曲一次)
        if (currentLikedUserIds.contains(token)) return;

        // 2. 更新数据
        currentLikedUserIds.add(token);

        // 3. 打点位置：优先用客户端上报的音频位置（用户实际听到的时刻），
        //    否则回退到服务器推算进度。服务器时钟在 applyNewSong 时就开始走、
        //    音频要等缓冲/转码后才起播，直接用服务器进度会让打点超前于听感位置。
        long progress;
        if (clientPositionMs != null) {
            long duration = music.duration();
            progress = duration > 0
                    ? Math.max(0, Math.min(duration, clientPositionMs))
                    : Math.max(0, clientPositionMs);
        } else {
            progress = calculateCurrentPosition();
        }
        currentLikeMarkers.add(progress);

        log.info("Like received from {}", getUserName(sessionId));

        // 3. 广播
        // 广播事件用于触发特效
        eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.SUCCESS, PlayerAction.LIKE, token, music.name()));
        // 广播状态更新进度条打点和用户列表
        broadcastFullPlayerState();
    }

    public void enqueuePlaylist(EnqueuePlaylistRequest request, String sessionId) {
        Optional<User> userOpt = userService.getUser(sessionId);
        if (userOpt.isEmpty()) return;
        User enqueuer = userOpt.get();

        // Check platform enabled
        if ("netease".equalsIgnoreCase(request.platform()) && !appProperties.getNetease().isEnabled()) {
            eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.ERROR, PlayerAction.SYSTEM_MESSAGE, enqueuer.getToken(), "导入失败: 网易云音乐源已被禁用"));
            return;
        }
        if ("bilibili".equalsIgnoreCase(request.platform()) && !appProperties.getBilibili().isEnabled()) {
            eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.ERROR, PlayerAction.SYSTEM_MESSAGE, enqueuer.getToken(), "导入失败: Bilibili 源已被禁用"));
            return;
        }

        // Check user song limit
        long currentCount = queueManager.getQueueSnapshot().stream()
                .filter(item -> item.enqueuedBy().token().equals(enqueuer.getToken()))
                .count();
        int maxUserSongs = appProperties.getQueue().getMaxUserSongs();

        if (currentCount >= maxUserSongs) {
            eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.ERROR, PlayerAction.SYSTEM_MESSAGE, enqueuer.getToken(), "导入失败: 您的点歌数量已达上限"));
            return;
        }

        // Calculate remaining quota
        int remainingQuota = (int) (maxUserSongs - currentCount);
        int importLimit = Math.min(appProperties.getPlayer().getMaxPlaylistImportSize(), remainingQuota);

        IMusicApiService service = getApiService(request.platform());
        if (importLimit <= 0) {
            eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.ERROR,
                    PlayerAction.SYSTEM_MESSAGE, enqueuer.getToken(), "导入失败：本次可导入曲目上限为 0"));
            return;
        }

        Mono.defer(() -> service.getPlaylistImportTracks(request.playlistId(), importLimit))
                .timeout(Duration.ofSeconds(15))
                .switchIfEmpty(Mono.error(new ApiRequestException("歌单接口没有返回数据")))
                .subscribe(musics -> {
                    int count = 0;
                    boolean bilibili = "bilibili".equals(request.platform());
                    QueueItemStatus initialStatus = bilibili ? QueueItemStatus.PENDING : QueueItemStatus.READY;
                    UserSummary summary = new UserSummary(enqueuer.getToken(), enqueuer.getSessionId(), enqueuer.getName(), enqueuer.isGuest());
                    for (Music music : musics) {
                        if (count >= importLimit) break;
                        if ("INVALID_SKIP".equals(music.id())) continue;
                        MusicQueueItem item = queueManager.add(music, summary, initialStatus);
                        if (item == null) continue;
                        if (bilibili) {
                            try {
                                service.prefetchMusic(music.id());
                            } catch (RuntimeException ex) {
                                queueManager.remove(item.queueId());
                                log.warn("Playlist track prefetch could not start: {}", ex.getClass().getSimpleName());
                                continue;
                            }
                        }
                        count++;
                    }

                    if (count == 0) {
                        eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.WARN,
                                PlayerAction.SYSTEM_MESSAGE, enqueuer.getToken(), "未导入歌曲，请检查歌单内容、重复曲目或队列额度"));
                        return;
                    }
                    log.info("{} enqueued {} songs from playlist", enqueuer.getName(), count);
                    broadcastQueueUpdate();
                    eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.SUCCESS, PlayerAction.IMPORT_PLAYLIST, enqueuer.getToken(), String.valueOf(count)));
                }, error -> {
                    log.warn("Playlist import failed for {}: {}", request.platform(), error.getClass().getSimpleName());
                    String message = error instanceof TimeoutException ? "获取歌单超时，请稍后重试" : "无法获取歌单，请稍后重试";
                    eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.ERROR,
                            PlayerAction.SYSTEM_MESSAGE, enqueuer.getToken(), "导入失败：" + message));
                });
    }

    public synchronized void topSong(String queueId, String sessionId) {
        // 先调用 top 执行置顶操作
        TopResult result = queueManager.top(queueId, playMode.get());
        
        if (result != TopResult.NONE) {
            log.info("Song topped ({}) request by {}", result, getUserName(sessionId));
            broadcastQueueUpdate();

            // 只有全局置顶才发送系统消息广播
            if (result == TopResult.GLOBAL) {
                String songName = queueManager.getItem(queueId)
                        .map(item -> item.music().name())
                        .orElse("未知歌曲");
                eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.INFO, PlayerAction.TOP, getUserToken(sessionId), songName));
            }
            
            if (currentMusic.get() == null) {
                playNextInQueue();
            }
        }
    }

    public void removeSongFromQueue(String queueId, String sessionId) {
        Optional<MusicQueueItem> removedItem = queueManager.remove(queueId);
        if (removedItem.isPresent()) {
            log.info("Removed song from queue by {}", getUserName(sessionId));
            broadcastQueueUpdate();
            eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.INFO, PlayerAction.REMOVE, getUserToken(sessionId), removedItem.get().music().name()));
        }
    }

    // ==================== 上一首 ====================

    /**
     * 上一首入口（WS /app/control/previous、Admin PREVIOUS）。
     * 游客拒绝；沿用 skip 锁与全局限流；私人FM/DJ 运行时禁用。
     * 投票模式下 skip 锁必须在收票前校验，锁定时不收集任何票，也不借 SYSTEM 绕过。
     */
    public void previous(String sessionId) {
        if (isRateLimited(sessionId)) return;
        if (isAutoDjModeActive()) return;

        if ("SYSTEM".equals(sessionId)) {
            executePrevious();
            return;
        }

        Optional<User> userOpt = userService.getUser(sessionId);
        if (userOpt.isEmpty() || userOpt.get().isGuest()) return;

        // 关键：锁定时在收票前直接拒绝，绝不能先收票、再在阈值达成后用 SYSTEM 绕过
        if (isSkipLocked.get()) return;

        if (!isVoteSkipEnabled.get()) {
            executePrevious();
            return;
        }
        handleVotePrevious(sessionId, userOpt.get());
    }

    private void handleVotePrevious(String sessionId, User user) {
        if (isSkipLocked.get()) return; // 防御：收票前再次确认
        if (currentMusic.get() == null) return;
        if (previousTargetIndexLocked() < 0) return;

        String token = user.getToken();
        String enqueuerToken = currentEnqueuerId.get();

        // 与 next 一致：点歌者切自己的歌视为强制操作，不走投票且不受 15 秒限制
        if (token.equals(enqueuerToken)) {
            log.info("Enqueuer {} forced previous.", user.getName());
            executePrevious();
            return;
        }

        long currentPos = calculateCurrentPosition();
        if (currentPos < voteSkipWaitTime.get() * 1000L) {
            return;
        }

        toggleNavigationVote("PREVIOUS", token);
        checkVotePreviousThreshold();
        broadcastFullPlayerState();
    }

    private void checkVotePreviousThreshold() {
        if (!isVoteSkipEnabled.get()) return;
        // 锁定后即使已有票也不得借 SYSTEM 执行
        if (isSkipLocked.get()) return;
        if (!"PREVIOUS".equals(navigationVoteDirection.get())) return;

        Set<String> onlineTokens = userService.getRecentlyActiveUserTokens();
        int previousVoteCount = (int) previousVotes.stream().filter(onlineTokens::contains).count();
        int eligibleCount = calculateEligibleUsers(onlineTokens);

        if (eligibleCount > 0 && (double) previousVoteCount / eligibleCount >= voteSkipThreshold.get()) {
            String msg = String.format("投票上一首通过！(%d/%d 票)，正在返回上一首。", previousVoteCount, eligibleCount);
            eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.INFO, PlayerAction.SYSTEM_MESSAGE, "SYSTEM", msg));
            skipVotes.clear();
            previousVotes.clear();
            navigationVoteDirection.set(null);
            executePrevious();
        }
    }

    /** 单一活动方向：切换方向时清空另一方向，保证上/下一首票永不混算。 */
    private void toggleNavigationVote(String direction, String token) {
        if (!direction.equals(navigationVoteDirection.get())) {
            skipVotes.clear();
            previousVotes.clear();
            navigationVoteDirection.set(direction);
        }
        Set<String> target = "PREVIOUS".equals(direction) ? previousVotes : skipVotes;
        if (!target.add(token)) {
            target.remove(token);
        }
        if (target.isEmpty()) {
            navigationVoteDirection.set(null);
        }
    }

    /**
     * 直接回到真实前一首（从 0 播放）。只有异步解析成功并真正应用后才提交游标；
     * 失败/过期结果不会覆盖当前播放或新的导航状态。
     */
    private void executePrevious() {
        NavigationEntry entry;
        synchronized (playbackLock) {
            int targetIndex = previousTargetIndexLocked();
            if (targetIndex < 0) return;
            entry = navigationHistory.get(targetIndex);
        }
        startNavigationPlayback(entry, false);
    }

    /** 自然结束/手动下一首：先走前进时间线，走完再回到原队列。 */
    private void playNextAfterCurrent() {
        if (tryPlayForwardNavigation()) return;
        playNextInQueue();
    }

    private boolean tryPlayForwardNavigation() {
        NavigationEntry entry;
        synchronized (playbackLock) {
            if (isAutoDjModeActive()) return false;
            if (navigationCursor < 0 || navigationCursor >= navigationHistory.size() - 1) return false;
            entry = navigationHistory.get(navigationCursor + 1);
        }
        startNavigationPlayback(entry, true);
        return true;
    }

    /**
     * 异步解析并播放导航条目。
     * @param fallbackToQueueOnError 前进时间线失败时是否清空当前曲并回落到原队列
     */
    private void startNavigationPlayback(NavigationEntry entry, boolean fallbackToQueueOnError) {
        long version;
        // 导航发起的版本推进也必须在 playbackLock 内，才能与 apply 的版本校验互斥
        synchronized (playbackLock) {
            version = playHeadVersion.incrementAndGet();
            isLoading.set(true);
        }
        broadcastFullPlayerState();

        Mono<PlayableMusic> playableMono;
        try {
            playableMono = resolveNavigationPlayable(entry);
        } catch (Exception e) {
            handleNavigationError(version, entry, fallbackToQueueOnError, e);
            return;
        }

        requirePlayable(playableMono).subscribe(
                playable -> {
                    MusicQueueItem item = new MusicQueueItem(
                            UUID.randomUUID().toString(),
                            entry.music(),
                            new UserSummary(entry.enqueuerToken(), entry.enqueuerToken(), entry.enqueuerName(), false),
                            QueueItemStatus.READY);
                    // 版本校验 + 状态应用 + 游标提交在 applyNewSong 的同一把锁内完成
                    if (!applyNewSong(playable, item, entry, version)) {
                        // 过期结果或目标已被截断：只有版本仍属于本次导航时才清理 loading
                        if (clearLoadingIfCurrent(version)) {
                            broadcastFullPlayerState();
                        }
                    }
                },
                error -> handleNavigationError(version, entry, fallbackToQueueOnError, error));
    }

    /** 仅当 playHeadVersion 仍等于本次导航版本时才清 loading，避免旧错误清掉新操作的 loading。 */
    private boolean clearLoadingIfCurrent(long version) {
        synchronized (playbackLock) {
            if (playHeadVersion.get() != version) return false;
            isLoading.set(false);
            return true;
        }
    }

    private Mono<PlayableMusic> resolveNavigationPlayable(NavigationEntry entry) {
        Music music = entry.music();
        if (entry.fmDj() && "netease".equalsIgnoreCase(music.platform())) {
            // FM/DJ 歌曲原先是 eapi 直链，回放时优先沿用同一条解析路径，失败再回退普通点播
            return neteaseMusicApiService.getFmDjSongUrl(music.id())
                    .map(url -> new PlayableMusic(music.id(), music.name(), music.artists(),
                            music.duration(), music.platform(), url, music.coverUrl(), false))
                    .onErrorResume(e -> getApiService(music.platform()).getPlayableMusic(music.id()));
        }
        return getApiService(music.platform()).getPlayableMusic(music.id());
    }

    private void handleNavigationError(long version, NavigationEntry entry,
                                       boolean fallbackToQueueOnError, Throwable error) {
        long fallbackVersion = -1;
        synchronized (playbackLock) {
            // 旧错误绝不能清掉新导航/skip 刚设置的 loading 或状态
            if (playHeadVersion.get() != version) return;
            isLoading.set(false);
            if (fallbackToQueueOnError) {
                // 前进时间线失败：同一把锁内作废旧版本并清空旧曲，随后锁外回落原队列
                fallbackVersion = playHeadVersion.incrementAndGet();
                currentMusic.set(null);
                positionAnchor.set(0);
                playbackId.set("");
            }
        }

        log.error("Navigation playback failed for {}: {}", entry.music().name(), error.getMessage());

        if (fallbackToQueueOnError) {
            broadcastFullPlayerState();
            // 若期间已有新导航/skip 开始，放弃回落，避免旧错误覆盖新状态
            if (playHeadVersion.get() == fallbackVersion) {
                playNextInQueue();
            }
        } else {
            // 上一首失败：保留当前播放，不提交游标
            broadcastFullPlayerState();
            if (currentMusic.get() == null) {
                playNextInQueue();
            }
        }
    }

    public void skipToNext(String sessionId) {
        if (isRateLimited(sessionId)) return;
        
        // 管理员通过控制面板切歌 (SYSTEM) 或未开启投票模式，直接切歌
        if ("SYSTEM".equals(sessionId) || !isVoteSkipEnabled.get()) {
            executeSkip(sessionId);
            return;
        }

        // 投票模式逻辑
        handleVoteSkip(sessionId);
    }

    private void handleVoteSkip(String sessionId) {
        if (currentMusic.get() == null) return;
        
        Optional<User> userOpt = userService.getUser(sessionId);
        if (userOpt.isEmpty() || userOpt.get().isGuest()) return;
        
        String token = userOpt.get().getToken();
        String enqueuerToken = currentEnqueuerId.get();

        // 特殊逻辑：点歌者切自己的歌，视为强制切歌，不走投票逻辑，且不设 15 秒限制
        if (token.equals(enqueuerToken)) {
            log.info("Enqueuer {} skipped their own song.", userOpt.get().getName());
            executeSkip(sessionId);
            return;
        }

        // 1. 检查播放时长 (15秒限制，仅针对投票者)
        long currentPos = calculateCurrentPosition();
        if (currentPos < voteSkipWaitTime.get() * 1000L) {
            return;
        }

        // 2. 切换投票状态 (Toggle)；方向切换时清空另一方向，票数永不混算
        toggleNavigationVote("NEXT", token);

        // 3. 判定是否达成条件
        checkVoteSkipThreshold();
        
        // 4. 广播状态更新 (用于前端角标)
        broadcastFullPlayerState();
    }

    private void checkVoteSkipThreshold() {
        Set<String> onlineTokens = userService.getRecentlyActiveUserTokens();
        int currentVoteCount = (int) skipVotes.stream().filter(onlineTokens::contains).count();
        int eligibleCount = calculateEligibleUsers(onlineTokens);

        if (eligibleCount > 0 && (double) currentVoteCount / eligibleCount >= voteSkipThreshold.get()) {
            String msg = String.format("投票切歌通过！(%d/%d 票)，正在进入下一首。", currentVoteCount, eligibleCount);
            eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.INFO, PlayerAction.SYSTEM_MESSAGE, "SYSTEM", msg));
            executeSkip("SYSTEM");
        }
    }

    private void executeSkip(String sessionId) {
        if (isSkipLocked.get() && !"SYSTEM".equals(sessionId)) {
            eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.ERROR, PlayerAction.SYSTEM_MESSAGE, getUserToken(sessionId), "切歌功能已被锁定"));
            return;
        }

        // 用户回退过：先沿前进时间线回到之前的歌曲，走完再继续原队列
        if (tryPlayForwardNavigation()) {
            if (!"SYSTEM".equals(sessionId)) {
                eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.INFO, PlayerAction.SKIP, getUserToken(sessionId), null));
            }
            return;
        }

        // 切歌时在同一把锁内自增版本并立即作废旧 playbackId：
        // 既拒绝切歌窗口内的 seek，也保证与导航 apply 的版本校验互斥。
        synchronized (playbackLock) {
            playHeadVersion.incrementAndGet();
            currentMusic.set(null);
            positionAnchor.set(0);
            playbackId.set("");
            isLoading.set(false);
        }

        if (!"SYSTEM".equals(sessionId)) {
            eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.INFO, PlayerAction.SKIP, getUserToken(sessionId), null));
        }
        playNextInQueue();
    }

    public void updateConfig(AdminConfigUpdateRequest request) {
        StringBuilder logMsg = new StringBuilder("System configuration updated: ");
        
        if (request.maxSize() != null) {
            appProperties.getQueue().setMaxSize(request.maxSize());
            logMsg.append("MaxQueueSize=").append(request.maxSize()).append(" ");
        }
        if (request.historySize() != null) {
            appProperties.getQueue().setHistorySize(request.historySize());
            logMsg.append("HistorySize=").append(request.historySize()).append(" ");
        }
        if (request.maxUserSongs() != null) {
            appProperties.getQueue().setMaxUserSongs(request.maxUserSongs());
            logMsg.append("MaxUserSongs=").append(request.maxUserSongs()).append(" ");
        }
        if (request.maxPlaylistImportSize() != null) {
            appProperties.getPlayer().setMaxPlaylistImportSize(request.maxPlaylistImportSize());
            logMsg.append("MaxPlaylistImportSize=").append(request.maxPlaylistImportSize()).append(" ");
        }
        if (request.maxChatHistorySize() != null) {
            appProperties.getChat().setMaxHistorySize(request.maxChatHistorySize());
            logMsg.append("MaxChatHistorySize=").append(request.maxChatHistorySize()).append(" ");
        }
        if (request.minChatIntervalMs() != null) {
            appProperties.getChat().setMinIntervalMs(request.minChatIntervalMs());
            logMsg.append("MinChatInterval=").append(request.minChatIntervalMs()).append("ms ");
        }
        if (request.maxChatMessageLength() != null) {
            appProperties.getChat().setMaxMessageLength(request.maxChatMessageLength());
            logMsg.append("MaxChatMessageLength=").append(request.maxChatMessageLength()).append(" ");
        }
        if (request.neteaseEnabled() != null) {
            appProperties.getNetease().setEnabled(request.neteaseEnabled());
            logMsg.append("NeteaseEnabled=").append(request.neteaseEnabled()).append(" ");
        }
        if (request.bilibiliEnabled() != null) {
            appProperties.getBilibili().setEnabled(request.bilibiliEnabled());
            logMsg.append("BilibiliEnabled=").append(request.bilibiliEnabled()).append(" ");
        }
        if (request.bilibiliMaxDurationMinutes() != null) {
            appProperties.getBilibili().setMaxDurationMinutes(request.bilibiliMaxDurationMinutes());
            logMsg.append("BilibiliMaxDurationMinutes=").append(request.bilibiliMaxDurationMinutes()).append(" ");
        }

        if (request.voteSkipEnabled() != null) {
            isVoteSkipEnabled.set(request.voteSkipEnabled());
            logMsg.append("VoteSkipEnabled=").append(request.voteSkipEnabled()).append(" ");
        }
        if (request.voteSkipThreshold() != null) {
            voteSkipThreshold.set(request.voteSkipThreshold());
            logMsg.append("VoteSkipThreshold=").append(request.voteSkipThreshold()).append(" ");
        }
        if (request.voteSkipWaitTime() != null) {
            voteSkipWaitTime.set(request.voteSkipWaitTime());
            logMsg.append("VoteSkipWaitTime=").append(request.voteSkipWaitTime()).append("s ");
        }

        log.info(logMsg.toString().trim());
        
        // 关键增强：如果更新了投票相关配置，立即触发一次阈值检查（两个方向各自独立）
        if (isVoteSkipEnabled.get() && currentMusic.get() != null) {
            checkVoteSkipThreshold();
            checkVotePreviousThreshold();
        }

        broadcastFullPlayerState();
    }

    public void togglePause(String sessionId) {
        if (currentMusic.get() == null) {
            if (!queueManager.getQueueSnapshot().isEmpty()) {
                playNextInQueue();
            }
            return;
        }
        if (isRateLimited(sessionId)) return;

        // 锁定检查：如果是系统操作，放行。如果是用户操作，检查锁。
        // 规则：如果不控制播放权限（允许从暂停->播放），则只有当当前是播放状态(即试图暂停)且锁定时才拦截。
        if (!"SYSTEM".equals(sessionId)) {
            if (isPauseLocked.get() && !isPaused.get()) {
                // eventPublisher.publishEvent(...);
                return;
            }
        }

        // 核心：在切换状态的一瞬间，更新 Anchor。
        // 与 seek/换歌共用 playbackLock，避免 pause 计算的旧进度覆盖 seek 刚写入的新锚点。
        boolean newState;
        synchronized (playbackLock) {
            // 1. 先计算出当前的进度
            long currentPos = calculateCurrentPosition();

            // 2. 更新状态
            newState = !isPaused.get();
            isPaused.set(newState);

            // 3. 重置锚点：无论是暂停还是播放，当前进度都变成新的基准进度
            positionAnchor.set(currentPos);
            timestampAnchor.set(System.currentTimeMillis());
        }

        log.info("Player {} by {}", newState ? "PAUSED" : "RESUMED", getUserName(sessionId));
        broadcastFullPlayerState();
        eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.INFO, newState ? PlayerAction.PAUSE : PlayerAction.PLAY, getUserToken(sessionId), null));
    }

    public void cyclePlayMode(String sessionId) {
        if (isRateLimited(sessionId)) return;
        if (isPlayModeLocked.get() && !"SYSTEM".equals(sessionId)) return;

        PlayMode current;
        PlayMode next;
        do {
            current = playMode.get();
            next = switch (current) {
                case SEQUENTIAL -> PlayMode.SHUFFLE;
                case SHUFFLE -> PlayMode.REPEAT_ONE;
                case REPEAT_ONE -> PlayMode.SEQUENTIAL;
            };
        } while (!playMode.compareAndSet(current, next));

        // 同步 isShuffle 以保持向后兼容
        isShuffle.set(next == PlayMode.SHUFFLE);

        log.info("Play mode cycled to {} by {}", next, getUserName(sessionId));
        broadcastFullPlayerState();

        // 统一格式的通知：MessageFormatter 格式化为 "XXX 切换到了[模式]"
        String modeName = switch (next) {
            case SEQUENTIAL -> "顺序播放";
            case SHUFFLE -> "随机播放";
            case REPEAT_ONE -> "单曲循环";
        };
        eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.INFO,
                PlayerAction.MODE_CHANGE, getUserToken(sessionId), modeName));
    }

    public void resetSystem() {
        log.warn("!!!SYSTEM RESET INITIATED!!!");
        // 使所有 pending 的异步播放/导航结果失效，并原子清空播放/导航/投票状态
        synchronized (playbackLock) {
            playHeadVersion.incrementAndGet();
            currentMusic.set(null);
            positionAnchor.set(0);
            playbackId.set("");
            isLoading.set(false);
            timestampAnchor.set(0);
            isPaused.set(false);
            navigationHistory.clear();
            navigationCursor = -1;
            skipVotes.clear();
            previousVotes.clear();
            navigationVoteDirection.set(null);
        }

        queueManager.clearAll();
        isShuffle.set(false);
        playMode.set(PlayMode.SEQUENTIAL);
        isLoading.set(false);

        broadcastFullPlayerState();
        broadcastQueueUpdate();
        log.warn("System reset complete.");
        eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.WARN, PlayerAction.RESET, "SYSTEM", null));
    }

    public void clearQueue() {
        queueManager.clearPendingQueue();
        log.info("Queue cleared by Admin.");
        // 广播队列更新
        broadcastQueueUpdate();
        // 发送全员通知
        eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.WARN, PlayerAction.SYSTEM_MESSAGE, "SYSTEM", "管理员已清空播放列表"));
    }

    @EventListener
    public void handleDownloadEvent(DownloadStatusEvent event) {
        String id = event.getMusicId();
        MusicQueueItem queued = queueManager.getQueueSnapshot().stream()
                .filter(item -> "bilibili".equals(item.music().platform()) && item.music().id().equals(id))
                .findFirst().orElse(null);
        QueueLoad preparing = queueLoad;
        MusicQueueItem affected = queued;
        if (affected == null && preparing != null && isLoading.get() && preparing.version() == playHeadVersion.get()
                && "bilibili".equals(preparing.item().music().platform()) && preparing.item().music().id().equals(id)) {
            affected = preparing.item();
        }
        if (affected != null) {
            var entry = localCacheService.getCacheEntry(id);
            if (entry != null && entry.claimFailureNotice()) {
                String outcome = entry.getRetryCount() > 0 ? "自动重试后仍加载失败：" : "加载失败：";
                publishLoadNotice("《" + affected.music().name() + "》" + outcome + entry.getFailureReason().explanation());
            }
        }
        if (queued != null) {
            broadcastQueueUpdate();
            if (currentMusic.get() == null) {
                playNextInQueue();
            }
        }
    }

    private void publishLoadNotice(String message) {
        eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.ERROR,
                PlayerAction.ERROR_LOAD, "SYSTEM", message));
    }

    /**
     * 监听用户数量变化事件
     */
    @EventListener
    public void onUserCountChanged(UserCountChangeEvent event) {
        if (event.getOnlineUserCount() == 0 && !isStreamActive.get()) {
            enterIdleMode();
        }
        
        // 用户变动时重新检查投票阈值（成员离线后票数/方向按在线成员重算）
        if (isVoteSkipEnabled.get() && currentMusic.get() != null) {
            checkVoteSkipThreshold();
            checkVotePreviousThreshold();
            broadcastFullPlayerState();
        }
    }

    /**
     * 监听直播流状态变化
     */
    @EventListener
    public void onStreamStatusChanged(StreamStatusEvent event) {
        boolean hasListeners = event.isHasListeners();
        this.isStreamActive.set(hasListeners);
        log.info("System: Stream active status changed to: {}, Count: {}", hasListeners, event.getListenerCount());

        if (hasListeners) {
            // 场景 A: 列表为空，有人连入流 -> 尝试开始播放下一首
            if (currentMusic.get() == null) {
                playNextInQueue();
            } 
            // 场景 B: 正在暂停中，且网页端没人，有人连入流 -> 自动恢复播放
            else if (isPaused.get() && userService.getOnlineUserSummaries().isEmpty()) {
                log.info("System: Auto-resuming player for new stream listener.");
                togglePause("SYSTEM");
            }
        } else {
            // 场景 C: 流用户离开，且网页端也没人 -> 进入休眠
            // 额外校验确无流连接：并发的 addListener 可能在旧监听者断开后才登记新连接，
            // 此时陈旧的 StreamStatusEvent(false) 不应把播放器误送入休眠
            if (userService.getOnlineUserSummaries().isEmpty() && liveStreamService.getStreamConnectionCount() == 0) {
                enterIdleMode();
            }
        }
        broadcastFullPlayerState();
    }

    /**
     * 进入空闲模式，停止播放
     */
    private void enterIdleMode() {
        log.info("Last user disconnected. Entering idle mode.");
        isLoading.set(false);

        // 如果正在播放，自动暂停，记录当前进度（与 seek/换歌共用锁）
        boolean paused = false;
        long savedPos = 0;
        synchronized (playbackLock) {
            if (currentMusic.get() != null && !isPaused.get()) {
                savedPos = calculateCurrentPosition();
                if (isPaused.compareAndSet(false, true)) {
                    // 暂停时，更新锚点为刚才计算出的准确进度
                    positionAnchor.set(savedPos);
                    timestampAnchor.set(System.currentTimeMillis()); // 这个时间在暂停期间主要用于超时判断
                    paused = true;
                }
            }
        }
        if (paused) {
            log.info("Player paused as all users have disconnected. Position saved at: {}", savedPos);
            broadcastFullPlayerState();
        }
    }

    /**
     * 定时清理长时间暂停的播放器状态
     */
    @Scheduled(fixedRate = 600000) // 每10分钟检查一次
    public void cleanupIdlePlayer() {
        if (isPaused.get() && currentMusic.get() != null) {
            // 在暂停状态下，timestampAnchor 记录的是暂停开始的时间
            long pausedDuration = System.currentTimeMillis() - timestampAnchor.get();
            if (pausedDuration > IDLE_RESET_TIMEOUT_MS) {
                log.info("Idle player timeout reached. Resetting now playing.");
                clearCurrentPlayback();
                synchronized (playbackLock) {
                    timestampAnchor.set(0);
                    isPaused.set(false);
                }
                broadcastFullPlayerState();
            }
        }
    }

    /**
     * 周期状态广播（心跳）：让所有客户端周期性重锚播放进度，主动防漂移，
     * 同时让客户端能通过"长时间收不到广播"识别假连接。空闲（无曲且暂停）时跳过。
     */
    @Scheduled(fixedRateString = "${app.music-api.player.sync-broadcast-interval-ms:5000}")
    public void broadcastSyncHeartbeat() {
        if (currentMusic.get() == null && isPaused.get()) {
            return;
        }
        broadcastFullPlayerState();
    }

    // --- Broadcasting and Helper Methods ---

    public void broadcastQueueUpdate() {
        localCacheService.cancelUnqueuedDownloads(queueManager::isMusicInQueue);
        eventPublisher.publishEvent(new QueueUpdateEvent(this, getQueueWithUpdatedStatus()));
    }

    public void broadcastFullPlayerState() {
        eventPublisher.publishEvent(new PlayerStateEvent(this, getCurrentPlayerState()));
    }

    public void broadcastOnlineUsers() {
        // This is triggered by UserService, so we can keep it simple or create another event type
        broadcastFullPlayerState();
    }

    public void broadcastPasswordChanged() {
        eventPublisher.publishEvent(new SystemMessageEvent(this, SystemMessageEvent.Level.WARN, PlayerAction.SYSTEM_MESSAGE, "SYSTEM", "房间密码已更改，请重新验证"));
    }

    private List<MusicQueueItem> getQueueWithUpdatedStatus() {
        return queueManager.getQueueSnapshot().stream().map(item -> {
            if ("netease".equals(item.music().platform())) {
                return item.status() == QueueItemStatus.READY ? item : item.withStatus(QueueItemStatus.READY);
            }
            if ("bilibili".equals(item.music().platform())) {
                CacheStatus cacheStatus = localCacheService.getStatus(item.music().id());
                QueueItemStatus newStatus = mapCacheStatusToEnum(cacheStatus);
                if (newStatus == QueueItemStatus.FAILED) {
                    var entry = localCacheService.getCacheEntry(item.music().id());
                    var reason = entry != null ? entry.getFailureReason() : null;
                    if (reason != null) {
                        return new MusicQueueItem(item.queueId(), item.music(), item.enqueuedBy(), newStatus, item.priority(),
                                reason.label(), reason.explanation());
                    }
                }
                if (item.status() != newStatus) {
                    return item.withStatus(newStatus);
                }
            }
            return item;
        }).collect(Collectors.toList());
    }

    private Map<String, QueueItemStatus> buildStatusMap() {
        Map<String, QueueItemStatus> statusMap = new HashMap<>();
        for (MusicQueueItem item : queueManager.getQueueSnapshot()) {
            if ("bilibili".equals(item.music().platform())) {
                statusMap.put(item.music().id(), mapCacheStatusToEnum(localCacheService.getStatus(item.music().id())));
            } else {
                statusMap.put(item.music().id(), QueueItemStatus.READY);
            }
        }
        return statusMap;
    }

    private QueueItemStatus mapCacheStatusToEnum(CacheStatus status) {
        if (status == null) return QueueItemStatus.PENDING;
        return switch (status) {
            case COMPLETED -> QueueItemStatus.READY;
            case DOWNLOADING -> QueueItemStatus.DOWNLOADING;
            case FAILED -> QueueItemStatus.FAILED;
            default -> QueueItemStatus.PENDING;
        };
    }

    /*private void resetPauseState() {
        isPaused.set(false);
        pauseStateChangeTime.set(0);
        totalPausedTimeMillis.set(0);
    }*/

    private boolean isRateLimited(String userId) {
        long now = System.currentTimeMillis();
        if (now - lastControlTimestamp.get() < GLOBAL_COOLDOWN_MS) {
            log.warn("Action rate limited for user: {}", userId);
            // eventPublisher.publishEvent(...); // Optional: notify user about rate limit
            return true;
        }
        lastControlTimestamp.set(now);
        return false;
    }

    public AppProperties getAppProperties() {
        return appProperties;
    }

    private IMusicApiService getApiService(String platform) {
        IMusicApiService service = apiServiceMap.get(platform);
        if (service == null) throw new ApiRequestException("Unsupported platform: " + platform);
        return service;
    }

    private String getUserToken(String sessionId) {
        if ("SYSTEM".equals(sessionId)) return "SYSTEM";
        return userService.getUser(sessionId).map(User::getToken).orElse("UNKNOWN_TOKEN");
    }

    private String getUserName(String sessionId) {
        return userService.getUser(sessionId).map(User::getName).orElse("Unknown User");
    }
}
