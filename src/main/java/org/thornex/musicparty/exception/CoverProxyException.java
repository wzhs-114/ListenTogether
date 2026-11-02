package org.thornex.musicparty.exception;

import org.springframework.http.HttpStatus;

/**
 * 封面代理的明确 HTTP 错误（未知曲目 / 不可信来源 / 上游失败）。
 * 与 ApiRequestException 统一返回 502 不同，这里保留具体状态码，便于前端区分。
 */
public class CoverProxyException extends RuntimeException {

    private final HttpStatus status;

    public CoverProxyException(HttpStatus status, String message) {
        super(message);
        this.status = status;
    }

    public HttpStatus getStatus() {
        return status;
    }
}
