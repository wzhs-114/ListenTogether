# ListenTogether · 远程邀请与更新验收

2026-12-26 · Windows x64 · 内部 webui.34 · 开发基线 `1144f24`。

## 公开版本约定

主分支为 `main`。公开版本使用三段数字，独立于内部构建号。标签沿用 `listentogether-vX.Y.Z`，试用阶段在 GitHub 标为 Pre-release，保留上一个稳定版的 Latest 标记。

| 发生的变化 | 发行方式 |
| --- | --- |
| 预发布通过长测，程序和附件均无需改动 | 原版转正，沿用标签和下载链接，设为最新稳定版。 |
| 仅修改 GitHub 发行说明 | 直接编辑说明，版本号不变。 |
| 已公开的程序或附件需要修正 | 递增修订号，例如 1.1.0 → 1.1.1，重新预发布。 |
| 增加向后兼容的功能 | 递增次版本号，例如 1.1.x → 1.2.0。 |
| 引入不兼容的重大变化 | 递增主版本号，例如 1.x → 2.0.0，并说明迁移方式。 |

同一公开版本只对应一套文件。保留已发布的标签和原始附件，便于核对用户实际安装的构建、制作差分包和回退。仅更改内部实现时按对用户的影响选版号。参照[语义化版本规范](https://semver.org/lang/zh-CN/)。

## 2026-12-26 · webui.35 本机开房入口修正

v1.1.0 在已初始化的房间里把所有人都写成了「受邀加入朋友的听歌房」。本机无密码房间和已验证缓存密码的房间均可复现。房间初始化状态由全体成员共享，无法识别谁从启动器开房。管理员仍需单独验证。

启动器把打开方式写入本机页面的 `data-room-entry` 属性。自己开房显示「进入我的听歌房」，通过启动器赴约保留受邀提示，直接用浏览器访问显示「进入听歌房」。该属性仅用于展示。初次初始化、房间密码、管理员验证和邀请服务保持独立。本机连接成功时，异地邀请仍需以启动器的「远程邀请已就绪」为准。

本地构建通过 209 项网页测试、195 项 Java 测试、Go 分离构建测试和静态检查。`TestRoomEntryFollowsLauncherEvenWhenAddressIsReused` 覆盖同一地址反复切换入口，`scripts/qa-webui-browser.cjs` 覆盖三种页面文案和双端播放。另用合成房间、两个本机网关和一个浏览器直连验证三端互见、管理员验证隔离、错误密码拦截、慢响应和断线重试。首次设密后重新进入，窄屏朋友端输入密码加入也通过。未在本轮建立公网隧道。

此修复随 v1.1.1 预发布，后台内部编号为 webui.35。保留 v1.1.0 的原标签和附件。房主更新后即可看到新入口，朋友可以继续使用旧客户端或浏览器。更新前请先结束当前听歌房，正常退出启动器。

## 2026-12-26 预发布与主分支改名

[v1.1.0](https://github.com/wzhs-114/ListenTogether/releases/tag/listentogether-v1.1.0) 已按 `21800a3` 预发布。Windows 包、离线更新包和 Java 源码附件的远端摘要与本地一致，匿名分段下载检查通过。用户初试未发现问题，等待本地长测。[v1.0.0](https://github.com/wzhs-114/ListenTogether/releases/tag/listentogether-v1.0.0) 仍为最新稳定版。

GitHub 默认分支从 `integrated-login` 更名为 `main`，远端提交保持 `1144f24`。本地 `main` 跟踪 `origin/main`，保留上游 `master`。改名未移动发行标签。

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

## v1.1.0 按需补齐组件的本地发行候选（2026-12-26）

保留 `6690e64` 的启动器、房间服务和全部运行组件。只重建本项目的首次使用工具和配套更新器，未重编第三方组件。候选包在本机 `delivery/ListenTogether-v1.1.0-candidate/`。本轮未推送、发布、安装或注入正式更新公钥。

| 本地文件 | 大小 | 使用范围 |
| --- | ---: | --- |
| `ListenTogether-v1.1.0-Windows-x64.zip` | 89.2 MiB | 新用户解压后运行首次使用工具。支持分段时实测补齐 119.5 MiB。 |
| `ListenTogether-Update-v1.0.0-to-v1.1.0.zip` | 33.8 MiB | 已完成首次准备的原版 v1.0.0，复用本机 189 项运行文件。 |
| `ListenTogether-v1.1.0-Java-Sources.zip` | 110.4 MiB | 与 Windows ZIP 在同一 Release 共同提供。普通用户无需下载。 |

### 选型与证据

- [Temurin 21.0.12+8](https://github.com/adoptium/temurin21-binaries/releases/tag/jdk-21.0.12%2B8) 原版 JDK 与上游使用的模块清单一致。首次 jlink 比对仅 `lib/modules` 不同，解开 17,390 项后定位到 19 个生成类的末尾属性。按 [复现步骤](TEMURIN-RUNTIME.md) 固定裁剪工具的参数后，185 个文件与原包全部逐字节匹配。未从源码重新编译 JDK。另核对源码归档及 Temurin 构建仓库提交。
- 在 JRE 内按 Windows 文件产品信息核到 49 个 Microsoft 文件。鉴于 [Microsoft 的再分发条件](https://learn.microsoft.com/en-us/cpp/windows/redistributing-visual-cpp-files/)，保留由上游补齐的路径。其余 136 项随程序包提供，保留模块声明，打包脚本锁定清单和对应源码。更换 JRE 时必须重新核对。
- [Gyan 7.0.1](https://github.com/GyanD/codexffmpeg/releases/tag/7.0.1) 的 Windows 预编译原件可取得，但尚未核齐静态链接库对应的源码和构建材料。[API Enhanced](https://github.com/NeteaseCloudMusicApiEnhanced/api-enhanced) 已归档，原可执行文件中含 LGPL 依赖，尚未验证其完整可替换材料。两项继续从 [MusicParty v1.3.9](https://github.com/PluvIIter/MusicParty/releases/tag/v1.3.9) 按需取回。上游提供下载不等于取得重新托管授权。本记录不对全部第三方权利作法律保证。
- Windows 包中缺少的 51 项合并成 5 个区间。严格校验 HTTP 206 范围及最终文件摘要。已收到部分数据时，同一进程对每段最多再续两次，退出后不保留临时片段。HTTP 200 则直接使用该响应并校验约 202 MiB 的完整上游文件。准备工具从不执行上游主程序。离线可放置同名原件。已准备好的组件可重复校验。

### 回归及界限

1. 设置 `LISTENTOGETHER_QA_UPSTREAM` 为上游原件的绝对路径，执行 `go test scripts/prepare-runtime/main.go scripts/prepare-runtime/main_test.go` 以及相同文件的 `go vet`。模拟了中途截断及续传、异常范围、429、错误长度、整文件回退。实际 GitHub 下载走 206。损坏源码输入、替换或多出的 Java 文件均被拒绝。
2. `python scripts/qa-public-package.py <Windows包> <原构建完整包> <上游原件> --online` 在隔离目录验证真实下载、本地原件、重复准备、单个缺失、清单篡改、已有文件冲突和源码附件。全部 189 项与原构建一致。未带 Java 的兼容打包模式通过本地原件测试。
3. 使用与 GitHub 资产摘要一致的 v1.0.0 包，在隔离目录从原件准备一次，移走原件并给子进程设置不可达的 HTTP/HTTPS 代理。更新后再次运行 `首次使用.exe --prepare-only` 成功，确认主程序、后台、工具、清单、189 项组件和测试数据。另用 `qa-update-locks.py` 复测持久占用回退、短暂占用恢复、升级后离线准备。未断开整机网络。
4. 使用升级后的 Java 与 JAR 运行 `qa-webui-browser.cjs`。本地合成房间的两个 Chrome 上下文通过歌词、沉浸、管理员和成员拖动、暂停、小幅跳转、切歌、后台恢复和重连检查。没有真实账号、公网房或异地联调。

回退打包方式可撤销本次打包提交，保留旧版成品。正式发布前仍需核对上游的可用性、附件和版本链接。启用在线更新时须以正式公钥重新构建并复测。原本机完整包不能替代上述候选文件直接上传。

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
