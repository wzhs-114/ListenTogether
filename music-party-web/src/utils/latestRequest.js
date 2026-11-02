// src/utils/latestRequest.js
//
// 极简“只接受最新一次请求”的令牌守卫。
// 用于歌词等异步请求：切歌/换源后，旧请求晚到的响应必须被丢弃，避免污染当前歌词。
export function createLatestRequest() {
    let current = 0;

    return {
        /** 开始一次新请求，返回本次请求令牌；此前未完成的请求自动失效。 */
        begin() {
            current += 1;
            return current;
        },
        /** 当前令牌是否仍是最新请求。 */
        isCurrent(token) {
            return token === current;
        },
        /** 主动作废所有在途请求（例如清空当前歌曲时）。 */
        invalidate() {
            current += 1;
            return current;
        },
        get current() {
            return current;
        }
    };
}
