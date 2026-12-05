package org.thornex.musicparty.exception;

import org.springframework.web.reactive.function.client.WebClientRequestException;
import org.springframework.web.reactive.function.client.WebClientResponseException;
import reactor.netty.http.client.PrematureCloseException;

import java.net.SocketException;
import java.net.SocketTimeoutException;
import java.util.Locale;
import java.util.concurrent.TimeoutException;

/** The only provider failure details suitable for a public room event. */
public enum BilibiliLoadFailure {
    RIGHTS("版权或地区受限", "可能因版权、大会员或地区受限"),
    PAID("付费或充电专属", "该视频需要付费或充电才能播放"),
    UNAVAILABLE("稿件不可用", "稿件已失效或不可访问"),
    RISK_CONTROL("B站风控拦截", "触发 B 站接口风控，请稍后再试或检查房主登录状态"),
    NETWORK("音源连接中断", "B 站音源网络超时或连接中断"),
    RESOLUTION("音源解析失败", "音源解析失败，请稍后重试");

    private final String label;
    private final String explanation;

    BilibiliLoadFailure(String label, String explanation) {
        this.label = label;
        this.explanation = explanation;
    }

    public String label() { return label; }
    public String explanation() { return explanation; }
    public boolean canRetry() { return this != PAID && this != UNAVAILABLE; }

    public static ApiRequestException apiError(int code) {
        return (switch (code) {
            case -10403 -> RIGHTS;
            case 87007 -> PAID;
            case -404, -400, 62002, 62004 -> UNAVAILABLE;
            case -412, -352 -> RISK_CONTROL;
            default -> RESOLUTION;
        }).exception();
    }

    public ApiRequestException exception() {
        return new ClassifiedException(this);
    }

    public static BilibiliLoadFailure classify(Throwable error) {
        for (Throwable cause = error; cause != null; cause = cause.getCause()) {
            if (cause instanceof ClassifiedException known) return known.failure;
            if (cause instanceof WebClientResponseException response) {
                if (response.getStatusCode().value() == 412) return RISK_CONTROL;
                if (response.getStatusCode().is5xxServerError() || response.getStatusCode().value() == 403) return NETWORK;
            }
            if (cause instanceof WebClientRequestException || cause instanceof TimeoutException
                    || cause instanceof io.netty.handler.timeout.TimeoutException
                    || cause instanceof SocketException || cause instanceof SocketTimeoutException
                    || cause instanceof PrematureCloseException) return NETWORK;
            String message = String.valueOf(cause.getMessage()).toLowerCase(Locale.ROOT);
            if (message.contains("riskcontrol") || message.contains("风控")) return RISK_CONTROL;
            if (message.contains("econnreset") || message.contains("timed out") || message.contains("超时")) return NETWORK;
        }
        return RESOLUTION;
    }

    private static final class ClassifiedException extends ApiRequestException {
        private final BilibiliLoadFailure failure;

        private ClassifiedException(BilibiliLoadFailure failure) {
            super(failure.explanation());
            this.failure = failure;
        }
    }
}
