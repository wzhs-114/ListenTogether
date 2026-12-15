package org.thornex.musicparty.service;

import jakarta.annotation.PostConstruct;
import jakarta.annotation.PreDestroy;
import lombok.Data;
import lombok.extern.slf4j.Slf4j;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.context.ApplicationEventPublisher;
import org.springframework.core.io.buffer.DataBuffer;
import org.springframework.core.io.buffer.DataBufferUtils;
import org.springframework.stereotype.Service;
import org.springframework.web.reactive.function.client.WebClient;
import org.thornex.musicparty.config.LocalResourceConfig;
import org.thornex.musicparty.config.AppProperties;
import org.thornex.musicparty.enums.CacheStatus;
import org.thornex.musicparty.event.DownloadStatusEvent;
import org.thornex.musicparty.exception.BilibiliLoadFailure;
import reactor.core.Disposable;
import reactor.core.publisher.Mono;
import reactor.core.publisher.Sinks;
import reactor.core.scheduler.Schedulers;

import java.io.File;
import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.nio.file.StandardCopyOption;
import java.time.Duration;
import java.util.Comparator;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.atomic.AtomicBoolean;
import java.util.concurrent.atomic.AtomicLong;
import java.util.function.Predicate;

@Service
@Slf4j
public class LocalCacheService {

    private final WebClient webClient;
    private static final Duration DOWNLOAD_IDLE_LIMIT = Duration.ofSeconds(20);
    private static final int MAX_RETRIES = 2;
    private final Path cacheDirectory;
    private final Duration cooldown;
    private final Duration retryDelay;

    // 内存中维护缓存文件的元数据
    private final Map<String, CacheEntry> cacheIndex = new ConcurrentHashMap<>();
    private final AtomicLong currentTotalSize = new AtomicLong(0);
    private final ApplicationEventPublisher eventPublisher;
    private final AppProperties appProperties;
    private final Sinks.Many<DownloadTask> downloadQueue = Sinks.many().unicast().onBackpressureBuffer();
    private Disposable queueSubscription;

    private record DownloadTask(
            String musicId,
            CacheEntry entry,
            Mono<DownloadSource> source,
            Map<String, String> headers
    ) {}

    /**
     * 下载源：URL + 文件扩展名。
     * 扩展名随源变化（如 DASH 音频 .m4a、html5 兜底 MP4 .mp4），
     * 因此无法在提交任务时预先固定。
     */
    public record DownloadSource(String url, String extension) {}

    @Autowired
    public LocalCacheService(WebClient webClient, ApplicationEventPublisher eventPublisher, AppProperties appProperties) {
        this(webClient, eventPublisher, appProperties, Paths.get(LocalResourceConfig.CACHE_DIR),
                Duration.ofSeconds(2), Duration.ofSeconds(3));
    }

    LocalCacheService(WebClient webClient, ApplicationEventPublisher eventPublisher, AppProperties appProperties,
                      Path cacheDirectory, Duration retryDelay, Duration cooldown) {
        this.webClient = webClient;
        this.eventPublisher = eventPublisher;
        this.appProperties = appProperties;
        this.cacheDirectory = cacheDirectory;
        this.cooldown = cooldown;
        this.retryDelay = retryDelay;
    }

    @Data
    public static class CacheEntry {
        private String id;
        private String fileName;
        private volatile CacheStatus status;
        private long size;
        private long lastAccessTime;
        private BilibiliLoadFailure failureReason;
        private int retryCount;
        private final AtomicBoolean failureNotified = new AtomicBoolean();
        private final Sinks.One<Boolean> cancelled = Sinks.one();

        public boolean claimFailureNotice() {
            return status == CacheStatus.FAILED && failureNotified.compareAndSet(false, true);
        }
    }

    @PostConstruct
    public void init() {
        // 初始化时扫描目录，重建索引和计算大小
        File dir = cacheDirectory.toFile();
        if (!dir.exists()) dir.mkdirs();

        File[] files = dir.listFiles();
        if (files != null) {
            for (File f : files) {
                if (!f.isFile() || f.getName().endsWith(".part")) continue;
                String id = f.getName().split("\\.")[0]; // 假设文件名是 id.mp3
                CacheEntry entry = new CacheEntry();
                entry.setId(id);
                entry.setFileName(f.getName());
                entry.setStatus(CacheStatus.COMPLETED);
                entry.setSize(f.length());
                entry.setLastAccessTime(System.currentTimeMillis());

                cacheIndex.put(id, entry);
                currentTotalSize.addAndGet(f.length());
            }
        }
        log.info("LocalCacheService initialized. Current cache size: {} bytes", currentTotalSize.get());

        this.queueSubscription = downloadQueue.asFlux()
                .publishOn(Schedulers.boundedElastic())
                .concatMap(task ->
                        processTask(task)
                                .onErrorResume(e -> {
                                    log.error("Unexpected download queue error: {}", e.getClass().getSimpleName());
                                    return Mono.empty(); // 吞掉异常，防止队列崩溃
                                })
                                // 终态保留原有冷却。回到队尾的任务已经等待过重试间隔。
                                .then(Mono.defer(() -> cacheIndex.get(task.musicId()) == task.entry()
                                        && task.entry().getStatus() != CacheStatus.PENDING
                                        ? Mono.delay(cooldown) : Mono.empty()))
                )
                .subscribe();
    }

    @PreDestroy
    public void cleanup() {
        if (queueSubscription != null && !queueSubscription.isDisposed()) {
            queueSubscription.dispose();
        }
    }

    /**
     * 提交下载任务
     * @param musicId 音乐ID（作为文件名）
     * @param source 提供下载源（URL + 扩展名）的 Mono，链接可能是动态获取的
     * @param headers 下载需要的请求头（Referer, Cookie等）
     */
    public void submitDownload(String musicId, Mono<DownloadSource> source, Map<String, String> headers) {
        CacheEntry entry = new CacheEntry();
        entry.setId(musicId);
        entry.setStatus(CacheStatus.PENDING);
        entry.setLastAccessTime(System.currentTimeMillis());
        synchronized (this) {
            CacheStatus previous = getStatus(musicId);
            if (previous == CacheStatus.COMPLETED) touch(musicId);
            if (previous != null && previous != CacheStatus.FAILED) return;
            cacheIndex.put(musicId, entry);
        }
        enqueueTask(new DownloadTask(musicId, entry, source, headers));
    }

    private void enqueueTask(DownloadTask task) {
        String musicId = task.musicId();
        CacheEntry entry = task.entry();
        eventPublisher.publishEvent(new DownloadStatusEvent(this, musicId));
        boolean rejected;
        synchronized (this) {
            if (cacheIndex.get(musicId) != entry) return;
            rejected = downloadQueue.tryEmitNext(task).isFailure();
            if (rejected) {
                entry.setFailureReason(BilibiliLoadFailure.RESOLUTION);
                entry.setStatus(CacheStatus.FAILED);
            }
        }
        if (rejected) eventPublisher.publishEvent(new DownloadStatusEvent(this, musicId));
    }

    /** Drop queued work and interrupt delayed or in-flight retries as soon as the room no longer needs them. */
    void cancelUnqueuedDownloads(Predicate<String> isNeeded) {
        cacheIndex.forEach((id, entry) -> {
            synchronized (this) {
                CacheStatus status = entry.getStatus();
                if ((status != CacheStatus.PENDING && status != CacheStatus.DOWNLOADING)
                        || isNeeded.test(id) || !cacheIndex.remove(id, entry)) return;
            }
            entry.cancelled.tryEmitValue(true);
        });
    }

    private Mono<Void> processTask(DownloadTask task) {
        String id = task.musicId();
        CacheEntry entry = task.entry();
        synchronized (this) {
            if (cacheIndex.get(id) != entry) return Mono.empty();
            entry.setStatus(CacheStatus.DOWNLOADING);
        }
        eventPublisher.publishEvent(new DownloadStatusEvent(this, id));
        return Mono.defer(() -> {
                    if (cacheIndex.get(id) != entry) return Mono.empty();
                    return task.source().timeout(DOWNLOAD_IDLE_LIMIT)
                            .switchIfEmpty(Mono.error(BilibiliLoadFailure.RESOLUTION.exception()))
                            .flatMap(src -> download(task, src));
                })
                .onErrorResume(error -> retryOrFail(task, BilibiliLoadFailure.classify(error)))
                .takeUntilOther(entry.cancelled.asMono());
    }

    private Mono<Void> retryOrFail(DownloadTask task, BilibiliLoadFailure reason) {
        String id = task.musicId();
        CacheEntry entry = task.entry();
        synchronized (this) {
            if (cacheIndex.get(id) != entry || entry.getStatus() != CacheStatus.DOWNLOADING) return Mono.empty();
            int retries = entry.getRetryCount();
            if (reason.canRetry() && retries < MAX_RETRIES) {
                // 每次只占用一次串行下载机会。保留退避和取消，随后让已排队的歌曲先下载。
                return Mono.delay(retryDelay.multipliedBy(1L << retries)).then(Mono.fromRunnable(() -> {
                    synchronized (this) {
                        if (cacheIndex.get(id) != entry) return;
                        entry.setRetryCount(retries + 1);
                        entry.setStatus(CacheStatus.PENDING);
                    }
                    enqueueTask(task);
                }));
            }
            entry.setFailureReason(reason);
            entry.setStatus(CacheStatus.FAILED);
        }
        log.warn("Bilibili cache failed for {} after {} attempt(s): {}", id, entry.getRetryCount() + 1, reason);
        eventPublisher.publishEvent(new DownloadStatusEvent(this, id));
        return Mono.empty();
    }

    private Mono<Void> download(DownloadTask task, DownloadSource source) {
        var body = webClient.get().uri(source.url())
                .headers(headers -> task.headers().forEach(headers::add))
                .retrieve().bodyToFlux(DataBuffer.class).timeout(DOWNLOAD_IDLE_LIMIT);
        return DataBufferUtils.join(body)
                .filter(buffer -> buffer.readableByteCount() > 0)
                .switchIfEmpty(Mono.error(BilibiliLoadFailure.NETWORK.exception()))
                .publishOn(Schedulers.boundedElastic())
                .doOnDiscard(DataBuffer.class, DataBufferUtils::release)
                .doOnNext(buffer -> storeDownload(task, source.extension(), buffer))
                .then();
    }

    private void storeDownload(DownloadTask task, String extension, DataBuffer buffer) {
        Path staging = null;
        String id = task.musicId();
        CacheEntry entry = task.entry();
        try (var input = buffer.asInputStream(true)) {
            if (cacheIndex.get(id) != entry) return;
            staging = Files.createTempFile(cacheDirectory, ".download-", ".part");
            try (var output = Files.newOutputStream(staging)) {
                input.transferTo(output);
            }
            String fileName = id + extension;
            long size = Files.size(staging);
            synchronized (this) {
                if (cacheIndex.get(id) != entry) return;
                Files.move(staging, cacheDirectory.resolve(fileName), StandardCopyOption.REPLACE_EXISTING);
                entry.setFileName(fileName);
                entry.setSize(size);
                currentTotalSize.addAndGet(size);
                entry.setStatus(CacheStatus.COMPLETED);
            }
        } catch (IOException error) {
            throw BilibiliLoadFailure.RESOLUTION.exception();
        } finally {
            if (staging != null) {
                try {
                    Files.deleteIfExists(staging);
                } catch (IOException error) {
                    log.warn("Failed to remove partial cache file for {}", id);
                }
            }
        }
        eventPublisher.publishEvent(new DownloadStatusEvent(this, id));
        ensureCapacity();
    }

    /**
     * LRU 清理策略
     */
    private synchronized void ensureCapacity() {
        if (currentTotalSize.get() <= appProperties.getCache().getMaxSize().toBytes()) return;

        log.info("Cache limit exceeded. Cleaning up...");

        // 按最后访问时间排序
        cacheIndex.values().stream()
                .filter(e -> e.getStatus() == CacheStatus.COMPLETED) // 只删已完成的
                .sorted(Comparator.comparingLong(CacheEntry::getLastAccessTime))
                .forEach(entry -> {
                    if (currentTotalSize.get() <= appProperties.getCache().getMaxSize().toBytes()) return; // 容量够了就停

                    try {
                        Path path = cacheDirectory.resolve(entry.getFileName());
                        Files.deleteIfExists(path);
                        currentTotalSize.addAndGet(-entry.getSize());
                        cacheIndex.remove(entry.getId());
                        log.info("Evicted: {}", entry.getFileName());
                    } catch (IOException e) {
                        log.error("Failed to delete {}", entry.getFileName(), e);
                    }
                });
    }

    /**
     * 获取文件访问 URL
     * 返回: /media/id.ext
     */
    public String getLocalUrl(String musicId) {
        CacheEntry entry = cacheIndex.get(musicId);
        if (entry != null && entry.getStatus() == CacheStatus.COMPLETED) {
            touch(musicId);
            return "/media/" + entry.getFileName();
        }
        return null;
    }

    public CacheStatus getStatus(String musicId) {
        CacheEntry entry = cacheIndex.get(musicId);
        return entry != null ? entry.getStatus() : null;
    }
    
    public CacheEntry getCacheEntry(String musicId) {
        return cacheIndex.get(musicId);
    }

    private void touch(String musicId) {
        CacheEntry entry = cacheIndex.get(musicId);
        if (entry != null) {
            entry.setLastAccessTime(System.currentTimeMillis());
        }
    }
}
