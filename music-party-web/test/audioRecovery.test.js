import test from 'node:test';
import assert from 'node:assert/strict';

import { createAudioRecovery } from '../src/utils/audioRecovery.js';

const FAST = {
    maxAttempts: 3,
    initialDelayMs: 1000,
    retryDelayMs: 100,
    longRetryDelayMs: 200,
    errorRetryDelayMs: 50,
    verifyMs: 400,
    successWindowMs: 300,
    successAdvanceMs: 100,
    minAdvanceMs: 10,
    backwardResetMs: 500,
    progressGapMs: 100,
    seekGraceMs: 300,
};

function makeController(overrides = {}) {
    return createAudioRecovery({ ...FAST, ...overrides });
}

function run(controller, {
    start = 0,
    end = 3000,
    step = 50,
    currentTimeAt = () => 0,
    paused = false,
    seeking = false,
    onTick = null,
} = {}) {
    const actions = [];
    for (let now = start; now <= end; now += step) {
        const action = controller.tick({
            now,
            currentTimeMs: currentTimeAt(now),
            paused,
            seeking,
            hasTrack: true,
        });
        if (action.type !== 'none') actions.push({ ...action, at: now });
        if (onTick) onTick(now);
    }
    return actions;
}

test('永久挂起时按次数上限重试并最终耗尽', () => {
    const controller = makeController();
    controller.startSession({ now: 0, currentTimeMs: 0 });

    const actions = run(controller, { start: 0, end: 3000, step: 50 });
    assert.deepEqual(actions.map((action) => action.type), ['attempt', 'attempt', 'attempt', 'exhausted']);
    assert.deepEqual(actions.filter((action) => action.type === 'attempt').map((action) => action.attempt), [1, 2, 3]);
    assert.equal(controller.isExhausted(), true);
    assert.equal(controller.attempts(), 3);

    const after = run(controller, { start: 3050, end: 12000, step: 50 });
    assert.deepEqual(after, []);
});

test('短暂正常缓冲不会触发重载；只有无进展达到上限才尝试', () => {
    const controller = makeController({ initialDelayMs: 500 });
    controller.startSession({ now: 0, currentTimeMs: 0 });

    // 500ms 内短暂无进展，在截止时间前恢复前进，不应触发重载。
    const actions = run(controller, {
        start: 0,
        end: 2500,
        step: 50,
        currentTimeAt: (now) => (now < 400 ? 0 : (now - 400)),
    });

    assert.deepEqual(actions, []);
    assert.equal(controller.attempts(), 0);
});

test('重复 waiting 不推迟绝对截止时间', () => {
    const controller = makeController({ initialDelayMs: 500 });
    controller.startSession({ now: 0, currentTimeMs: 0 });

    const actions = [];
    for (let now = 0; now <= 700; now += 50) {
        // 模拟真实路径：每隔 50ms 就有一个 waiting 事件，但没有实际时间前进。
        controller.noteWaiting();
        const action = controller.tick({ now, currentTimeMs: 0, hasTrack: true });
        if (action.type !== 'none') actions.push({ ...action, at: now });
    }

    assert.equal(actions[0]?.type, 'attempt');
    assert.equal(actions[0]?.at, 500);
});

test('canplay/playing 事件本身不算成功；时间不前进会进入下一次尝试', () => {
    const controller = makeController();
    controller.startSession({ now: 0, currentTimeMs: 0 });

    // 第一次 1s 后重载。canplay/playing 由 UI 层收到，但媒体时间仍停在 0。
    const first = [];
    for (let now = 0; now <= 2200; now += 50) {
        const action = controller.tick({ now, currentTimeMs: 0, hasTrack: true });
        if (action.type !== 'none') first.push({ ...action, at: now });
    }

    assert.equal(first.some((action) => action.type === 'success'), false);
    assert.deepEqual(first.map((action) => action.type), ['attempt', 'attempt', 'attempt']);
    assert.equal(controller.attempts(), 3);
});

test('恢复后按新的实际播放位置判定成功，而不是按 seek 跳变本身', () => {
    const controller = makeController({ verifyMs: 600, successWindowMs: 200 });
    controller.startSession({ now: 0, currentTimeMs: 0 });

    let attemptAt = null;
    for (let now = 0; now <= 1000; now += 50) {
        const action = controller.tick({ now, currentTimeMs: 0, hasTrack: true });
        if (action.type === 'attempt') {
            attemptAt = now;
            break;
        }
    }
    assert.equal(attemptAt, 1000);

    // load 后回到 0，随后对齐到房间目标 10s；跳变本身不应算成功。
    controller.noteAlignment({ now: 1050, currentTimeMs: 0 });
    controller.noteAlignment({ now: 1100, currentTimeMs: 10000 });

    const actions = [];
    for (const [now, currentTimeMs] of [
        [1150, 10000],
        [1200, 10000],
        [1250, 10025],
        [1300, 10050],
        [1350, 10075],
        [1400, 10100],
        [1450, 10150],
        [1500, 10200],
    ]) {
        const action = controller.tick({ now, currentTimeMs, hasTrack: true });
        if (action.type !== 'none') actions.push({ ...action, at: now, currentTimeMs });
    }

    const success = actions.find((action) => action.type === 'success');
    assert.ok(success, '应在媒体时间连续前进后判定成功');
    assert.equal(success.currentTimeMs >= 10150, true);
    assert.equal(controller.attempts(), 0);
});

test('暂停时不自动尝试；恢复播放后才重新开始时间看门狗', () => {
    const controller = makeController();
    controller.startSession({ now: 0, currentTimeMs: 0 });

    for (let now = 0; now <= 1200; now += 50) {
        controller.tick({ now, currentTimeMs: 0, paused: false, hasTrack: true });
    }
    assert.equal(controller.attempts(), 1);

    controller.notePaused({ now: 1250, currentTimeMs: 0, paused: true });
    const pausedActions = run(controller, { start: 1250, end: 5000, step: 50, paused: true });
    assert.deepEqual(pausedActions, []);
    assert.equal(controller.attempts(), 1);
});

test('切歌/卸载后旧会话停止，迟到的 error 不会启动旧尝试', () => {
    const controller = makeController();
    controller.startSession({ now: 0, currentTimeMs: 0 });
    run(controller, { start: 0, end: 1200, step: 50 });
    assert.equal(controller.attempts(), 1);

    controller.stopSession();
    controller.noteError({ now: 1300 });
    const stopped = run(controller, { start: 1300, end: 6000, step: 50 });
    assert.deepEqual(stopped, []);
    assert.equal(controller.isActive(), false);

    // 新会话从零开始，旧尝试次数不会继承。
    controller.startSession({ now: 6000, currentTimeMs: 0 });
    assert.equal(controller.attempts(), 0);
    const fresh = run(controller, { start: 6000, end: 6500, step: 50 });
    assert.deepEqual(fresh, []);
});

test('最后一次 verification 中迟到 error 仍必须把 exhausted 通知给 UI', () => {
    const controller = makeController();
    controller.startSession({ now: 0, currentTimeMs: 0 });

    for (let now = 0; now <= 2100; now += 50) {
        controller.tick({ now, currentTimeMs: 0, hasTrack: true });
    }
    assert.equal(controller.attempts(), 3);
    assert.equal(controller.isAttempting(), true);

    controller.noteError({ now: 2200 });
    assert.equal(controller.isExhausted(), true);

    const action = controller.tick({ now: 2250, currentTimeMs: 0, hasTrack: true });
    assert.equal(action.type, 'exhausted');
    assert.equal(controller.tick({ now: 2300, currentTimeMs: 0, hasTrack: true }).type, 'none');
});

test('耗尽后手动重试只重置本机预算并允许一次新的尝试', () => {
    const controller = makeController();
    controller.startSession({ now: 0, currentTimeMs: 0 });
    run(controller, { start: 0, end: 3000, step: 50 });
    assert.equal(controller.isExhausted(), true);

    const accepted = controller.requestManualRetry({ now: 3100, currentTimeMs: 0 });
    assert.equal(accepted, true);
    const actions = run(controller, { start: 3100, end: 3200, step: 50 });
    assert.equal(actions[0]?.type, 'attempt');
    assert.equal(actions[0]?.attempt, 1);
});

test('error 事件后按短延迟安排一次尝试，不立即循环', () => {
    const controller = makeController({ errorRetryDelayMs: 50 });
    controller.startSession({ now: 0, currentTimeMs: 0 });

    controller.noteError({ now: 100 });
    const actions = run(controller, { start: 100, end: 400, step: 50 });
    assert.equal(actions[0]?.type, 'attempt');
    assert.equal(actions[0]?.at, 150);
    assert.equal(controller.attempts(), 1);
});

test('stuck seeking 连续帧不会无限后移截止时间，宽限后仍进入有界恢复', () => {
    const controller = makeController({ initialDelayMs: 800, seekGraceMs: 300 });
    controller.startSession({ now: 0, currentTimeMs: 0 });

    const actions = [];
    for (let now = 0; now <= 1600; now += 50) {
        const action = controller.tick({ now, currentTimeMs: 0, seeking: true, hasTrack: true });
        if (action.type !== 'none') actions.push({ ...action, at: now });
    }

    // 旧实现会每 50ms 重置一次 lastProgressAt，永远到不了 800ms；
    // 新实现首帧固定 seekStartedAt，应在初始截止时间进入第一次尝试。
    assert.equal(actions[0]?.type, 'attempt');
    assert.equal(actions[0]?.at, 800);
    // 后续仍受 3 次预算约束，不会每 200ms 无限重载。
    assert.equal(controller.attempts() >= 1, true);
    assert.equal(controller.attempts() <= 3, true);
});

test('正常短 seek 不重载；seek 结束后重新从零开始无进展计时', () => {
    const controller = makeController({ initialDelayMs: 800, seekGraceMs: 300 });
    controller.startSession({ now: 0, currentTimeMs: 0 });

    const duringSeek = [];
    for (let now = 0; now <= 250; now += 50) {
        const action = controller.tick({ now, currentTimeMs: 0, seeking: true, hasTrack: true });
        if (action.type !== 'none') duringSeek.push({ ...action, at: now });
    }
    assert.deepEqual(duringSeek, []);

    const afterSeek = [];
    for (let now = 300; now <= 1200; now += 50) {
        const action = controller.tick({ now, currentTimeMs: 0, seeking: false, hasTrack: true });
        if (action.type !== 'none') afterSeek.push({ ...action, at: now });
    }

    assert.equal(afterSeek[0]?.type, 'attempt');
    // 下一 tick（300ms）才观察到 seeking=false，800ms 后进入第一次尝试。
    assert.equal(afterSeek[0]?.at, 1100);
});

test('1 秒后台 tick 下，连续真实前进仍能 success 并清空预算', () => {
    const controller = makeController({
        initialDelayMs: 500,
        verifyMs: 4000,
        successWindowMs: 1500,
        successAdvanceMs: 500,
        progressGapMs: 2500,
    });
    controller.startSession({ now: 0, currentTimeMs: 0 });

    const first = controller.tick({ now: 0, currentTimeMs: 0, hasTrack: true });
    assert.equal(first.type, 'none');
    const attempt = controller.tick({ now: 500, currentTimeMs: 0, hasTrack: true });
    assert.equal(attempt.type, 'attempt');

    const actions = [];
    for (const [now, currentTimeMs] of [
        [1000, 1000],
        [2000, 2000],
        [3000, 3000],
    ]) {
        const action = controller.tick({ now, currentTimeMs, hasTrack: true });
        if (action.type !== 'none') actions.push({ ...action, at: now });
    }

    assert.equal(actions[0]?.type, 'success');
    assert.equal(controller.attempts(), 0);
    assert.equal(controller.isExhausted(), false);
});

test('耗尽后媒体实际恢复前进也会自动清除失败并重置预算', () => {
    const controller = makeController();
    controller.startSession({ now: 0, currentTimeMs: 0 });
    run(controller, { start: 0, end: 3000, step: 50 });
    assert.equal(controller.isExhausted(), true);

    const actions = [];
    for (let now = 3100; now <= 3600; now += 50) {
        const currentTimeMs = 100 + (now - 3100) * 0.3;
        const action = controller.tick({ now, currentTimeMs, hasTrack: true });
        if (action.type !== 'none') actions.push({ ...action, at: now });
    }

    assert.equal(actions.some((action) => action.type === 'success'), true);
    assert.equal(controller.isExhausted(), false);
    assert.equal(controller.attempts(), 0);
});
