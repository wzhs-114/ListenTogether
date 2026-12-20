import { defineStore } from 'pinia';
import { ref, computed } from 'vue';
import { STORAGE_KEYS } from '../constants/keys';
import {
    migrateRoomNicknameIfNeeded,
    resolveRoomConnectNickname
} from '../utils/preferredNickname.js';

const generateToken = () => {
    return 'xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx'.replace(/[xy]/g, function(c) {
        var r = Math.random() * 16 | 0, v = c == 'x' ? r : (r & 0x3 | 0x8);
        return v.toString(16);
    });
}

let storedToken = localStorage.getItem(STORAGE_KEYS.TOKEN);
if (!storedToken) {
    storedToken = generateToken();
    localStorage.setItem(STORAGE_KEYS.TOKEN, storedToken);
}
const userToken = ref(storedToken);

const storageName = localStorage.getItem(STORAGE_KEYS.USERNAME);
const currentUser = ref({
    name: storageName || '游客',
    sessionId: ''
});

export const useUserStore = defineStore('user', () => {
    const roomMembers = ref([]);
    const onlineUsers = computed(() => roomMembers.value.filter(user => !user.reconnecting));
    const reconnectingCount = computed(() => roomMembers.value.length - onlineUsers.value.length);

    const isAuthPassed = ref(false);

    // 启动时：严格从 LocalStorage 读取，默认值只在这里设定一次
    const storageName = localStorage.getItem('mp_username');
    const currentUser = ref({
        name: storageName || '游客',
        sessionId: ''
    });

    const bindings = ref(JSON.parse(localStorage.getItem(STORAGE_KEYS.BINDINGS) || '{}'));
    // 全局状态：控制改名弹窗显示
    const showNameModal = ref(false);

    // 改名失败原因：在弹窗内展示（弹窗背板会模糊背景 toast，所以不走 toast）
    const renameError = ref('');

    const onNameSetCallback = ref(null);

    const isGuest = ref(!storageName);

    // 新房间连接前最多等待这么久获取本机共享首选昵称；失败/普通网页按游客继续。
    const CONNECT_NICKNAME_TIMEOUT_MS = 1500;

    /**
     * 房间连接使用的昵称：
     * - 本房间已有确认名（含服务器去重后缀）时原样沿用，绝不覆盖；
     * - 新房间没有本地名时，才向本机整合版网关取共享首选名。
     * 普通浏览器或网关不可用时返回空字符串，调用方仍以游客身份连接。
     */
    const resolveConnectName = () => resolveRoomConnectNickname({
        storage: localStorage,
        timeoutMs: CONNECT_NICKNAME_TIMEOUT_MS
    });

    // 旧版本用户首次进入已有名字的整合版房间时，把该名字迁移为共享首选名。
    // 非阻塞、静默失败；只有共享槽为空且写入成功才生效。
    if (typeof localStorage !== 'undefined') {
        void migrateRoomNicknameIfNeeded({
            storage: localStorage,
            timeoutMs: CONNECT_NICKNAME_TIMEOUT_MS
        });
    }

    // 核心方法：将 SessionID 翻译成名字
    const resolveName = (id, fallbackName) => {
        if (!id) return 'Unknown';
        if (id === 'ADMIN') return 'AUTO_DJ';

        // 如果 ID 是我自己 (比较 Token)
        if (id === userToken.value) return currentUser.value.name;

        // 否则去在线列表里找 (通过 u.token 匹配)
        const u = roomMembers.value.find(u => u.token === id);

        return u ? u.name : (fallbackName || 'Unknown Agent');
    };

    /**
     * 2. 初始化用户身份 (来自 /app/user/me)
     * 逻辑：对比服务器认为的名字 (serverName) 和我本地存储的名字
     * serverIsGuest: 后端返回的当前是否为游客状态
     */
    const initUser = (sessionId, serverName, serverIsGuest) => {
        currentUser.value.sessionId = sessionId;

        // 1. 同步名字
        if (serverName) {
            currentUser.value.name = serverName;
        }

        // 2. 同步身份状态 (以服务端为准)
        if (serverIsGuest !== undefined) {
            // 状态变更检测: Guest -> User (转正)
            if (isGuest.value && !serverIsGuest) {
                console.log("Identity upgraded to User");
                isGuest.value = false;
                localStorage.setItem(STORAGE_KEYS.USERNAME, serverName);
                showNameModal.value = false; // 成功改名后自动关闭弹窗

                // 执行待办回调 (如打开搜索框)
                if (onNameSetCallback.value) {
                    onNameSetCallback.value();
                    onNameSetCallback.value = null;
                }
            }
            // 状态变更检测: User -> Guest (降级/重置)
            else if (!isGuest.value && serverIsGuest) {
                console.log("Identity degraded to Guest");
                isGuest.value = true;
                localStorage.removeItem(STORAGE_KEYS.USERNAME);
            }
        }

        // 3. 如果是正式用户，确保本地存储名字与服务端一致 (处理去重后缀)
        if (!isGuest.value && serverName) {
            localStorage.setItem(STORAGE_KEYS.USERNAME, serverName);
        }

        return false;
    };

    const setOnlineUsers = (users, reconnecting = roomMembers.value.filter(user => user.reconnecting)) => {
        // 保持原有头像和抽屉行的位置，原会话回来时就地更新。
        const next = new Map(users.map(user => [user.token, user]));
        for (const user of reconnecting) {
            if (!next.has(user.token)) next.set(user.token, { ...user, reconnecting: true });
        }
        const ordered = [];
        for (const { token } of roomMembers.value) {
            if (next.has(token)) ordered.push(next.get(token));
            next.delete(token);
        }
        roomMembers.value = [...ordered, ...next.values()];
    };

    const updateBinding = (platform, accountId) => {
        bindings.value[platform] = accountId;
        localStorage.setItem(STORAGE_KEYS.BINDINGS, JSON.stringify(bindings.value));
    };

    // 废弃: 不再直接修改本地状态，改为等待 initUser 的后端回调
    const saveName = (newName) => {
        // Logic moved to initUser response handling
    }

    const setPostNameAction = (fn) => {
        onNameSetCallback.value = fn;
    }

    const resetAuthentication = () => {
        isAuthPassed.value = false;
        localStorage.removeItem(STORAGE_KEYS.ROOM_PASSWORD);// 清除本地保存的旧密码
    };

    return {
        onlineUsers,
        roomMembers,
        reconnectingCount,
        currentUser,
        bindings,
        initUser,
        setOnlineUsers,
        updateBinding,
        saveName,
        isGuest,
        showNameModal,
        renameError,
        resolveName,
        userToken,
        setPostNameAction,
        isAuthPassed,
        resetAuthentication,
        resolveConnectName
    };
});
