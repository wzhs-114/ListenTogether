package org.thornex.musicparty.dto;

/**
 * 管理员播放器动作请求。SEEK 额外携带 playbackId / positionMs；
 * 其它动作（PAUSE/SKIP/SHUFFLE/...）保持只读 action。
 */
public record AdminPlayerActionRequest(String action, String playbackId, Long positionMs) {

    /** 兼容只传 action 的旧调用方。 */
    public AdminPlayerActionRequest(String action) {
        this(action, null, null);
    }
}
