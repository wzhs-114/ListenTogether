// src/dev/previewFixtures.js
//
// 仅用于「显式开发预览」的合成数据：合成歌曲、红/绿/灰封面、双语歌词。
// 该文件只能被 dev/preview.js 引用（而 dev/preview.js 只在 import.meta.env.DEV
// 分支里动态导入），不会进入生产打包入口，也不会污染默认真实页面。

function svgCover({ from, to, ink, label }) {
    const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="640" height="640" viewBox="0 0 640 640">
  <defs>
    <linearGradient id="g" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0" stop-color="${from}"/>
      <stop offset="1" stop-color="${to}"/>
    </linearGradient>
  </defs>
  <rect width="640" height="640" fill="url(#g)"/>
  <g fill="none" stroke="${ink}" stroke-opacity="0.45">
    <circle cx="320" cy="320" r="176" stroke-width="2"/>
    <circle cx="320" cy="320" r="118" stroke-width="1.5" stroke-dasharray="5 11"/>
    <path d="M72 528 L568 112" stroke-width="1.5"/>
    <path d="M72 112 L568 528" stroke-width="1.5" stroke-opacity="0.25"/>
  </g>
  <rect x="64" y="64" width="512" height="512" fill="none" stroke="${ink}" stroke-opacity="0.28"/>
  <text x="320" y="592" text-anchor="middle" font-family="monospace" font-size="20" letter-spacing="8" fill="${ink}" fill-opacity="0.75">${label}</text>
</svg>`;
    return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;
}

export const SAMPLE_COVERS = {
    red: svgCover({ from: '#6d2a26', to: '#b8594c', ink: '#f4e7e2', label: 'SAMPLE RED' }),
    green: svgCover({ from: '#1d443b', to: '#4f8f79', ink: '#e2efe9', label: 'SAMPLE GREEN' }),
    gray: svgCover({ from: '#343941', to: '#767e8b', ink: '#e7eaf0', label: 'SAMPLE GRAY' })
};

// 原文歌词：故意包含一条超长句，用来验证「长句自然换行」
export const SAMPLE_LYRICS_ORIGINAL = `[00:00.00]夜航星（开发预览样例）
[00:03.00]作词：预览样例
[00:06.00]作曲：预览样例
[00:09.00]编曲：预览样例
[00:12.00]沿着城市的灯带慢慢向前走
[00:16.00]把白天没说完的话留给夜风
[00:20.00]远处的海面反着细碎的光
[00:24.00]像我们没有寄出的愿望
[00:28.00]我数着信号灯一次一次变绿又变红
[00:32.00]在路口等一班不会晚点的车
[00:36.00]耳机里循环着同一段前奏
[00:40.00]在这一条长得看不到尽头的路上，把耳机里的音量调到刚好盖住心跳，然后继续往前走
[00:47.00]如果夜航的星也迷了路
[00:51.00]就让我们在同一个频率里等它
[00:56.00]风从背后推着人向前
[01:00.00]却把影子留在原地
[01:04.00]天亮之前还有很长的路
[01:08.00]我们慢慢走，不着急
[01:12.00]（样例歌词结束）`;

// 译文歌词：与原文时间戳对齐，当前行也给一段长译文
export const SAMPLE_LYRICS_TRANSLATED = `[00:12.00]Walking slowly along the city lights
[00:16.00]Leave the words we never finished to the night wind
[00:20.00]Far out, the sea reflects a scattering of light
[00:24.00]Like the wishes we never sent away
[00:28.00]I count the traffic lights turn green and red again
[00:32.00]Waiting at the corner for a train that is never late
[00:36.00]The same intro looping in my headphones
[00:40.00]On this road that stretches further than the eye can see, I turn the volume up just enough to cover my heartbeat, and keep walking
[00:47.00]If the night-flight stars have lost their way
[00:51.00]Let us wait for them on the same frequency
[00:56.00]The wind pushes us forward from behind
[01:00.00]But leaves our shadows where we stood
[01:04.00]There is still a long way to go before dawn
[01:08.00]We walk slowly, no need to hurry
[01:12.00](End of sample lyrics)`;

const SAMPLE_USERS = [
    { sessionId: 'fx-session-2', token: 'fx-token-2', name: '北岸' },
    { sessionId: 'fx-session-3', token: 'fx-token-3', name: '小满' },
    { sessionId: 'fx-session-4', token: 'fx-token-4', name: '阿岚' },
    { sessionId: 'fx-session-5', token: 'fx-token-5', name: '迟到的听众' }
];

const SAMPLE_QUEUE_SONGS = [
    { id: 'fx-song-2', name: '旧磁带', artists: ['北岸'], duration: 208000, platform: 'netease', by: 0 },
    { id: 'fx-song-3', name: '慢速列车', artists: ['小满', '迟到的听众'], duration: 231000, platform: 'netease', by: 1 },
    { id: 'fx-song-4', name: '雨停之后', artists: ['阿岚'], duration: 195000, platform: 'bilibili', by: 2 },
    { id: 'fx-song-5', name: '午夜便利店', artists: ['北岸'], duration: 176000, platform: 'netease', by: 0 },
    { id: 'fx-song-6', name: '未命名片段', artists: ['小满'], duration: 94000, platform: 'netease', by: 1 }
];

/**
 * 生成一套预览数据。
 * @param {string} sample  red | green | gray | none
 * @param {string} meToken 当前用户 token（用于“自己”在成员列表里的匹配）
 */
export function buildFixtureSet(sample, meToken) {
    const coverUrl = SAMPLE_COVERS[sample] || '';
    const users = [{ sessionId: 'fx-session-1', token: meToken, name: '预览听众' }, ...SAMPLE_USERS];

    const nowPlaying = {
        playbackId: 'fixture-playback-1',
        music: {
            id: 'fx-song-1',
            name: '夜航星',
            artists: ['预览样例'],
            album: '开发预览',
            duration: 192000,
            platform: 'netease',
            url: '', // 不加载真实音频：视觉样板不需要声音
            coverUrl
        },
        enqueuedById: 'fx-token-3',
        enqueuedByName: '小满',
        currentPosition: 42000,
        likeMarkers: [31000, 66000],
        likedUserIds: []
    };

    const queue = SAMPLE_QUEUE_SONGS.map((song, index) => ({
        queueId: `fx-queue-${index + 2}`,
        music: {
            id: song.id,
            name: song.name,
            artists: song.artists,
            duration: song.duration,
            platform: song.platform,
            url: '',
            coverUrl: ''
        },
        enqueuedBy: { token: SAMPLE_USERS[song.by].token, name: SAMPLE_USERS[song.by].name },
        priority: index === 0 ? 'USER_TOP' : 'NORMAL',
        status: index === 4 ? 'DOWNLOADING' : 'READY'
    }));

    const now = Date.now();
    const chatMessages = [
        { id: 'fx-msg-1', type: 'SYSTEM', content: '房间已连接（开发预览数据）', userId: 'SYSTEM', userName: '系统', timestamp: now - 240000 },
        { id: 'fx-msg-2', type: 'CHAT', content: '这首的鼓点很舒服。', userId: 'fx-token-2', userName: '北岸', timestamp: now - 180000 },
        { id: 'fx-msg-3', type: 'LIKE', content: '小满 点赞了当前歌曲', userId: 'fx-token-3', userName: '小满', timestamp: now - 120000 },
        { id: 'fx-msg-4', type: 'PLAY_START', content: '正在播放：夜航星 - 预览样例', userId: 'SYSTEM', userName: '系统', timestamp: now - 60000 },
        { id: 'fx-msg-5', type: 'CHAT', content: '下一首也点好了，慢慢听。', userId: 'fx-token-4', userName: '阿岚', timestamp: now - 30000 }
    ];

    return {
        users,
        nowPlaying,
        queue,
        chatMessages,
        lyricOriginal: SAMPLE_LYRICS_ORIGINAL,
        lyricTranslation: SAMPLE_LYRICS_TRANSLATED
    };
}
