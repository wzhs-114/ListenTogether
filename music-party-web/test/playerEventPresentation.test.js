import test from 'node:test';
import assert from 'node:assert/strict';
import { isRenameFailureEvent, queueFailurePresentation, roomEventToast } from '../src/utils/playerEventPresentation.js';

test('a failed queue row shows the short reason, with the full explanation on hover', () => {
    assert.deepEqual(queueFailurePresentation({
        status: 'FAILED', failureReason: 'B站风控拦截', failureDetail: '触发 B 站接口风控，请稍后再试或检查房主登录状态'
    }), { label: '加载失败 · B站风控拦截', title: '触发 B 站接口风控，请稍后再试或检查房主登录状态' });
    assert.deepEqual(queueFailurePresentation({ status: 'FAILED' }), { label: '加载失败', title: '加载失败' });
    for (const status of ['DOWNLOADING', 'PENDING', 'READY']) {
        assert.equal(queueFailurePresentation({ status, failureReason: '稿件不可用' }), null);
    }
});

test('load failures use the room message, a Chinese headline and a longer timeout', () => {
    const event = { action: 'ERROR_LOAD', type: 'ERROR', message: '《Taken》自动重试后仍加载失败：B 站音源网络超时或连接中断' };
    assert.equal(isRenameFailureEvent(event), false);
    assert.equal(isRenameFailureEvent({ action: 'RENAME_FAILED' }), true);
    assert.deepEqual(roomEventToast(event, '系统'), {
        title: '音源加载失败', message: event.message, type: 'error', duration: 4500
    });
    assert.deepEqual(roomEventToast({ action: 'SYSTEM_MESSAGE', type: 'WARN', payload: '房间已更新' }, '系统'), {
        title: '系统提示', message: '房间已更新', type: 'warning', duration: 3000
    });
});
