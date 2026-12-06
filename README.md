# ListenTogether · 一起听

> 朋友发来链接，推门就能一起听的 Windows 桌面同步听歌房。

![Java 21](https://img.shields.io/badge/Java-21-orange)
![Spring Boot 3.2.5](https://img.shields.io/badge/Spring_Boot-3.2.5-6DB33F)
![Vue 3](https://img.shields.io/badge/Vue-3-4FC08D)
![Go](https://img.shields.io/badge/Go-Launcher-00ADD8)
![Wails 2.12.0](https://img.shields.io/badge/Wails-2.12.0-DF0000)
![WebView2](https://img.shields.io/badge/Windows-WebView2-0078D4)

## 为什么要做这个版本？

原版开源项目 [MusicParty](https://github.com/PluvIIter/MusicParty) 提供了非常扎实的多人同步听歌内核，但它默认面向自托管服务器：需要自己配 Docker、搭网易云 API、从浏览器开发者工具里抠 Cookie、再折腾域名反代——对只想周末拉朋友一起听会儿歌的普通 Windows 用户来说，门槛太高了。

**ListenTogether** 基于 MusicParty 做了深度二次开发与桌面整合，目标很简单：**把部署门槛降到“解压双击”，把听歌体验打磨到日常顺手**。你不再需要买服务器或手动敲命令，扫码登录、一键开房、甩个临时 HTTPS 链接给朋友，大家就能同步听同一秒的旋律。

## 核心功能

- **零门槛开房 & 远程联机**：启动器提供「我来开房 / 我去赴约」双入口，内置固定版本校验的 `cloudflared`，一键拉起临时 HTTPS 邀请链接，异地联机无需公网 IP 或域名。
- **双音源混排同步**：支持在启动器内直接**扫码登录网易云音乐与 B 站**，双音源可混排在同一待播队列中，按点歌者公平随机轮流播放；基于 WebSocket（STOMP）同步播放进度、切歌、歌词、队列与聊天。
- **沉浸播放 & 桌面歌词**：重做了整套网页播放器与独立 WebView2 播放窗，支持封面取色沉浸画布、双语聚焦歌词、**Windows 置顶无底框桌面歌词**（跟随封面配色、支持锁定鼠标穿透），也支持低动效精简模式。
- **个人红心不泄露 Cookie**：朋友用整合版「我去赴约」进房时，点亮红心收藏走的是**访客自己电脑上的本地网易云接口**，个人 Cookie 不会发给房主；普通浏览器打开邀请链接也能直接听歌、点歌与导入歌单。

---

## 界面预览

### Windows 双入口启动器

有人发来邀请，就选「我去赴约」。想自己开一间，就在「我来开房」看本机服务状态、复制远程邀请。图中的称呼和地址均为演示。

![Windows 双入口启动器，左侧我去赴约，右侧我来开房，显示本机服务、远程邀请和底部运行状态](docs/images/launcher-home.png)

### 沉浸播放
封面色彩分区提取并平滑融入整屏画布，当前双语歌词聚焦高亮，半透明底栏同步沿用封面取色：

![沉浸播放界面，黑胶封面融入取色背景，当前句双语歌词和透明底栏清晰可见](docs/images/player-immersive.png)

### 常规播放
左侧大封面与双语歌词，右侧网易云 / B 站混排待播队列（含下一首提示、搜索筛选与点歌人标签），底栏区分房间赞与个人红心：

![常规播放界面，展示封面、双语歌词、五首待播歌曲、在线成员和播放控制](docs/images/player-standard.png)

### 入房门牌与精简模式

| 入房门牌（点击推门进房，称呼可留空） | 精简模式（低动效挂后台，支持暂停画面更新） |
| :---: | :---: |
| ![ListenTogether 入房门牌，展示品牌字标、称呼输入框和入房按钮](docs/images/entry-gate.png) | ![精简播放界面，展示当前曲目、音量和后台暂停画面更新开关](docs/images/player-compact.png) |

---

## 二次开发做了哪些关键重构？

从最初的整合启动脚本一路迭代到现在的完整桌面版，核心改动集中在三个真正影响体验的维度：

### 1. 桌面化工程与进程治理（Go + Wails + WebView2）
- **双入口启动器 & 独立播放窗**：启动器只负责账号、房间生命周期和邀请管理，进房后交给原生 WebView2 独立窗口（注入融入背景的原生窗口控制栏），关掉播放窗也不中断后台听歌房。
- **彻底解决“关不干净”和“端口撞车”**：通过 **Windows Job Object** 托管 Java 房间服务、FFmpeg、网易云接口和远程隧道进程树，启动器异常退出时自动回收，防止孤儿进程残留；遇到端口冲突时精准定位占用进程名与 PID，并支持直接改端口或自动清理无主旧进程。
- **免配置完整包 & Xdelta 离线差分更新**：完整 ZIP 随包携带所需运行组件，开箱即用；后续升级支持生成带旧版校验与备份回滚的离线差分更新包，不用每次重下整包。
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

---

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

## 快速开始

### 直接使用 Windows 整合版
1. 将完整整合包 ZIP 解压到独立可写目录（保留 `ListenTogether.exe` 旁的 `bin/`），双击启动。
2. **房主**：进入「我来开房」，设置管理员密码，按需扫码登录网易云 / B 站，点击「启动本机听歌房」并在播放页设置房间密码。
3. **邀请朋友**：点击「开启远程房间」复制临时链接发给朋友。朋友可直接用浏览器听，或在整合版选「我去赴约」粘贴链接以启用桌面歌词与个人红心。

完整使用手册、端口排查与口令仓说明见 [README-INTEGRATED.md](README-INTEGRATED.md)。

### 从源码构建与打包
准备 Java 21 JDK、Node.js、Go、Wails CLI 以及配套运行组件（放入 `launcher/bin/`，配置 `JAVA_HOME`），在仓库根目录执行：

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

## 上游致谢与声明

ListenTogether 基于开源项目 **MusicParty** 深度二次开发，感谢原作者 PluvIIter、EveElseIf 提供扎实的多人同步听歌基础实现，也感谢 `NeteaseCloudMusicApiEnhanced`、`cloudflared` 等上游开源组件维护者。完整第三方来源与许可证见 [NOTICE-INTEGRATED.md](NOTICE-INTEGRATED.md)。

> 本项目并非“破解版”。VIP 曲目与高音质依赖具有对应权益的合法账号凭证，实际可用内容由音源平台决定。
