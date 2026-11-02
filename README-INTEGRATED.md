# MusicParty 一起听整合版（Windows）

基于 [PluvIIter/MusicParty](https://github.com/PluvIIter/MusicParty) 的 Windows 启动器修改。原项目、网页播放器与后台仍属于上游作者；本分支集中简化桌面使用流程。

## 使用

1. 将整合版放到一个独立、可写的文件夹，双击 `MusicParty.exe`。首次运行会释放 Java、网易云接口与音频处理组件。
2. 点击“扫码登录”，在手机网易云音乐中扫码并确认。启动器自动保存登录凭证，不需要浏览器开发者工具。
3. 设置管理员密码，点击“启动一起听”。服务就绪后自动打开听歌页面（可在高级设置关闭）。
4. 在听歌页面设置房间密码。同一网络的朋友使用启动器提供的局域网地址；异地朋友需要事先配置可访问的公网/穿透地址，并填写在“公网访问地址”中。
5. 换账号后，若后台正在运行，点击“应用并重启”。重启会短暂中断正在听歌的连接。

二维码过期或网络错误时可以刷新。取消扫码不会更换已有账号。“检查状态”可验证当前保存的账号，检查失败与账号失效会分别提示。会员曲目与音质仍受登录账号权益限制。

## 这次增加了什么

- 启动器内显示网易云二维码、显示扫码状态、成功后自动保存 Cookie。
- 账号状态检查；已有 Cookie 仍可手动输入，默认隐藏输入区域。
- 保存配置、上一份配置备份、应用并重启。
- 一键启动/停止、HTTP 就绪检查、端口冲突提示、后台进程隐藏窗口。
- 复制局域网/已配置的分享地址、就绪后自动打开页面。
- Cookie 与管理员密码通过子进程环境传入，不放在命令行参数里；界面日志隐藏凭证。
- 服务使用整合版所在目录保存数据，不受快捷方式“起始位置”影响；停止时清理本启动器启动的进程树。

## 本地文件

`launcher_config.json` 保存账号 Cookie 和管理员密码，`.bak` 是上一份配置，同样含私人信息；`data/` 保存播放队列与聊天记录，`cached_media/` 是音乐缓存。这些内容不应放进公开源码包。配置是本地明文文件，未宣称加密。

本次本机试用包复用了原安装中的 MusicParty **1.3.9** 后台、网易云 API、Java 21 与 FFmpeg 7.0.1；没有把它标记为从当前后台源码重建。上游源码基准：`9969835fba5611d72f44e4c1030e0d96c6af55db`。

## 构建启动器

需要 Node.js、Go 1.24.x、Wails CLI v2.12.0，以及一套受信任的 MusicParty 配套组件。运行脚本会检查所需文件，再复制组件到已被 Git 忽略的 `launcher/bin`；不会复制账号配置。

```powershell
go install github.com/wailsapp/wails/v2/cmd/wails@v2.12.0
.\scripts\build-integrated.ps1 -RuntimeDirectory '你的原版目录\bin'
```

构建输出：`launcher/build/bin/MusicParty.exe`。每次修改 Go 绑定时必须运行 Wails 构建，不能只执行前端构建。`launcher/go.sum` 和前端 lockfile 已纳入版本管理。Go 1.27 与这版 Wails 的绑定生成器在本机不兼容，当前已验证工具链为 Go 1.24.13。

这条构建路径只重建启动器。若要重建网页及 Java 后台，可沿用上游流程（Java 21 / Maven / Node.js），将生成的 `server.jar` 放入组件目录，再构建启动器。需要保留 FFmpeg、JRE 与网易云接口的上游声明及相应许可证；参见 `NOTICE-INTEGRATED.md`。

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

实际验证结果见 `docs/INTEGRATED-VALIDATION.md`。
