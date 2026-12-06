# ListenTogether · 一起听

**ListenTogether · 一起听** 是面向 Windows 桌面与自托管场景的多人实时同步听歌平台，基于开源项目 MusicParty 深度二次开发并完成桌面整合。房主在本机开房，朋友通过浏览器或 Windows 播放窗口加入，同步收听、点歌和管理待播队列。

![Java 21](https://img.shields.io/badge/Java-21-orange)
![Spring Boot 3.2.5](https://img.shields.io/badge/Spring_Boot-3.2.5-6DB33F)
![Vue 3](https://img.shields.io/badge/Vue-3-4FC08D)
![Go](https://img.shields.io/badge/Go-launcher-00ADD8)
![Wails 2.12.0](https://img.shields.io/badge/Wails-2.12.0-DF0000)
![WebView2](https://img.shields.io/badge/Windows-WebView2-0078D4)

## 工程亮点

### Windows 桌面整合

- **「我来开房 / 我去赴约」双入口**。房主在启动器管理本机服务和邀请，访客粘贴链接后进入独立的 WebView2 播放窗口。关闭播放窗口后，本机房间继续运行。
- **绿色完整包与离线差分更新**。完整包自带配套运行组件，解压即可启动，无需另装 Java、FFmpeg 或 cloudflared。Xdelta 离线更新包会校验匹配的旧版与运行组件，备份旧程序，再替换需要更新的文件。
- **进程回收与端口诊断**。Windows Job Object 在启动器退出或被强制结束时回收受管后台进程树。遇到端口冲突时显示可查明的占用进程与 PID。赴约时访问公网房间沿用当前 Windows 用户的手动代理及例外规则。

### 播放界面与桌面歌词

- **封面取色与沉浸播放**。入房和播放页面按仓库的设计规范重构，背景随封面色彩平滑过渡。聚焦歌词同步显示原文和可用译文，滚轮可浏览上下句，停止操作后恢复跟随。
- **Windows 桌面歌词**。置顶文字跟随封面配色与本机实际播放进度，无底框，文字带细描边。解锁后可拖动，锁定后支持鼠标穿透，空闲或加载时显示状态。
- **日常播放操作**。Windows 整合版跨房间记忆本机音量。歌单内支持实时搜索，待播队列可筛选并提示下一首，成员统一在抽屉中查看。上一首可按成功播放记录回退，有权限的成员拖动进度条后可同步全房间。

### 多音源与播放恢复

- **网易云音乐与 B 站**。房主可在启动器扫码登录。两种音源可混排，公平随机按有可播曲目的点歌者轮流选曲。
- **自动重试与故障隔离**。网易云点歌遇到连接重置时自动重试，封面、歌词请求和部分 B 站预加载失败也有有限重试。网易云接口启动失败时房间可继续启动，无法播放或下载失败的曲目可跳过，避免阻塞队列。
- **弱网恢复与诊断**。「本机等缓冲」让当前设备缓好后追上房间，其他成员继续听。启动器的 `service-lifecycle.log` 记录开房、邀请与赴约等环节的脱敏故障信息，播放端另在本机保留可复制的脱敏播放诊断。

### 远程邀请与本机凭证

- **一键生成临时 HTTPS 邀请**。Windows 整合包内置固定版本的 `cloudflared`，构建与打包时校验 SHA256。房主开启 Cloudflare Quick Tunnel 后即可复制链接，无需自行准备公网 IP 或域名。重新开启隧道后请分享新链接。[组件版本与校验值](cloudflared-release.json)
- **跨版本口令仓**。登录凭证与管理员密码通过 Windows DPAPI 加密，绑定本机与当前 Windows 账户，同一用户换用新版整合包时可继续使用。
- **远程房间里的个人红心**。从本机整合版赴约时，个人网易云红心收藏由访客电脑上的网易云接口执行，个人 Cookie 不会发送给远程房主。

## 系统架构

房间服务通过 HTTP 和 WebSocket（STOMP）提供房间接口、媒体与实时同步。使用 Windows 启动器时，WebView2 播放窗口从本机网关打开。浏览器也可直接访问远程邀请。

```mermaid
flowchart TD
    subgraph Host["房主端（Windows）"]
        HostLauncher["房主端启动器"]
        HostPlayer["WebView2 播放窗"]
        HostGateway["本机网页网关"]
        HostLyrics["Windows 桌面歌词"]
        Room["本机 Java 房间服务"]
        HostAPI["房主本机网易云 API"]
        HostLauncher -->|启动并管理| Room
        HostLauncher -->|打开| HostPlayer
        HostPlayer <--> HostGateway
        HostGateway <-->|房间接口与同步| Room
        HostPlayer -->|本机歌词帧| HostLyrics
        Room -->|获取网易云音源与歌词| HostAPI
    end

    Tunnel["Cloudflare Quick Tunnel（临时 HTTPS 邀请）"]
    Browser["访客浏览器"]
    HostLauncher -->|按需开启| Tunnel
    Tunnel <--> Room
    Browser <-->|打开邀请| Tunnel

    subgraph Guest["访客端（Windows 整合版）"]
        GuestLauncher["访客端启动器"]
        GuestPlayer["WebView2 播放窗"]
        GuestGateway["访客本机网页网关"]
        GuestLyrics["Windows 桌面歌词"]
        GuestAPI["访客本机网易云 API"]
        GuestLauncher -->|从邀请打开| GuestPlayer
        GuestPlayer <--> GuestGateway
        GuestPlayer -->|本机歌词帧| GuestLyrics
        GuestGateway -->|个人红心请求| GuestAPI
    end

    GuestGateway <-->|房间接口、媒体与同步| Tunnel
```

## 快速开始

### 使用 Windows 整合版

1. 将完整 ZIP 解压到可写目录，保留 `ListenTogether.exe` 旁的 `bin/`，双击启动。
2. 房主选「我来开房」，设置管理员密码，按需扫码登录并启动本机听歌房。进入播放页后设置房间密码。
3. 异地收听时，房主点「开启远程房间」并分享邀请链接和房间密码。朋友可用浏览器打开，也可在整合版中选「我去赴约」并粘贴链接。需要桌面歌词或个人红心时，使用整合版加入。

### 本地构建与打包

- **构建完整整合包**。准备 Java 21 JDK、Node.js、Go、Wails CLI 和受信任的配套运行组件。将运行组件备齐到 `launcher/bin/`，配置 `JAVA_HOME`，在仓库根目录运行以下命令。

  ```powershell
  .\scripts\build-webui.ps1
  .\scripts\build-integrated.ps1 -RuntimeDirectory .\launcher\bin
  .\scripts\package-integrated.ps1
  ```

- **本地源码构建入口**。[build-local.ps1](build-local.ps1) 使用独立的 `api-enhanced` 源码（通过 `MUSICPARTY_API_ENHANCED_PATH` 指定），依次构建网页、Java 后台、网易云接口和内嵌式启动器。完整 ZIP 打包要求使用上面的分离运行组件构建流程。[打包脚本](scripts/package-integrated.ps1)

[Windows 整合版详细说明](README-INTEGRATED.md) · [界面设计规范](DESIGN.md) · [术语表](GLOSSARY.md)

<details>
<summary>可选 Docker 自托管</summary>

仓库自带的 [docker-compose.yml](docker-compose.yml) 同时运行房间服务和网易云 API。Compose 文件默认引用上游房间服务镜像，体验本仓当前代码需用 [Dockerfile](Dockerfile) 构建镜像并替换 Compose 中主应用的镜像引用。启动前请更换默认管理员密码，并按需调整音源设置。

```sh
docker compose up -d
```

启动后打开 `http://localhost:8848`。

</details>

## 核心目录

| 目录 | 内容 |
| --- | --- |
| `launcher/` | Go / Wails 启动器、WebView2 播放窗、本机网关与 Windows 集成 |
| `music-party-web/` | Vue 3 播放网页、房间交互与播放同步 |
| `src/` | Spring Boot 房间服务、音源接入与后端测试 |
| `scripts/` | 网页和整合版构建、完整包与离线更新包制作 |
| `docs/` | 整合版验证记录 |
| `third-party/` | 随仓库保留的第三方许可材料 |

## 上游致谢与说明

ListenTogether 基于开源项目 MusicParty 深度二次开发。感谢 PluvIIter 和 EveElseIf 提供多人同步听歌的基础实现，也感谢 NeteaseCloudMusicApiEnhanced、cloudflared 等组件的维护者。组件来源及许可证见 [NOTICE-INTEGRATED.md](NOTICE-INTEGRATED.md)。

本项目为非破解版。VIP 曲目与高音质需要具有对应权益的合法账号凭证，实际可用内容由音源平台提供。
