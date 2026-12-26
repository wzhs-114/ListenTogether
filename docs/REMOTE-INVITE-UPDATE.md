# ListenTogether · 远程邀请与更新验收

2026-12-26 · Windows x64 · 内部 webui.34 · 开发基线 `1144f24`。公开版本号独立管理。本轮只产出本地试用包。

## 远程邀请

旧版开房有两个独立的出站阶段。Cloudflare 在 HTTPS 443 上分配链接，随包连接器随后走 HTTP/2 的 TCP 7844 建立隧道。收到 429 时改本机房间端口没有帮助。旧版需要 TUN 接管申请的结论不再适用于本版。

| 阶段 | 处理与限制 |
| --- | --- |
| 申请链接 | 沿用加入朋友房间时的 WinHTTP 静态代理解析，每次按目标域名重新读取当前 Windows 用户的手动代理和例外规则。无代理时沿用连接器原路径。未实现 PAC、自动发现和代理账号登录。 |
| 使用代理 | 复用固定的 [cloudflared 2026.10.7](https://github.com/cloudflare/cloudflared/blob/2026.10.7/cmd/cloudflared/tunnel/cmd.go) 的 `--quick-service`。一次性回环入口只接收空的 POST，目标固定为 HTTPS 的邀请接口，拒绝重定向，20 秒内关闭。不自动切换出口重试。 |
| 隧道 | 连接器继续管理凭证、节点选择、重连与正常路由。代理工具的 TUN 和路由规则仍可能影响 7844。只在用户展开时说明兼容工具的分流规则。 |
| 检测 | 并发 HEAD / 和两个区域的 TLS 握手，合计最多等待 5 秒。握手沿用连接器的 SNI 与 [专用根证书](https://github.com/cloudflare/cloudflared/blob/2026.10.7/tlsconfig/cloudflare_ca.go)，不写系统证书库。HTTPS 有响应只说明路径可达。检测不申请链接，也无法验证配额、隧道注册或朋友能否入房。 |

### 本轮证据

- 实机当时系统代理和 TUN 同时开启。随包连接器经过回环入口，首跳 TCP 对端确认为 Windows 指定的本机代理。测试把公网请求替换为 HEAD，返回本地模拟 429，向公网申请链接 0 次。最近一次默认网络与代理各 585 ms，两个隧道节点分别 334 和 342 ms，总耗时约 0.59 秒。默认网络可能也被 TUN 接管，不能用这些时延推断出口。
- 纯回环对照使用随包连接器、HTTP CONNECT 代理、本地 TLS 服务，收到一次合法 POST，模拟 429 正确提示。另测 200、重定向、重复和错误路径、超时、失败阶段。仍待实机关闭 TUN、保留系统代理后，在获准的真实远程房间验证分配与入房。
- 启动器模拟桥接的无头 Chrome 验证了深浅两种模式、960 和 1280 宽度、刷新时保留旧值和 0 ms、规则复制、手动重试及更新设置。真实本机后台和双浏览器验证了宽屏 Vzhs、歌词、拖动同步、暂停、后台恢复与重连。Java 195 项、Web 209 项、Go 测试与 vet 通过。
- 默认署名、装饰字及 Windows 文件属性使用 Vzhs。旧配置仅迁移已知旧默认值，保留自定义与空白。保留上游许可、包路径与仓库账号。
- WebView2 浏览器进程异常退出时，只有启动时检测到 RTSS 才附加兼容提示。未改动 RTSS，未诱发真实崩溃。

复测时在 `launcher` 目录执行以下 PowerShell 命令。最后一行需要系统代理和外网，测试自身不启动公网房间。

```powershell
$env:LT_CF_FIXTURE = (Resolve-Path 'build/bin/bin/cloudflared.exe').Path
$env:MUSICPARTY_CLOUDFLARED_SMOKE = $null
go test -count=1 -tags split_runtime ./...
go vet -tags split_runtime ./...
$env:LT_VERIFY_NETWORK = '1'
go test -count=1 -tags split_runtime -v -run 'TestSystemInviteRoute|TestBundledSystemProxyHead' . ./pkg/tunnel
```

构建启动器前端后，从仓库根目录运行 `node scripts/qa-launcher-network.cjs`。脚本使用项目的 Playwright 与本机无头 Chrome。截图中的时延和更新状态为模拟值。

## 手动更新与找回目录（2026-12-26，webui.34 启动器第二版）

用户只需解压更新包并双击 ListenTogether-Update.exe。找不到时，保持提示窗口打开，像平时一样打开旧版。更新器识别后会提示正常退出，等启动器、播放窗口和配套服务关好，再让用户点「开始更新」。用户始终可以取消或手动选择。只有点「开始更新」才会写入程序文件。自动更新仍按当前程序所在目录静默执行。

- 新启动器在配置与运行组件准备成功后，将本次路径写入当前 Windows 用户的 `profile/last-launcher.txt`。沿用项目的用户目录，独立于口令仓初始化标记。隔离验收版、播放子窗口不写。没有常驻服务。
- 手动更新器检查同目录和运行中的旧版，结合上次位置、快捷方式与常用目录查找。多份时优先提示上次使用的副本。路径只供定位，保留磁盘类型、备份目录过滤和版本校验。同名、内容不符、缺少配套后台时都不会自动选中。
- 查找不到时使用 Windows 的进程快照与 [QueryFullProcessImageNameW](https://learn.microsoft.com/windows/win32/api/winbase/nf-winbase-queryfullprocessimagenamew)，每 550 毫秒检查一次，文件校验放在工作线程。识别后固定目录，不强制结束任何进程。等待期间不重复扫描磁盘。
- 用 [Win32 对话框](https://learn.microsoft.com/windows/win32/api/winuser/nf-winuser-dialogboxindirectparamw) 和原生按钮绘制海岸界面。按本机 07:00 和 19:00 切换，原生文件选择和异常详情继续使用系统窗口。运行时不依赖 WebView2。品牌图变化后在仓库根目录运行 `node scripts/generate-update-art.cjs` 重新生成两张离线背景。
- 隔离桌面验证了 v1.0.0 在多层中文目录、无快捷方式、无历史记录的情况下，打开旧版约 1 至 2 秒后识别，正常关闭后确认，验证主程序和后台，重新打开新版记住目录。另测多副本、手选、取消、失效路径、同大小错误文件和备份跳过。首次测试误把同名隐藏窗口当作主窗口，按完整标题重测通过。连续抓图时过早采集会得到空白，改为等待控件内容就绪后检查晨光与夜色各四个状态。未测多屏混合缩放。
- 更新包沿用公开版和完整离线版各自的清单。公开版的首次使用工具和对应清单一起更新。打包自动跑 `scripts/update/discovery_windows_test.go`。本轮试用包不启用线上检查，保留旧包和回退备份。

## v1.0.0 到 v1.1.0 的本地安装（2026-12-26）

本次只支持 [GitHub v1.0.0](https://github.com/wzhs-114/ListenTogether/releases/tag/listentogether-v1.0.0) 对应的原版程序。较早的内部版本使用完整包。已从 GitHub Release 的资产信息核对本地归档的文件名、大小和 SHA-256，原启动器、后台与全部 189 项运行组件摘要均与对应完整包一致。Windows 文件版本和发行清单使用 1.1.0，后台内部标识沿用 webui.34。

给 `scripts/package-update.py` 同时传入 `--public-base <v1.0.0 公开包>` 和 `--base <同期完整包>`，打包时校验启动器、后台和组件一致性，更新说明使用公开版号。使用 `--public-target <v1.1.0 公开包>` 配齐首次使用工具和清单。v1.0.0 需要手动运行一次更新器。该次本地构建未配置线上签名密钥。

## 退出时更新

- v1.0.0 仍需一次手动升级。试用包未注入正式公钥，不联网检查更新。只有带公开版本和公钥的正式构建才显示软件更新。默认自动下载，可改为仅提醒或手动，也可取消当次安装。
- 从固定 GitHub Release 地址获取清单，校验 Ed25519 签名、版本、支持的旧启动器、大小与 SHA-256。退出后才替换。旧版运行组件变化时改用完整包。只有启动器变化时不重复下载后台。
- 以 v1.0.0 的启动器、首次使用工具和清单，配合 .33 的本地运行组件做隔离演练。测试密钥签名，下载由本地文件模拟，更新程序实际在 Windows 执行。运行时启动器未变，父进程退出后更新，首次使用工具通过 `--prepare-only`，数据标记保留。本次测试更新程序约 43.8 MB，包含重建的后台。未验证线上分发。
- 更新测试最初在核验文件时碰到最终替换失败，观察到自动回退。现对 Windows 短暂文件占用最多额外等 1.2 秒。实测约 300 ms 释放后成功，持续占用时原始五个文件逐一比对通过。没有模拟中途断电。回退时退出程序，用同一个 `ListenTogether-backup-*` 中的旧文件恢复，server.jar 放回 bin，其他文件放回根目录。

### 后续正式构建

1. 在发布机的 `launcher` 目录运行 `go run ../scripts/sign-update/main_windows.go -key <仓库和交付目录之外的绝对路径> -init`。仅首次初始化，后续去掉 `-init` 读取相同公钥。私钥文件由当前 Windows 用户的 DPAPI 加密，保留可恢复的原账户和密钥备份，不随包分发。
2. 使用 `scripts/build-integrated.ps1 -RuntimeDirectory <运行组件目录> -ReleaseVersion X.Y.Z -UpdatePublicKey <公钥十六进制>`，按原流程生成完整 ZIP 和同版本公开 ZIP，留存每版完整 ZIP 供差分。内部编号与 X.Y.Z 分离。
3. 制作更新时给原 `scripts/package-update.py` 的 `--base`、`--target`、`--xdelta-archive`、`--output` 额外传入 `--public-target <公开 ZIP>` 和 `--signing-key <私钥路径>`。用 `python scripts/qa-update-locks.py --base <旧完整包> --public-base <旧公开包> --public-target <新公开包> --updater <本机构建的更新程序>` 测试有后台变化的版本，脚本只在临时副本内运行。
4. 发行前核对签名、版本和资产。客户端使用 `listentogether-vX.Y.Z` 标签，最新稳定 Release 需同时提供 `listentogether-update.json` 与 `ListenTogether-Update.exe`，保留完整下载方案和第三方许可。新私钥无法给只信任旧公钥的客户端直接签发更新。
