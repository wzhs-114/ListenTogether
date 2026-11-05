// src/utils/audioRecovery.js
//
// 本机媒体恢复策略：只看实际播放时间是否前进，事件（canplay/playing/play resolve）
// 只作为“可以尝试播放”的信号，不作为恢复成功依据。纯逻辑，便于 node:test 覆盖。

export const DEFAULT_AUDIO_RECOVERY = Object.freeze({
    maxAttempts: 3,
    initialDelayMs: 8000,       // 首次重载前允许的无进展时间
    retryDelayMs: 3000,         // 第 1 次失败后到第 2 次尝试的间隔
    longRetryDelayMs: 6000,     // 第 2 次失败后到第 3 次尝试的间隔
    errorRetryDelayMs: 1500,    // error 事件后的短等待
    verifyMs: 4000,             // 每次 load 后给实际起播留出的观察窗
    successWindowMs: 1500,      // “连续前进”的观察窗口
    successAdvanceMs: 500,      // 窗口内至少前进的媒体时间
    minAdvanceMs: 50,           // 单次采样被判为“前进”的最小步长
    backwardResetMs: 1000,      // currentTime 回退超过该值视为 load/seek 重置
    // 后台标签页的 200ms tick 会被节流到约 1s；600ms 会让每次 tick 都重置
    // success 累计，导致真实恢复后永远不 success。必须大于 1s 的调度间隔。
    progressGapMs: 2500,
    // seeking=true 的连续帧只允许重置一次截止时间；超过这个宽限仍无进展
    // 必须落回原有有界重试，避免 Range 卡死无限延期。
    seekGraceMs: 8000,
});

const NONE = Object.freeze({ type: 'none' });

function normalizeConfig(options) {
    const config = { ...DEFAULT_AUDIO_RECOVERY, ...(options || {}) };
    for (const key of [
        'maxAttempts', 'initialDelayMs', 'retryDelayMs', 'longRetryDelayMs',
        'errorRetryDelayMs', 'verifyMs', 'successWindowMs', 'successAdvanceMs',
        'minAdvanceMs', 'backwardResetMs', 'progressGapMs', 'seekGraceMs'
    ]) {
        const value = Number(config[key]);
        config[key] = Number.isFinite(value) && value >= 0 ? value : DEFAULT_AUDIO_RECOVERY[key];
    }
    config.maxAttempts = Math.max(1, Math.floor(config.maxAttempts));
    return config;
}

function retryDelayFor(config, attempts) {
    return attempts >= 2 ? config.longRetryDelayMs : config.retryDelayMs;
}

function toMs(value) {
    const number = Number(value);
    return Number.isFinite(number) && number > 0 ? number : 0;
}

export function createAudioRecovery(options = {}) {
    const config = normalizeConfig(options);
    let state = null;

    const startSession = ({ now = Date.now(), currentTimeMs = 0 } = {}) => {
        const currentMs = toMs(currentTimeMs);
        state = {
            active: true,
            paused: false,
            ended: false,
            seeking: false,
            seekStartedAt: 0,
            failureNotified: false,
            phase: 'watching', // watching | verifying | exhausted | ended | stopped
            attempts: 0,
            attemptStartedAt: 0,
            attemptStartMs: currentMs,
            verifyUntil: 0,
            nextAttemptAt: 0,
            lastProgressAt: now,
            lastCurrentTimeMs: currentMs,
            lastAdvanceAt: now,
            progressAnchorAt: 0,
            progressAnchorMs: currentMs,
            failureReason: ''
        };
        return state;
    };

    const stopSession = () => {
        if (!state) return;
        state.active = false;
        state.phase = 'stopped';
        state.nextAttemptAt = 0;
    };

    const isActive = () => !!state?.active;
    const isAttempting = () => !!state?.active && state.phase === 'verifying';
    const isExhausted = () => !!state?.active && state.phase === 'exhausted';
    const attempts = () => state?.attempts || 0;
    const getSnapshot = () => (state ? { ...state } : null);

    const resetProgressAnchor = (now, currentMs) => {
        if (!state) return;
        state.lastProgressAt = now;
        state.lastCurrentTimeMs = currentMs;
        state.lastAdvanceAt = now;
        state.progressAnchorAt = 0;
        state.progressAnchorMs = currentMs;
    };

    const noteWaiting = () => {
        // 故意不重置任何截止时间。waiting 可能每 200ms 重复出现，
        // 若在这里重排 8 秒计时器，真实卡死会被无限推迟。
    };

    const notePaused = ({ now = Date.now(), currentTimeMs = 0, paused = true } = {}) => {
        if (!state?.active) return;
        const currentMs = toMs(currentTimeMs);
        state.paused = !!paused;
        state.seeking = false;
        if (paused) {
            if (state.phase === 'verifying') state.phase = 'watching';
            state.nextAttemptAt = 0;
            resetProgressAnchor(now, currentMs);
        } else {
            if (state.phase !== 'exhausted' && state.phase !== 'ended' && state.phase !== 'stopped') {
                state.phase = 'watching';
            }
            state.nextAttemptAt = 0;
            resetProgressAnchor(now, currentMs);
        }
    };

    const noteSeeking = ({ now = Date.now(), currentTimeMs = 0, seeking = true } = {}) => {
        if (!state?.active) return;
        const currentMs = toMs(currentTimeMs);

        if (seeking) {
            if (!state.seeking) {
                // 连续 seek 只在这里建立一次截止时间；后续 200ms tick 不得再后移。
                state.seeking = true;
                state.seekStartedAt = now;
                state.lastProgressAt = now;
                state.lastCurrentTimeMs = currentMs;
                state.lastAdvanceAt = now;
                state.progressAnchorAt = 0;
                state.progressAnchorMs = currentMs;
                state.nextAttemptAt = 0;
                if (state.phase === 'verifying') {
                    // 短 seek 不误判 load 失败；但只延长一次，由 seek 起始时间约束总宽限。
                    state.verifyUntil = now + config.verifyMs;
                }
            } else {
                // 只跟踪位置，不重置 lastProgressAt / verifyUntil / seekStartedAt。
                state.lastCurrentTimeMs = currentMs;
            }
            return;
        }

        state.seeking = false;
        state.seekStartedAt = 0;
        state.nextAttemptAt = 0;
        resetProgressAnchor(now, currentMs);
        if (state.phase === 'verifying') {
            // seeked 后重新给一个完整观察窗，但总时间仍受 verify/attempts 限制。
            state.verifyUntil = now + config.verifyMs;
        }
    };

    const noteReloadStarted = ({ now = Date.now(), currentTimeMs = 0 } = {}) => {
        if (!state?.active) return;
        // load() 会中止 seek；不要让上一轮 stuck seeking 的 grace 继续生效。
        state.seeking = false;
        state.seekStartedAt = 0;
        resetProgressAnchor(now, toMs(currentTimeMs));
        if (state.phase === 'verifying') {
            state.verifyUntil = now + config.verifyMs;
        }
    };

    const noteEnded = ({ now = Date.now() } = {}) => {
        if (!state?.active) return;
        state.ended = true;
        state.phase = 'ended';
        state.nextAttemptAt = 0;
        state.lastProgressAt = now;
    };

    const noteAlignment = ({ now = Date.now(), currentTimeMs = 0 } = {}) => {
        if (!state?.active) return;
        const currentMs = toMs(currentTimeMs);
        state.attemptStartMs = currentMs;
        resetProgressAnchor(now, currentMs);
        if (state.phase === 'verifying') {
            state.verifyUntil = now + config.verifyMs;
        }
    };

    const noteError = ({ now = Date.now() } = {}) => {
        if (!state?.active || state.paused || state.ended) return;
        if (state.phase === 'exhausted' || state.phase === 'stopped') return;
        if (state.phase === 'verifying') {
            if (state.attempts >= config.maxAttempts) {
                state.phase = 'exhausted';
                state.failureReason = 'error';
            } else {
                state.phase = 'watching';
                state.nextAttemptAt = now + retryDelayFor(config, state.attempts);
            }
            return;
        }
        const scheduled = now + config.errorRetryDelayMs;
        state.nextAttemptAt = state.nextAttemptAt ? Math.min(state.nextAttemptAt, scheduled) : scheduled;
    };

    const requestManualRetry = ({ now = Date.now(), currentTimeMs = 0 } = {}) => {
        if (!state?.active) return false;
        state.attempts = 0;
        state.phase = 'watching';
        state.paused = false;
        state.ended = false;
        state.seeking = false;
        state.failureReason = '';
        state.failureNotified = false;
        state.nextAttemptAt = now;
        state.verifyUntil = 0;
        resetProgressAnchor(now, toMs(currentTimeMs));
        return true;
    };

    const forceFailure = (reason = 'manual') => {
        if (!state?.active) return;
        state.phase = 'exhausted';
        state.failureReason = reason;
        state.failureNotified = true;
        state.nextAttemptAt = 0;
    };

    const tick = ({
        now = Date.now(),
        currentTimeMs = 0,
        paused = false,
        seeking = false,
        hasTrack = true
    } = {}) => {
        if (!state?.active || !hasTrack || state.ended || state.phase === 'stopped') return NONE;
        if (paused) {
            notePaused({ now, currentTimeMs, paused: true });
            return NONE;
        }
        if (state.paused) state.paused = false;

        const currentMs = toMs(currentTimeMs);
        if (seeking) {
            if (!state.seeking) {
                noteSeeking({ now, currentTimeMs, seeking: true });
                return NONE;
            }
            // 连续 seek 帧只更新位置；截止时间由 seekStartedAt 固定。
            state.lastCurrentTimeMs = currentMs;
            if (now - state.seekStartedAt < config.seekGraceMs) return NONE;
            // 宽限用完仍然 seeking：继续走有界恢复，避免 Range 卡死永久缓冲。
        } else if (state.seeking) {
            noteSeeking({ now, currentTimeMs, seeking: false });
        }

        const previousMs = state.lastCurrentTimeMs;

        if (currentMs + config.backwardResetMs < previousMs) {
            // load / seek 把时间拉回 0：不是播放进展，只把基线移到新位置。
            state.lastCurrentTimeMs = currentMs;
            state.progressAnchorAt = 0;
            state.progressAnchorMs = currentMs;
            state.lastAdvanceAt = now;
        } else if (currentMs > previousMs + config.minAdvanceMs) {
            // 只按“连续的实际前进”累计 success；不能用墙钟间隔重置，
            // 否则后台 1s tick 每次都会被判成“间隔太长”，永远无法 success。
            if (!state.progressAnchorAt) {
                state.progressAnchorAt = now;
                state.progressAnchorMs = currentMs;
            }
            state.lastAdvanceAt = now;
            state.lastProgressAt = now;
            state.lastCurrentTimeMs = currentMs;
            // 只要真的开始前进，就取消尚未到期的下一次重载；连续前进会走 success 判定。
            state.nextAttemptAt = 0;

            // 恢复成功后仍继续用实际时间判断；若媒体随后自然恢复（例如网络恢复、
            // 用户点播放），即使已经 exhausted，也允许一次真实的 success 清除错误。
            if (state.attempts > 0 || state.phase === 'exhausted') {
                const heldLongEnough = now - state.progressAnchorAt >= config.successWindowMs;
                const advancedEnough = currentMs - state.progressAnchorMs >= config.successAdvanceMs;
                if (heldLongEnough && advancedEnough) {
                    state.attempts = 0;
                    state.phase = 'watching';
                    state.failureReason = '';
                    state.failureNotified = false;
                    state.nextAttemptAt = 0;
                    state.progressAnchorAt = 0;
                    return { type: 'success', attempts: 0 };
                }
            }
        } else if (now - state.lastAdvanceAt > config.progressGapMs) {
            // 长时间没有前进时再清空连续前进窗口；不再因为“两次 tick 间隔超过
            // 600ms”而每帧重置，否则后台 1s tick 永远不能 success。
            state.progressAnchorAt = 0;
        }

        if (state.phase === 'verifying') {
            if (now < state.verifyUntil) return NONE;
            if (state.attempts >= config.maxAttempts) {
                state.phase = 'exhausted';
                state.failureReason = 'verify-timeout';
                state.failureNotified = true;
                return { type: 'exhausted', attempts: state.attempts };
            }
            state.phase = 'watching';
            state.nextAttemptAt = now + retryDelayFor(config, state.attempts);
            return NONE;
        }

        if (state.phase === 'exhausted') {
            if (state.failureNotified) return NONE;
            // error 在 verification 中提前把 phase 设为 exhausted 时，
            // 仍然必须把 failed 通知给 UI，否则会永久停在 buffering。
            state.failureNotified = true;
            return { type: 'exhausted', attempts: state.attempts };
        }

        if (state.attempts >= config.maxAttempts) {
            state.phase = 'exhausted';
            state.failureReason = 'attempts';
            state.failureNotified = true;
            return { type: 'exhausted', attempts: state.attempts };
        }

        const due = state.nextAttemptAt
            ? now >= state.nextAttemptAt
            : (state.attempts === 0
                ? now - state.lastProgressAt >= config.initialDelayMs
                : now - state.lastProgressAt >= retryDelayFor(config, state.attempts));

        if (!due) return NONE;

        state.attempts += 1;
        state.phase = 'verifying';
        state.attemptStartedAt = now;
        state.attemptStartMs = currentMs;
        state.verifyUntil = now + config.verifyMs;
        state.nextAttemptAt = 0;
        state.progressAnchorAt = 0;
        state.progressAnchorMs = currentMs;
        state.lastAdvanceAt = now;
        state.lastProgressAt = now;
        state.lastCurrentTimeMs = currentMs;
        return {
            type: 'attempt',
            attempt: state.attempts,
            reason: state.attempts === 1 ? 'stall' : 'retry'
        };
    };

    return {
        config,
        startSession,
        stopSession,
        isActive,
        isAttempting,
        isExhausted,
        attempts,
        getSnapshot,
        noteWaiting,
        notePaused,
        noteSeeking,
        noteReloadStarted,
        noteEnded,
        noteAlignment,
        noteError,
        requestManualRetry,
        forceFailure,
        tick
    };
}
