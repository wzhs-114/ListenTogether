package org.thornex.musicparty.dto;

/**
 * 普通成员 STOMP /app/control/seek 的载荷。
 * playbackId 用于拒绝切歌期间的旧请求；positionMs 为目标进度（毫秒）。
 */
public record SeekRequest(String playbackId, Long positionMs) {}
