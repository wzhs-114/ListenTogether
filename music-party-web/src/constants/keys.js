export const STORAGE_KEYS = {
    TOKEN: 'mp_user_token',
    USERNAME: 'mp_username',
    BINDINGS: 'mp_bindings',
    ROOM_PASSWORD: 'mp_room_password',
    VOLUME: 'mp_volume',
    LAST_VOLUME: 'mp_last_volume',
    ADMIN_PASSWORD: 'mp_admin_password',
    LIKED_SONGS: 'mp_liked_songs',   // 点赞歌曲列表（仅本地缓存，不上报服务器）
    THEME_MODE: 'mp_theme_mode',     // 个人主题记忆：system | light | dark（默认 system）
    SHOW_TRANSLATION: 'mp_show_translation', // 个人歌词译文开关（默认显示）
    COVER_TINT: 'mp_cover_tint',
    IMMERSIVE: 'mp_immersive'        // 个人沉浸播放开关（默认关闭，仅本机）
};
