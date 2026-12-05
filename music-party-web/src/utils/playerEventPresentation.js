const toastTypes = { error: 'error', warn: 'warning', success: 'success' };
const toastTitles = { ERROR_LOAD: '音源加载失败', SYSTEM_MESSAGE: '系统提示', MODE_CHANGE: '播放模式' };

export function roomEventToast(event, userName) {
    const loadFailed = event.action === 'ERROR_LOAD';
    return {
        title: toastTitles[event.action] ?? event.action,
        message: event.message || event.payload || `${userName} ${event.action}`,
        type: loadFailed ? 'error' : toastTypes[event.type?.toLowerCase()] || 'info',
        duration: loadFailed ? 4500 : 3000
    };
}

export function isRenameFailureEvent(event) {
    return event.action === 'RENAME_FAILED' || (event.action === 'SYSTEM_MESSAGE' && event.type === 'ERROR'
        && (event.message?.includes('taken') || event.message?.includes('占用')));
}

export function queueFailurePresentation(item) {
    if (item.status !== 'FAILED') return null;
    const label = item.failureReason ? `加载失败 · ${item.failureReason}` : '加载失败';
    return { label, title: item.failureDetail || label };
}
