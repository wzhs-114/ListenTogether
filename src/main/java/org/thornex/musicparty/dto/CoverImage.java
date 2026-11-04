package org.thornex.musicparty.dto;

/**
 * 同源封面代理取回的图片内容（字节 + 已验证的图片 MIME 类型）。
 *
 * <p>{@code colorMetadata} 是已严格校验并规范化的网易云 CDN 分区颜色串，
 * 缺失或不合规时为 {@code null}；它不参与调色，仅供前端展示使用。</p>
 */
public record CoverImage(byte[] bytes, String contentType, String colorMetadata) {

    /** 兼容既有两参数构造：没有可用颜色元数据。 */
    public CoverImage(byte[] bytes, String contentType) {
        this(bytes, contentType, null);
    }
}
