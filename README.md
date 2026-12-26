# ListenTogether · 一起听

[![ListenTogether original contributions: MITNC-1.0](https://img.shields.io/badge/Original_work-MITNC--1.0-red.svg)](LICENSE) [![MusicParty: MIT](https://img.shields.io/badge/MusicParty-MIT-blue.svg)](LICENSE-UPSTREAM-MIT)

在 Windows 电脑上开一间听歌房，把链接发给朋友。对方用手机或电脑浏览器打开，就能和你一起点歌、看歌词、同步听歌。

**[下载 Windows x64 版](https://github.com/wzhs-114/ListenTogether/releases/download/listentogether-v1.0.0/ListenTogether-v1.0.0-Windows-x64.zip)**　·　[发行说明](https://github.com/wzhs-114/ListenTogether/releases/latest)　·　[使用手册与常见问题](README-INTEGRATED.md)

> 第一次用请完整解压，双击 **首次使用.exe**。工具会从 GitHub 补齐并校验运行组件。以后直接打开 **ListenTogether.exe**。只想进朋友房间的人可以直接用浏览器，无需下载。

![深色播放页，四位朋友一起听「落日余温」，右侧是大家点的下一首歌](docs/images/player-standard.png)

## 开一间听歌房

1. **准备音源**　打开「我来开房」，设置管理员密码，按需扫码登录网易云音乐或哔哩哔哩。
2. **开房**　点击「启动本机听歌房」，在播放页面设置房间密码。管理员密码自己保管。
3. **邀请朋友**　同一网络用局域网地址。异地选择「开启远程房间」，把临时链接和房间密码发给朋友。房主保持电脑联网、服务运行即可。

远程邀请使用 Cloudflare Quick Tunnel，无需自备公网 IP 或域名。临时服务可能限流或断开，申请失败时仍能在本机和局域网听歌。

## 房间里能做什么

- **大家轮流点歌**　网易云歌曲和 B 站音频可以混排。支持歌单内搜索、按点歌者轮流播放、聊天和点赞。暂停、切歌和拖动进度会按房间权限同步。
- **每个人独立选外观**　深浅主题、封面取色和沉浸模式只影响自己的画面。Windows 客户端还能显示置顶桌面歌词。
- **等一等掉队的朋友**　缓冲不足时可选「本机等缓冲」，其他人继续听。房主换网时，短暂失联的名字会保留并标记「正在重连」，及时连回不会刷出进出消息。
- **收藏到自己的歌单**　用 Windows 客户端的「我去赴约」进入朋友的房间，个人网易云红心由本机接口处理。房间点赞和个人收藏分开。

## 界面预览

### 从早到晚

启动器默认在早上 7 点和晚上 7 点切换海岸风景。左图可以粘贴朋友的邀请，右图可以在自己的电脑开房。

| 晨光 · 我去赴约 | 夜色 · 我来开房 |
| :---: | :---: |
| ![晨光下的加入房间入口](docs/images/launcher-home.png) | ![夜色下的房主开房入口](docs/images/launcher-host.png) |

### 沉浸播放

把队列和聊天收起来，让封面铺到歌词旁边。

![沉浸播放，落日海面延伸到双语歌词背景](docs/images/player-immersive.png)

<details>
<summary>查看浅色播放页、欢迎页和精简模式</summary>

![浅色主题与封面取色](docs/images/player-light.png)

| 推门进房 | 精简模式 |
| :---: | :---: |
| ![欢迎页与称呼输入框](docs/images/entry-gate.png) | ![精简播放与后台暂停画面更新开关](docs/images/player-compact.png) |

</details>

截图使用演示房间、虚构成员和示例曲目。实际可用音质和曲目取决于平台和账号权益。

## 安装与更新

- 在 [Releases](https://github.com/wzhs-114/ListenTogether/releases) 选择文件名带 **Windows-x64** 的 ZIP。GitHub 自动生成的 Source code 压缩包只包含源码。
- 如首次下载不方便，可提前下载 [MusicParty v1.3.9 的 MusicParty.exe](https://github.com/PluvIIter/MusicParty/releases/download/v1.3.9/MusicParty.exe)，保留原文件名放在「首次使用.exe」旁，再运行「首次使用.exe」。工具只读取并校验上游文件，不启动它。
- 换版前退出旧启动器，解压到新文件夹。请保留原来的安装目录，不要把包含账号或播放记录的目录发给别人。

## 项目与开发

ListenTogether 基于 [PluvIIter/MusicParty](https://github.com/PluvIIter/MusicParty) 深度二次开发。桌面端使用 Go、Wails 和 WebView2，房间服务使用 Java 21 和 Spring Boot，网页播放器使用 Vue 3。

<details>
<summary>桌面整合、播放器与弱网恢复的实现</summary>

### 1. 桌面化工程与进程治理（Go + Wails + WebView2）
- **双入口启动器 & 独立播放窗**：启动器只负责账号、房间生命周期和邀请管理，进房后交给原生 WebView2 独立窗口（注入融入背景的原生窗口控制栏），关掉播放窗也不中断后台听歌房。
- **彻底解决“关不干净”和“端口撞车”**：通过 **Windows Job Object** 托管 Java 房间服务、FFmpeg、网易云接口和远程隧道进程树，启动器异常退出时自动回收，防止孤儿进程残留；遇到端口冲突时精准定位占用进程名与 PID，并支持直接改端口或自动清理无主旧进程。
- **首次准备与离线更新**　公开包首次运行时补齐组件，也支持从指定的上游原件离线准备。已有匹配版本可使用带校验和备份的 Xdelta 离线更新包。
- **跨版本安全口令仓**：登录凭证和管理员密码使用 **Windows DPAPI** 绑定本机与当前 Windows 账户加密存储，换新版本自动继承旧配置，不再每次升级重新扫码；访客赴约公网房间时也会自动沿用系统手动代理规则。

### 2. 播放器 UI 重构与听歌细节打磨（Vue 3 + `DESIGN.md`）
- **统一视觉与多视图切换**：沉淀了完整的 [界面设计规范](DESIGN.md)（浅色雾面 / 深色黑曜双主题，无远程字体依赖），提供常规双栏、**封面分区取色沉浸模式**、以及降占用的**精简模式**（默认开启后台暂停画面更新）。
- **像桌面音乐软件一样顺手**：
  - 聚焦双语歌词支持滚轮翻阅与自动回跟，桌面歌词无气泡底框、随封面代表色变化、空闲与加载状态均有反馈；
  - 补齐**上一首回退**、**权限可控的进度条同步拖动**、**跨房间音量记忆**、**歌单内实时搜索**、**待播队列筛选与下一首提示**，以及统一的成员抽屉；
  - 区分「房间赞」（带进度条打点）与「个人网易云红心」，避免误操作。

### 3. 真实网络下的容错、弱网恢复与可排查性
- **不让一首坏歌卡死全房间**：隔离网易云接口启动故障（单一音源异常不阻塞开房），对网易云连接重置、封面、歌词及 B 站预加载做有限次自动重试，无法播放或下载失败的曲目及时跳过并给出明确失败原因。
- **不让一个人网卡拖垮全房间**：弱网时可开启**「本机等缓冲」**，当前设备自己在本地缓好约 3 秒后再追上房间，其他成员正常播放不受打断；底栏悬停胶囊同时标出房间实时位置与本机位置。
- **落地的脱敏诊断链**：启动器输出 `service-lifecycle.log` 覆盖开房、隧道、扫码与赴约故障，播放端也在本机保留最近 100 条可复制的脱敏播放诊断，排查问题时无需暴露 Cookie 或邀请链接。

</details>

## 系统架构

房间服务通过 HTTP + WebSocket（STOMP）完成点歌、媒体分发与状态同步；使用 Windows 整合版时，WebView2 播放窗通过本机网页网关接入，从而把「房间同步」与「访客本机个人红心 / 桌面歌词」清晰解耦。

```mermaid
flowchart TD
    subgraph Host["房主端（Windows 整合版）"]
        HostLauncher["房主端启动器（Go / Wails）"]
        HostPlayer["WebView2 独立播放窗"]
        HostGateway["本机网页网关"]
        HostLyrics["Windows 桌面歌词"]
        Room["Java 房间服务（Spring Boot）"]
        HostAPI["房主本机网易云 API"]
        HostLauncher -->|Job Object 托管| Room
        HostLauncher -->|打开| HostPlayer
        HostPlayer <--> HostGateway
        HostGateway <-->|HTTP / STOMP| Room
        HostPlayer -->|本机歌词帧| HostLyrics
        Room -->|音源与歌词| HostAPI
    end

    Tunnel["Cloudflare Quick Tunnel（临时 HTTPS 邀请）"]
    Browser["访客浏览器（直连收听）"]
    HostLauncher -->|按需启停| Tunnel
    Tunnel <--> Room
    Browser <-->|打开邀请链接| Tunnel

    subgraph Guest["访客端（Windows 整合版 · 我去赴约）"]
        GuestLauncher["访客端启动器"]
        GuestPlayer["WebView2 独立播放窗"]
        GuestGateway["访客本机网页网关"]
        GuestLyrics["Windows 桌面歌词"]
        GuestAPI["访客本机网易云 API"]
        GuestLauncher -->|粘贴邀请打开| GuestPlayer
        GuestPlayer <--> GuestGateway
        GuestPlayer -->|本机歌词帧| GuestLyrics
        GuestGateway -->|个人红心（不外发房主）| GuestAPI
    end

    GuestGateway <-->|房间接口、媒体与同步| Tunnel
```

---

## 从源码构建与打包
准备 Java 21 JDK、Node.js、Go 1.24 和 Wails CLI v2.12.0。配置 `JAVA_HOME`，把已准备好的运行组件放在 `launcher/bin/`。在仓库根目录执行以下命令即可构建本机完整包。公开版请参阅[打包步骤](README-INTEGRATED.md#公开发行)和[版本约定](docs/REMOTE-INVITE-UPDATE.md#公开版本约定)。

```powershell
.\scripts\build-webui.ps1
.\scripts\build-integrated.ps1 -RuntimeDirectory .\launcher\bin
.\scripts\package-integrated.ps1
```

- 如需配合独立 `api-enhanced` 源码走本地内嵌构建，可使用 [build-local.ps1](build-local.ps1)（通过 `MUSICPARTY_API_ENHANCED_PATH` 指定路径）。
- `cloudflared` 固定版本与 SHA256 校验值见 [cloudflared-release.json](cloudflared-release.json)。
- 设计规范与项目术语见 [DESIGN.md](DESIGN.md) 与 [GLOSSARY.md](GLOSSARY.md)。

<details>
<summary>可选：Docker 自托管部署</summary>

仓库保留了 [docker-compose.yml](docker-compose.yml) 与 [Dockerfile](Dockerfile)。注意 Compose 文件默认仍引用上游镜像，如需运行本仓最新代码，请先基于本仓 `Dockerfile` 构建镜像并替换 Compose 中的主应用镜像，启动前务必修改默认管理员密码：

```sh
docker compose up -d
```

启动后访问 `http://localhost:8848`。

</details>

---

## 仓库目录

| 目录 | 说明 |
| --- | --- |
| `launcher/` | Go / Wails 启动器、WebView2 播放窗、本机网页网关、DPAPI 口令仓与 Windows 桌面集成 |
| `music-party-web/` | Vue 3 播放前端、沉浸画布、双语歌词、房间交互与弱网同步逻辑 |
| `src/` | Spring Boot 房间后端、网易云 / B 站音源接入、容错重试与测试 |
| `scripts/` | 前端与整合版构建脚本、完整包归档与 Xdelta 离线更新包制作 |
| `docs/` | 整合版验证与视觉调研记录 |
| `third-party/` | 第三方组件许可材料 |

---

## 许可与上游致谢

本次修订中，wzhs-114 的原创部分采用 [MIT + NO CLAUDE 许可证（MITNC-1.0）](LICENSE)。第 2 条将 Anthropic 等指定对象排除在授权范围外，分发和衍生作品也须保留该条款。MusicParty 上游代码保留 [MIT 声明](LICENSE-UPSTREAM-MIT)，第三方组件沿用各自许可。详见[授权范围与来源](NOTICE-INTEGRATED.md)。

已发布的 [ListenTogether v1.0.0](https://github.com/wzhs-114/ListenTogether/blob/listentogether-v1.0.0/LICENSE) 保留原许可。

ListenTogether 基于开源项目 **MusicParty** 深度二次开发，感谢原作者 PluvIIter、EveElseIf 提供扎实的多人同步听歌基础实现，也感谢 `NeteaseCloudMusicApiEnhanced`、`cloudflared` 等上游开源组件维护者。

> 本项目并非“破解版”。VIP 曲目与高音质依赖具有对应权益的合法账号凭证，实际可用内容由音源平台决定。
