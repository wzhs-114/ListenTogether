package org.thornex.musicparty.dto;

/**
 * 进度调整（seek）的服务端结果。失败只回给调用者（STOMP 用户队列 / 管理员 HTTP），
 * 不向全房广播，避免把某个用户的失败操作当成房间状态。
 */
public record SeekResult(boolean success, String errorCode, String message) {

    public static SeekResult ok(String message) {
        return new SeekResult(true, null, message);
    }

    public static SeekResult fail(String errorCode, String message) {
        return new SeekResult(false, errorCode, message);
    }
}
