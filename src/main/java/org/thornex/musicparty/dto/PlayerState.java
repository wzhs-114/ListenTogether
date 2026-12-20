package org.thornex.musicparty.dto;

import java.util.List;

public record PlayerState(
        NowPlayingInfo nowPlaying,
        List<MusicQueueItem> queue,
        String playMode,
        boolean isShuffle,
        boolean isFairShuffle,
        boolean allowOfflineShuffle,
        List<UserSummary> onlineUsers,
        List<UserSummary> reconnectingUsers,
        boolean isPaused,
        boolean isPauseLocked,
        boolean isSkipLocked,
        boolean isPlayModeLocked,
        boolean isLoading,
        int streamListenerCount,
        boolean isStreamEnabled,
        boolean isVoteSkipEnabled,
        double voteSkipThreshold,
        int voteSkipWaitTime,
        int currentVotes,
        int eligibleUsers,
        AppConfigSummary config,
        /** 当前播放标识：每开始一首新歌/新片段更新，seek/pause 不更新。 */
        String playbackId,
        /** 进度调整锁：默认 true（锁定），仅管理员或解锁后的正式成员可 seek。 */
        boolean isSeekLocked,
        /** 成功 seek 的单调版本号：初始 0，仅成功 applySeek 时自增；普通广播/pause 不增。 */
        long seekRevision,
        /** 是否可返回上一首：导航时间线存在前一首，且当前不在私人FM/DJ自动模式。 */
        boolean canPrevious,
        /** 当前收票方向：PREVIOUS / NEXT / null（无票）。 */
        String navigationVoteDirection,
        /** 上一首票数（在线成员，独立于 currentVotes 的下一首票）。 */
        int previousVotes
) {
    public record AppConfigSummary(
            int maxQueueSize,
            int maxHistorySize,
            int maxUserSongs,
            int maxPlaylistImportSize,
            int maxChatHistorySize,
            long minChatIntervalMs,
            int maxChatMessageLength,
            boolean neteaseEnabled,
            boolean bilibiliEnabled,
            int bilibiliMaxDurationMinutes,
            boolean voteSkipEnabled,
            double voteSkipThreshold,
            int voteSkipWaitTime,
            boolean neteaseCookieConfigured,
            PrivateDjConfigSummary privateDj
    ) {
        public record PrivateDjConfigSummary(
                String mode,
                boolean fillBlankEnabled,
                boolean joinQueueEnabled,
                boolean custodyEnabled
        ) {}
    }
}
