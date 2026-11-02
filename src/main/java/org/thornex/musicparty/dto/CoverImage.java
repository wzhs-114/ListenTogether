package org.thornex.musicparty.dto;

/** 同源封面代理取回的图片内容（字节 + 已验证的图片 MIME 类型）。 */
public record CoverImage(byte[] bytes, String contentType) {}
