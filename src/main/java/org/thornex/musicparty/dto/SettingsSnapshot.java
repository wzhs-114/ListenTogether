package org.thornex.musicparty.dto;

/** queue-data.json 顶层 settings 的持久化快照。全部装箱类型，字段缺失时反序列化为 null。 */
public record SettingsSnapshot(
        PlayerSettings player,          // 播放相关（MusicPlayerService 运行时状态）
        String roomPassword,            // null=未初始化(恢复跳过) / ""=无密码 / 其它=密码
        Boolean streamEnabled,          // 直播推流开关
        PrivateDjSettings privateDj,    // 私人电台配置
        SystemConfigSettings systemConfig // 系统参数
) {
    public record PlayerSettings(
            String playMode,            // SEQUENTIAL / SHUFFLE / REPEAT_ONE
            Boolean fairShuffle,
            Boolean allowOfflineShuffle,
            Boolean voteSkipEnabled,
            Double voteSkipThreshold,
            Integer voteSkipWaitTime,
            Boolean pauseLocked,
            Boolean skipLocked,
            Boolean playModeLocked,
            Boolean seekLocked             // 旧数据无此字段 → null → 运行时保持默认 true
    ) {
        /** 兼容旧调用方/旧文件：未提供 seekLocked 时按"未持久化"处理。 */
        public PlayerSettings(String playMode, Boolean fairShuffle, Boolean allowOfflineShuffle,
                              Boolean voteSkipEnabled, Double voteSkipThreshold, Integer voteSkipWaitTime,
                              Boolean pauseLocked, Boolean skipLocked, Boolean playModeLocked) {
            this(playMode, fairShuffle, allowOfflineShuffle, voteSkipEnabled, voteSkipThreshold,
                    voteSkipWaitTime, pauseLocked, skipLocked, playModeLocked, null);
        }
    }

    public record PrivateDjSettings(
            String mode,                // OFF / FM / DJ
            Boolean fillBlankEnabled,
            Boolean joinQueueEnabled,
            Boolean custodyEnabled
    ) {}

    public record SystemConfigSettings(
            Integer maxQueueSize, Integer maxHistorySize, Integer maxUserSongs,
            Integer maxPlaylistImportSize, Integer maxChatHistorySize,
            Long minChatIntervalMs,
            Boolean neteaseEnabled, Boolean bilibiliEnabled,
            Integer bilibiliMaxDurationMinutes
    ) {}
}
