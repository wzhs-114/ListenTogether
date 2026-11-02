package org.thornex.musicparty.dto;

/**
 * 双轨歌词响应。JSON 契约为
 * {"original":"...","translated":"...","instrumental":false}。
 * 没有歌词时 original/translated 为空字符串（不使用 null，避免前端判空分支）；
 * instrumental 表示纯音乐（网易 nolyric=true），未知/空/B 站等来源一律 false。
 */
public record LyricsResponse(String original, String translated, boolean instrumental) {

    public static final LyricsResponse EMPTY = new LyricsResponse("", "");

    public LyricsResponse {
        if (original == null) original = "";
        if (translated == null) translated = "";
    }

    /** 兼容原有 2 参数调用方/测试：默认非纯音乐。 */
    public LyricsResponse(String original, String translated) {
        this(original, translated, false);
    }
}
