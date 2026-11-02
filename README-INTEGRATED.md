# MusicParty 一起听整合版（Windows）

基于 [PluvIIter/MusicParty](https://github.com/PluvIIter/MusicParty) 的 Windows 整合版。保留上游作者署名，本分支提供扫码启动器、远程房间和新版网页播放界面。

## 使用

1. 将整合版放到一个独立、可写的文件夹，双击 `MusicParty.exe`。首次运行会释放 Java、网易云接口与音频处理组件。
2. 点击“扫码登录”，在手机网易云音乐中扫码并确认。启动器自动保存登录凭证，不需要浏览器开发者工具。
3. 设置管理员密码，点击“启动一起听”。服务就绪后自动打开听歌页面（可在高级设置关闭）。
4. 在听歌页面设置房间密码。同一网络的朋友使用局域网地址；异地一起听时，点击“开启远程房间”，等待连接成功后复制邀请链接，把链接和房间密码发给朋友。无需自己申请公网 IP、域名或手动输入命令。
5. 换账号后，若后台正在运行，点击“应用并重启”。重启会短暂中断正在听歌的连接；原来开启了远程房间时，会重新生成邀请链接，请重新发送。

二维码过期或网络错误时可以刷新。取消扫码不会更换已有账号。“检查状态”可验证当前保存的账号，检查失败与账号失效会分别提示。会员曲目与音质仍受登录账号权益限制。

## 这次增加了什么

- 网页侧栏“设置”：个人设置可选择浅色／深色／跟随系统及译文显示，按浏览器记忆；房间管理需要验证管理员密码，原 `//admin` 命令继续可用。
- 个人设置可开启“沉浸播放”：封面与歌词铺满网页，底栏半透明融入背景；右上角保留成员、队列、搜索、设置和退出入口。默认关闭，只影响自己的浏览器。
- 桌面播放区采用完整大封面、左右分区取色背景和聚焦双语歌词。画布随封面色彩与明度变化，不受个人主题压暗；封面就绪后约 700ms 平滑切换，支持系统减少动态效果设置。滚轮浏览歌词不改变播放，停止操作约 5 秒恢复跟随，也可点击“回到当前行”。译文取自音乐接口，缺失时只显示原文。
- 底栏高度约 64px，去除重复缩略图，歌曲标题可打开来源；上沿细进度条、中间播放控制、右侧音量延续画布色彩。个人设置与房间管理统一放大字体及控件，内容可滚动浏览。
- 支持拖动进度条，松手后同步全房间，暂停时调整仍保持暂停。默认仅管理员可调；房间管理可开放给非游客成员。
- 启动器内显示网易云二维码、显示扫码状态、成功后自动保存 Cookie。
- 账号状态检查；已有 Cookie 仍可手动输入，默认隐藏输入区域。
- 保存配置、上一份配置备份、应用并重启。
- 一键启动/停止、HTTP 就绪检查、端口冲突提示、后台进程隐藏窗口。
- 一键远程房间、邀请链接复制、取消/断线/超时提示，停止后台或退出时清理隧道。
- 复制局域网/已配置的分享地址、就绪后自动打开页面。
- Cookie 与管理员密码通过子进程环境传入，不放在命令行参数里；界面日志隐藏凭证。
- 服务使用整合版所在目录保存数据，不受快捷方式“起始位置”影响；停止时清理本启动器启动的进程树。

## 远程房间与发给朋友

“开启远程房间”会按需启动一起听后台，然后通过 Cloudflare Quick Tunnel 生成 HTTPS 邀请链接。远程功能默认关闭；关闭远程房间、停止后台或退出启动器会终止隧道。后台异常退出也会关闭远程入口。临时地址不写回永久配置，重新开启后应重新复制链接。正在连接时可取消；断线时会显示重连状态，初次连接超过 90 秒会结束并提示重试。

持有链接的人可以访问听歌页面，请先在页面设置房间密码。Cookie 不会放入邀请链接，网易云登录接口始终只监听本机。现有 Cloudflare 配置不会被读取或改写；启动器使用 `bin/quick-tunnel.yml` 作为独立空配置，不安装系统服务，也不修改防火墙或系统代理。

该功能采用官方 Cloudflare 临时隧道（https://developers.cloudflare.com/tunnel/get-started/quick-tunnels/），不保证持续可用；受房主和访客网络影响。出现错误可关闭后重新开启。Cloudflare 组件版本及 SHA256 固定于 `cloudflared-release.json`，构建脚本核验后嵌入 EXE，朋友无需另外安装。

构建后运行 `scripts/package-integrated.ps1`，生成 `delivery/MusicParty-Integrated-Friends.zip`。打包脚本只选择 EXE、说明和许可证等允许的文件，不归档整个运行目录。朋友完整解压后，扫码自己的网易云账号、设置自己的密码即可开房。

临时邀请地址用于网页一起听。高级功能 `//stream` 的固定域名拼接仍使用手动 Base URL，本次没有将临时地址写入该永久配置。

## 本地文件

`launcher_config.json` 保存账号 Cookie 和管理员密码，`.bak` 是上一份配置，同样含私人信息；`data/` 保存播放队列与聊天记录，`cached_media/` 是音乐缓存。这些内容不应放进公开源码包。配置是本地明文文件，未宣称加密。

本版网页及 Java 后台由当前源码重建，版本为 **1.3.9-integrated-webui.2**；网易云 API、Java 运行时与 FFmpeg 7.0.1 沿用原安装配套组件。上游源码基准：`9969835fba5611d72f44e4c1030e0d96c6af55db`。本机更新须同时替换 EXE 和已释放的 `bin/server.jar`，仅替换 EXE 不会覆盖已有后台。

## 构建启动器

需要 Node.js、Go 1.24.x、Wails CLI v2.12.0，以及一套受信任的 MusicParty 配套组件。运行脚本会检查所需文件，再复制组件到已被 Git 忽略的 `launcher/bin`；不会复制账号配置。

```powershell
go install github.com/wailsapp/wails/v2/cmd/wails@v2.12.0
.\scripts\build-integrated.ps1 -RuntimeDirectory '你的原版目录\bin'
```

构建输出：`launcher/build/bin/MusicParty.exe`。每次修改 Go 绑定时必须运行 Wails 构建，不能只执行前端构建。`launcher/go.sum` 和前端 lockfile 已纳入版本管理。Go 1.27 与这版 Wails 的绑定生成器在本机不兼容，当前已验证工具链为 Go 1.24.13。

先设置 Java 21 JDK 的 `JAVA_HOME`，运行 `scripts/build-webui.ps1`，会安装网页依赖、生产构建、运行 Java 测试并将新后台写入 `launcher/bin/server.jar`；再用该目录运行启动器构建脚本。需要保留 FFmpeg、JRE 与网易云接口的上游声明及相应许可证；参见 `NOTICE-INTEGRATED.md`。

## 验证

```powershell
cd launcher
go test ./...
go vet ./...
```

完整 `go test ./...` 需要先完成 Wails 构建，保证嵌入的前端和组件存在。仅验证核心逻辑可运行 `go test ./pkg/...`。

真实组件冒烟测试应在独立目录运行，不加载个人配置：

```powershell
go test -c -o ..\delivery\smoke\musicparty-smoke.test.exe .
$env:MUSICPARTY_RUNTIME_SMOKE = '1'
& '..\delivery\smoke\musicparty-smoke.test.exe' '-test.run=^TestRuntimeSmoke$' '-test.v' '-test.timeout=120s'
```

冒烟测试使用 18730 / 18780 端口、合成设置，验证实际服务、真实二维码生成、取消和退出清理；不会扫码登录任何账号。成功授权后写入配置的分支使用合成接口测试。真实手机扫码、账号显示、会员歌曲播放和双人同步仍需用户试用确认。

## 后续发布到 GitHub

本地保留上游历史与署名。`upstream` 指向原仓库；尚未设置你自己的发布远端，也未上传。

发布源码时以 Git 跟踪文件为准，不打包工作目录。`delivery/`、`.tools/`、`launcher/bin/`、配置、备份、缓存和个人播放记录已忽略。不要把含个人配置的“本机试用目录”直接上传。上游自带的 Docker/Release 工作流涉及上游镜像地址及打标签发布；首次发布整合版前应按自己的仓库目标调整它们。手动检查工作流 `checks-integrated.yml` 不发布产物。

公网冒烟测试（只发布隔离标记页面，不使用个人账号）：

```powershell
$env:MUSICPARTY_CLOUDFLARED_SMOKE = (Resolve-Path .\bin\cloudflared.exe).Path
go test ./pkg/tunnel -run TestRealQuickTunnel -v -count=1 -timeout 360s
```

实际验证结果见 `docs/INTEGRATED-VALIDATION.md`。
