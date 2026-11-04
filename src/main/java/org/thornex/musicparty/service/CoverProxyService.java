package org.thornex.musicparty.service;

import lombok.extern.slf4j.Slf4j;
import org.springframework.core.io.buffer.DataBuffer;
import org.springframework.core.io.buffer.DataBufferLimitException;
import org.springframework.core.io.buffer.DataBufferUtils;
import org.springframework.http.HttpStatus;
import org.springframework.http.MediaType;
import org.springframework.stereotype.Service;
import org.springframework.util.StringUtils;
import org.springframework.web.reactive.function.client.WebClient;
import org.thornex.musicparty.dto.CoverImage;
import org.thornex.musicparty.dto.Music;
import org.thornex.musicparty.dto.MusicQueueItem;
import org.thornex.musicparty.dto.PlayableMusic;
import org.thornex.musicparty.exception.CoverProxyException;
import reactor.core.publisher.Mono;

import java.net.URI;
import java.net.URISyntaxException;
import java.time.Duration;
import java.util.Locale;
import java.util.Set;
import java.util.concurrent.TimeoutException;

/**
 * 同源封面代理。
 *
 * <p>安全约束（防 SSRF / 防开放代理）：</p>
 * <ul>
 *   <li>只接受 platform + musicId，封面 URL 只能取自服务端已知的当前播放曲目或队列曲目，
 *       绝不接受客户端传入的任意 URL；</li>
 *   <li>只允许 HTTPS，且 host 必须命中网易云 / B 站可信图片域名；</li>
 *   <li>拒绝 IP 字面量、localhost、内网地址、带 userinfo 或非 443 端口的 URL；</li>
 *   <li>不跟随重定向（3xx 直接拒绝）；</li>
 *   <li>限制总超时与响应字节数，只接受图片 MIME 类型。</li>
 * </ul>
 */
@Slf4j
@Service
public class CoverProxyService {

    /** 单张封面最大字节数（网易云/B站封面通常 < 1MB，4MB 足够且能防滥用）。 */
    static final int MAX_IMAGE_BYTES = 4 * 1024 * 1024;

    /** 单次代理请求的总超时（连接 + 响应体）。 */
    static final Duration FETCH_TIMEOUT = Duration.ofSeconds(5);

    /** 可信图片域名后缀：网易云（music.126.net / music.163.com）与 B 站（hdslb.com / biliimg.com）。 */
    private static final Set<String> TRUSTED_IMAGE_HOST_SUFFIXES = Set.of(
            "music.126.net", "music.163.com", "hdslb.com", "biliimg.com");

    /**
     * 只有来自这些网易云图片域名的请求才追加 {@code xnos=1} 以取得分区颜色
     * meta；B 站或其他来源一律不伪造该参数。
     */
    private static final Set<String> NETEASE_IMAGE_HOST_SUFFIXES = Set.of(
            "music.126.net", "music.163.com");

    /** 只放行位图格式；显式排除 SVG（可携带脚本）。 */
    private static final Set<String> ALLOWED_IMAGE_SUBTYPES = Set.of("png", "jpeg", "jpg", "webp", "gif");

    private final WebClient webClient;
    private final MusicPlayerService musicPlayerService;
    private final MusicQueueManager queueManager;

    public CoverProxyService(WebClient webClient, MusicPlayerService musicPlayerService,
                             MusicQueueManager queueManager) {
        this.webClient = webClient;
        this.musicPlayerService = musicPlayerService;
        this.queueManager = queueManager;
    }

    /** 取同源封面；未知曲目 → 404，不可信来源/上游失败 → 502，超时 → 504。 */
    public Mono<CoverImage> fetchCover(String platform, String musicId) {
        String coverUrl = findKnownCoverUrl(platform, musicId);
        if (coverUrl == null) {
            return Mono.error(new CoverProxyException(HttpStatus.NOT_FOUND, "未找到该曲目的封面"));
        }

        String safeUrl;
        try {
            safeUrl = validateImageUrl(coverUrl);
        } catch (IllegalArgumentException e) {
            log.warn("Rejected cover url for {}:{} - {}", platform, musicId, e.getMessage());
            return Mono.error(new CoverProxyException(HttpStatus.BAD_GATEWAY, "封面来源不可信，已拒绝代理"));
        }
        boolean wantsColors = "netease".equalsIgnoreCase(platform) && isNeteaseImageHost(safeUrl);
        String fetchUrl = safeUrl;
        if (wantsColors) {
            String enriched = withXnosMeta(safeUrl);
            if (enriched != null) {
                fetchUrl = enriched;
            } else {
                // 参数构造失败时退回原图，仍然返回图片，只是没有分区颜色。
                wantsColors = false;
                log.warn("Cover meta parameter could not be built for {}:{}", platform, musicId);
            }
        }
        return fetchImage(fetchUrl, wantsColors);
    }

    /**
     * 从服务端已知曲目（当前播放 + 队列）解析封面 URL。
     * 找不到返回 null；调用方不得回退到客户端传入的 URL。
     */
    String findKnownCoverUrl(String platform, String musicId) {
        if (!StringUtils.hasText(platform) || !StringUtils.hasText(musicId)) {
            return null;
        }

        PlayableMusic current = musicPlayerService.getCurrentMusicSnapshot();
        if (current != null
                && platform.equalsIgnoreCase(current.platform())
                && musicId.equals(current.id())
                && StringUtils.hasText(current.coverUrl())) {
            return current.coverUrl();
        }

        for (MusicQueueItem item : queueManager.getQueueSnapshot()) {
            if (item == null || item.music() == null) continue;
            Music music = item.music();
            if (platform.equalsIgnoreCase(music.platform())
                    && musicId.equals(music.id())
                    && StringUtils.hasText(music.coverUrl())) {
                return music.coverUrl();
            }
        }
        return null;
    }

    /**
     * 校验并规范化封面 URL。任何不合规输入都抛 IllegalArgumentException（调用方转 502）。
     */
    String validateImageUrl(String rawUrl) {
        if (!StringUtils.hasText(rawUrl)) {
            throw new IllegalArgumentException("封面地址为空");
        }

        URI uri;
        try {
            uri = new URI(rawUrl.trim());
        } catch (URISyntaxException e) {
            throw new IllegalArgumentException("封面地址格式无效");
        }

        if (!"https".equalsIgnoreCase(uri.getScheme())) {
            throw new IllegalArgumentException("封面地址必须使用 HTTPS");
        }
        if (uri.getRawUserInfo() != null) {
            throw new IllegalArgumentException("封面地址不允许携带用户信息");
        }

        String host = uri.getHost();
        if (!StringUtils.hasText(host)) {
            throw new IllegalArgumentException("封面地址缺少主机名");
        }
        String normalizedHost = host.toLowerCase(Locale.ROOT);
        if (isIpLiteral(normalizedHost)
                || "localhost".equals(normalizedHost)
                || normalizedHost.endsWith(".localhost")) {
            throw new IllegalArgumentException("封面地址不允许指向 IP 或本机");
        }
        boolean trusted = TRUSTED_IMAGE_HOST_SUFFIXES.stream()
                .anyMatch(suffix -> normalizedHost.equals(suffix) || normalizedHost.endsWith("." + suffix));
        if (!trusted) {
            throw new IllegalArgumentException("封面域名不在可信范围");
        }
        if (uri.getPort() != -1 && uri.getPort() != 443) {
            throw new IllegalArgumentException("封面地址只允许 443 端口");
        }
        return uri.toASCIIString();
    }

    /** IPv4 字面量 / IPv6 字面量（URI.getHost 对 IPv6 会带方括号）。 */
    static boolean isIpLiteral(String host) {
        if (host.startsWith("[") || host.contains(":")) return true;
        return host.matches("\\d{1,3}(\\.\\d{1,3}){3}");
    }

    /** 是否是网易云可信图片域名（用于决定是否请求分区颜色 meta）。 */
    static boolean isNeteaseImageHost(String url) {
        try {
            String host = new URI(url).getHost();
            if (!StringUtils.hasText(host)) {
                return false;
            }
            String normalizedHost = host.toLowerCase(Locale.ROOT);
            return NETEASE_IMAGE_HOST_SUFFIXES.stream()
                    .anyMatch(suffix -> normalizedHost.equals(suffix)
                            || normalizedHost.endsWith("." + suffix));
        } catch (URISyntaxException e) {
            return false;
        }
    }

    /**
     * 为网易云封面 URL 追加或替换 {@code xnos=1}，保留原有其他查询参数与顺序；
     * 不改变 scheme/host/path，也不把参数解释成任意目标。
     */
    static String withXnosMeta(String url) {
        if (!StringUtils.hasText(url)) {
            return null;
        }
        String base = url;
        String fragment = "";
        int hash = base.indexOf('#');
        if (hash >= 0) {
            fragment = base.substring(hash);
            base = base.substring(0, hash);
        }
        int queryStart = base.indexOf('?');
        String path = queryStart >= 0 ? base.substring(0, queryStart) : base;
        String query = queryStart >= 0 ? base.substring(queryStart + 1) : "";

        StringBuilder kept = new StringBuilder();
        boolean hasImageView = false;
        if (!query.isEmpty()) {
            for (String pair : query.split("&")) {
                if (pair.isEmpty()) {
                    continue;
                }
                int eq = pair.indexOf('=');
                String name = eq >= 0 ? pair.substring(0, eq) : pair;
                if ("imageView".equals(name)) {
                    hasImageView = true;
                }
                if ("xnos".equalsIgnoreCase(name)) {
                    continue;
                }
                if (kept.length() > 0) {
                    kept.append('&');
                }
                kept.append(pair);
            }
        }
        if (kept.length() > 0) {
            kept.append('&');
        }
        kept.append("xnos=1");
        // Some original-image CDN responses omit metadata even with xnos=1.
        // Enter its image-processing route without replacing existing size/quality.
        if (!hasImageView) {
            kept.append("&imageView");
        }
        return path + '?' + kept + fragment;
    }

    private Mono<CoverImage> fetchImage(String url, boolean wantsColors) {
        return webClient.get()
                .uri(URI.create(url))
                .accept(MediaType.IMAGE_PNG, MediaType.IMAGE_JPEG, MediaType.IMAGE_GIF, MediaType.ALL)
                .exchangeToMono(response -> {
                    if (response.statusCode().is3xxRedirection()) {
                        return Mono.error(new CoverProxyException(HttpStatus.BAD_GATEWAY, "封面服务返回不安全重定向"));
                    }
                    if (!response.statusCode().is2xxSuccessful()) {
                        return Mono.error(new CoverProxyException(HttpStatus.BAD_GATEWAY, "封面服务返回异常状态"));
                    }

                    MediaType contentType = response.headers().contentType().orElse(null);
                    if (contentType == null || !"image".equalsIgnoreCase(contentType.getType())) {
                        return Mono.error(new CoverProxyException(HttpStatus.BAD_GATEWAY, "封面服务返回非图片内容"));
                    }
                    String subtype = contentType.getSubtype().toLowerCase(Locale.ROOT);
                    if (!ALLOWED_IMAGE_SUBTYPES.contains(subtype)) {
                        return Mono.error(new CoverProxyException(HttpStatus.BAD_GATEWAY, "封面图片格式不受支持"));
                    }

                    String rawMetadata = null;
                    if (wantsColors) {
                        var values = response.headers().header(CoverColorMetadata.CDN_HEADER);
                        // 多个同名头视为不可信，宁可省略也不合并。
                        if (values.size() == 1) {
                            rawMetadata = values.get(0);
                        }
                    }
                    final String metadata = CoverColorMetadata.normalize(rawMetadata);

                    return DataBufferUtils.join(response.bodyToFlux(DataBuffer.class), MAX_IMAGE_BYTES)
                            .switchIfEmpty(Mono.error(new CoverProxyException(HttpStatus.BAD_GATEWAY, "封面内容为空")))
                            .map(buffer -> {
                                try {
                                    byte[] bytes = new byte[buffer.readableByteCount()];
                                    buffer.read(bytes);
                                    return new CoverImage(bytes, "image/" + subtype, metadata);
                                } finally {
                                    DataBufferUtils.release(buffer);
                                }
                            });
                })
                .timeout(FETCH_TIMEOUT)
                .onErrorMap(e -> !(e instanceof CoverProxyException), e -> {
                    log.warn("Cover proxy fetch failed: {}", e.getMessage());
                    if (e instanceof DataBufferLimitException) {
                        return new CoverProxyException(HttpStatus.BAD_GATEWAY, "封面图片超过大小限制");
                    }
                    if (e instanceof TimeoutException) {
                        return new CoverProxyException(HttpStatus.GATEWAY_TIMEOUT, "封面获取超时");
                    }
                    return new CoverProxyException(HttpStatus.BAD_GATEWAY, "封面获取失败");
                });
    }
}
