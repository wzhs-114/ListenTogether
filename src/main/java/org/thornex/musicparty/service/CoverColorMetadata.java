package org.thornex.musicparty.service;

import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.regex.Pattern;

/**
 * 校验并规范化网易云封面 CDN 的分区颜色响应头。
 *
 * <p>CDN 响应头形如
 * {@code V:0.3|M:RRGGBB;RRGGBB|T:...|B:...|L:...|R:...}。每个颜色项分号前是
 * 客户端解析的 domain 色，分号后是 custom 色；本类只做格式校验与规范化，
 * 不解释颜色语义、不做调色或回退计算。</p>
 *
 * <p>严格性：仅接受 V 版本 {@code 0.3}、M/T/B/L/R 五组完整颜色、每色六位十六进制；
 * 拒绝未知键、重复键、缺失键、控制字符/空白、超长值。任何不合规输入返回
 * {@code null}，调用方据此省略响应头而图片仍照常返回。</p>
 */
public final class CoverColorMetadata {

    /** 网易云封面 CDN 的原始响应头名称。 */
    public static final String CDN_HEADER = "X-Nos-Meta-N-M-Cl";

    /** 代理响应给前端固定使用的头名称。 */
    public static final String RESPONSE_HEADER = "X-MP-Cover-Colors";

    /** 规范化字符串允许的最大长度。 */
    public static final int MAX_LENGTH = 512;

    /** 唯一接受的 CDN 颜色版本。 */
    public static final String VERSION = "0.3";

    private static final List<String> KEYS = List.of("V", "M", "T", "B", "L", "R");
    private static final List<String> COLOR_KEYS = List.of("M", "T", "B", "L", "R");
    private static final Pattern HEX6 = Pattern.compile("[0-9A-F]{6}");

    private CoverColorMetadata() {
    }

    /**
     * 把 CDN 原始头规范化为 {@code V:0.3|M:...|T:...|B:...|L:...|R:...}。
     *
     * @param raw CDN 头原始值，可为 {@code null}
     * @return 规范化后的值；缺失、超长、重复键、未知键、控制字符或格式异常时返回
     *         {@code null}
     */
    public static String normalize(String raw) {
        if (raw == null) {
            return null;
        }
        String value = raw;
        if (value.isEmpty() || value.length() > MAX_LENGTH || hasControlOrWhitespace(value)) {
            return null;
        }

        String[] segments = value.split("\\|", -1);
        if (segments.length != KEYS.size()) {
            return null;
        }
        Map<String, String> parts = new LinkedHashMap<>();
        for (String segment : segments) {
            int separator = segment.indexOf(':');
            if (separator <= 0 || separator != segment.lastIndexOf(':')
                    || separator == segment.length() - 1) {
                return null;
            }
            String key = segment.substring(0, separator).toUpperCase(Locale.ROOT);
            if (!KEYS.contains(key) || parts.containsKey(key)) {
                return null;
            }
            parts.put(key, segment.substring(separator + 1));
        }
        if (!parts.keySet().containsAll(KEYS) || !VERSION.equals(parts.get("V"))) {
            return null;
        }

        StringBuilder normalized = new StringBuilder("V:").append(VERSION);
        for (String key : COLOR_KEYS) {
            String[] pair = parts.get(key).split(";", -1);
            if (pair.length != 2) {
                return null;
            }
            String domain = pair[0].toUpperCase(Locale.ROOT);
            String custom = pair[1].toUpperCase(Locale.ROOT);
            if (!HEX6.matcher(domain).matches() || !HEX6.matcher(custom).matches()) {
                return null;
            }
            normalized.append('|').append(key).append(':').append(domain).append(';').append(custom);
        }
        return normalized.length() <= MAX_LENGTH ? normalized.toString() : null;
    }

    private static boolean hasControlOrWhitespace(String value) {
        for (int i = 0; i < value.length(); i++) {
            char c = value.charAt(i);
            if (c < 0x20 || c == 0x7F || Character.isWhitespace(c)) {
                return true;
            }
        }
        return false;
    }
}
