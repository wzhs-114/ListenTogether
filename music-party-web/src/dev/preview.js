// src/dev/preview.js
//
// 显式开发预览入口（仅 import.meta.env.DEV 下被 main.js 动态导入）：
//   /?preview=fixtures                 合成歌曲 + 红封面 + 双语歌词（暂停在 42s，便于截图）
//   /?preview=fixtures&sample=green    绿色封面样例
//   /?preview=fixtures&sample=gray     灰色封面样例
//   /?preview=fixtures&sample=none     无封面（演示主题默认色回退）
//   /?preview=fixtures&theme=dark      直接在深色主题下打开（写入个人主题记忆）
//   /?preview=fixtures&settings=personal|room  直接打开设置面板对应页
//   /?preview=fixtures&adminPreview=1  仅用于截图：把房间页展示为“已验证”外观（不伪造服务器校验）
//   /?preview=fixtures&playing=1       让进度随时间前进（默认暂停，截图稳定）
//
// 该模块只在显式参数下执行，默认真实页面完全不受影响。
import { getDevPreviewParams } from '../utils/devPreview';
import { useUserStore } from '../stores/user';
import { usePlayerStore } from '../stores/player';
import { useChatStore } from '../stores/chat';
import { useAdminStore } from '../stores/admin';
import { useSettingsStore } from '../stores/settings';
import { musicApi } from '../api/music';
import { buildFixtureSet } from './previewFixtures';

export function maybeBootDevPreview(pinia) {
    const params = getDevPreviewParams();
    if (!params) return null;

    const sample = (params.get('sample') || 'red').toLowerCase();
    const playing = params.get('playing') === '1';
    const requestedPosition = Number(params.get('position'));
    const position = Number.isFinite(requestedPosition) && requestedPosition > 0 ? requestedPosition : 42000;
    const theme = params.get('theme');

    const userStore = useUserStore(pinia);
    const playerStore = usePlayerStore(pinia);
    const chatStore = useChatStore(pinia);
    const adminStore = useAdminStore(pinia);
    const settings = useSettingsStore(pinia);

    if (theme === 'light' || theme === 'dark') {
        settings.setThemeMode(theme);
    }

    // 避免首次进入教程浮层遮挡截图（仅本机 dev 页面）
    try {
        localStorage.setItem('mp_tutorial_done_v1', 'true');
    } catch (e) {
        // 隐私模式下忽略
    }

    const fixture = buildFixtureSet(sample, userStore.userToken);

    // 身份：跳过房间密码与“CONNECT”启动页，直接进入主界面
    userStore.isGuest = false;
    userStore.currentUser.name = '预览听众';
    userStore.currentUser.sessionId = 'fixture-session';
    userStore.isAuthPassed = true;

    // 歌词：拦截新版结构化接口，返回合成原文/译文；可用 &lyrics=empty|instrumental|error 查看状态
    const lyricMode = (params.get('lyrics') || 'normal').toLowerCase();
    musicApi.getLyrics = async () => {
        if (lyricMode === 'empty') {
            return { original: '', translated: '', instrumental: false };
        }
        if (lyricMode === 'instrumental') {
            return { original: '', translated: '', instrumental: true };
        }
        if (lyricMode === 'error') {
            throw new Error('fixture lyrics failure');
        }
        return {
            original: fixture.lyricOriginal,
            translated: fixture.lyricTranslation,
            instrumental: false
        };
    };

    playerStore.syncState({
        nowPlaying: { ...fixture.nowPlaying, currentPosition: position },
        queue: fixture.queue,
        isPaused: !playing,
        playMode: 'SEQUENTIAL',
        isPauseLocked: false,
        isSkipLocked: false,
        isPlayModeLocked: false,
        isSeekLocked: true,
        canPrevious: true,
        previousVotes: 0,
        seekRevision: 0,
        playbackId: 'fixture-playback-1',
        isLoading: false,
        isVoteSkipEnabled: false,
        onlineUsers: fixture.users,
        config: {
            ...playerStore.config,
            voteSkipEnabled: false
        }
    });
    playerStore.connected = true;
    playerStore.localProgress = position;

    chatStore.setHistory(fixture.chatMessages);
    if (params.get('chat') === 'open') {
        chatStore.isOpen = true;
    }

    if (params.get('adminPreview') === '1') {
        // 仅视觉效果：不写入密码、不代表服务器校验通过
        adminStore.isVerified = true;
    }

    const openTab = params.get('settings');
    if (openTab === 'personal' || openTab === 'room') {
        settings.openSettings(openTab);
    }

    console.info('[dev-preview] fixtures active', {
        sample,
        playing,
        theme: settings.themeMode,
        settings: openTab || '(closed)',
        lyrics: lyricMode,
        adminPreview: params.get('adminPreview') === '1'
    });

    return { sample, playing, position };
}
