// src/api/localAccount.js
//
// 本机整合版 Go gateway 提供的个人网易云账号接口。
// 关键约束：
//   - 使用独立 fetch client，不经过带管理员/房间凭据的 axios 实例；
//   - 只请求同源绝对 /local-account 路径，携带 same-origin cookie；
//   - 不发送 X-Admin-Password / room-password 等房间或管理员凭据。
import { PERSONAL_UNAVAILABLE_MESSAGE } from '../utils/personal.js';

const BASE = '/local-account';

export class LocalAccountError extends Error {
    constructor(message, status, data) {
        super(message || '网易云账号接口失败');
        this.name = 'LocalAccountError';
        this.status = status;
        this.data = data;
    }
}

async function request(path, { method = 'GET', body } = {}) {
    let response;
    try {
        response = await fetch(`${BASE}${path}`, {
            method,
            credentials: 'same-origin',
            headers: body !== undefined ? { 'Content-Type': 'application/json' } : undefined,
            body: body !== undefined ? JSON.stringify(body) : undefined
        });
    } catch (e) {
        throw new LocalAccountError('网易云账号服务连接失败', 0, null);
    }

    let data = null;
    try {
        data = await response.json();
    } catch (e) {
        data = null;
    }

    if (!response.ok) {
        const message = response.status === 404
            ? PERSONAL_UNAVAILABLE_MESSAGE
            : (data?.message || '网易云账号操作失败');
        throw new LocalAccountError(message, response.status, data);
    }
    return data;
}

export const localAccountApi = {
    status: () => request('/status'),
    startQr: () => request('/qr/start', { method: 'POST' }),
    pollQr: () => request('/qr/poll', { method: 'POST' }),
    cancelQr: () => request('/qr/cancel', { method: 'POST' }),
    logout: () => request('/logout', { method: 'POST' }),
    getLike: (id) => request(`/like?id=${encodeURIComponent(String(id))}`),
    setLike: (id, liked) => request('/like', { method: 'POST', body: { id: String(id), liked: !!liked } })
};
