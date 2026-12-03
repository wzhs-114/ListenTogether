# ListenTogether 网页端

ListenTogether 的 Vue 3 + Vite 前端（`music-party-web/**`）。

## 开发与构建

```bash
npm ci
npm run dev        # 本地开发，代理 /api /ws 到 http://localhost:8080
npm run build      # 生产构建，输出 dist/
npm test           # 歌词解析/对齐与旧响应保护的 node:test 单测
```

## 开发预览（仅开发模式）

真实页面默认不启用任何 fixture。只有在 `npm run dev` 下显式带
`?preview=fixtures` 才加载合成歌曲、红/绿/灰封面与双语歌词；生产构建会把
该分支和 fixtures 模块整体移除（可在 `dist/` 中检索确认无样例数据）。

| 参数 | 作用 |
| --- | --- |
| `?preview=fixtures` | 合成歌曲（暂停在 42s）+ 红色封面 + 双语歌词；跳过房间密码与启动页 |
| `&sample=green` / `&sample=gray` | 绿色 / 灰色封面样例（用于查看取色与背景渐变） |
| `&sample=none` | 无封面，演示主题默认色回退 |
| `&lyrics=empty` / `&lyrics=instrumental` / `&lyrics=error` | 歌词空/纯音乐/失败状态预览 |
| `&theme=dark` / `&theme=light` | 直接以指定主题打开（会写入本机主题记忆） |
| `&playing=1` | 进度随时间前进（默认暂停，截图稳定） |
| `&settings=personal` / `&settings=room` | 直接打开设置面板的个人 / 房间管理页 |
| `&adminPreview=1` | 仅截图用：把房间页显示为“已验证”外观（不伪造服务器校验，不写入密码） |

示例：`http://localhost:5173/?preview=fixtures&theme=dark&settings=room&adminPreview=1`

说明：

- `adminPreview=1` 只是开发预览的视觉状态；真实验证始终调用
  `POST /api/admin/verify`，管理操作仍由服务器用 `X-Admin-Password` 校验。
- 主题（system/light/dark）与歌词译文开关是个人的本机记忆
  （`localStorage`），默认 `system`、译文默认显示。
- 歌词走 `GET /api/music/lyrics/{platform}/{musicId}`（`original` / `translated`，
  可选 `instrumental`）；旧 `GET /api/music/lyric/...` 保留兼容。
- 封面取色优先正常图片，失败后尝试同源 `/api/music/cover/{platform}/{musicId}`，
  最终失败回退主题默认色；进度调整使用 `PlayerState.playbackId`、
  `isSeekLocked` 与 `seekRevision`。
