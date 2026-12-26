param([string] $OutputPath, [string] $BuildDirectory)
$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
. (Join-Path $PSScriptRoot 'integrated-runtime.ps1')
$build = Join-Path $projectRoot 'launcher/build/bin'
if ($BuildDirectory) { $build = (Resolve-Path -LiteralPath $BuildDirectory).Path }
$executable = Join-Path $build 'ListenTogether.exe'
$marker = Join-Path $build '.split-runtime-exe'
if (!(Test-Path -LiteralPath $executable -PathType Leaf) -or !(Test-Path -LiteralPath $marker -PathType Leaf)) {
    throw '请先运行 build-integrated.ps1 生成分离运行组件的启动器'
}
$launcherHash = (Get-FileHash -LiteralPath $executable -Algorithm SHA256).Hash.ToLowerInvariant()
if ((Get-Content -LiteralPath $marker -Raw).Trim() -ne $launcherHash) { throw '启动器已不是分离构建，请重新运行 build-integrated.ps1' }
$runtime = Join-Path $build 'bin'
$runtimeFiles = @(Get-IntegratedRuntimeFiles $runtime)
$quickStart = @'
1. 把压缩包完整解压到可写文件夹，保留同目录的 bin，再双击 ListenTogether.exe。
2. 在「我来开房」设置管理员密码，按需点「扫码登录」或「B 站扫码登录」；房主登录即可为房间提供对应音源。
3. 点击「启动本机听歌房」，在听歌页面设置房间密码。
4. 异地一起听：点击“开启远程房间”，等待就绪，再点击“复制远程邀请链接”。把链接和房间密码发给朋友。
5. 朋友用浏览器打开邀请链接即可。作为房主的这台电脑需保持联网并运行。
6. “关闭远程房间”会停用邀请链接，本机听歌可继续；停止一起听或退出启动器也会关闭远程连接。
7. 重新开启或应用并重启后，请重新复制和发送邀请链接。
8. 听歌页“设置”可调个人主题、歌词译文和“沉浸播放”；“房间管理”验证管理员密码后，可开放成员调整全房间进度。
9. 想在朋友房间使用自己的网易云红心：在自己的整合版扫码，再在「我去赴约」粘贴邀请链接。拇指是房间点赞，红心是个人网易云收藏；选择歌单后可搜歌名或歌手，结果不足时点“继续搜索剩余曲目”。
10. 播放页面默认在独立窗口最大化打开，保留任务栏；顶部空白处可拖动、双击最大化／还原，右上角提供窗口按钮。关闭播放窗口后房间继续运行，退出启动器才会停止配套服务。
11. 「网易云房主音源」旁显示当前音质；在右上角「接口与音质」调整「房主播放音质上限」后点「保存配置」。已开房时需点「应用并重启」。所有成员跟随房主音源，实际档位依账号和歌曲而定。
12. 扫码页可随时刷新二维码；退出房主播放账号不会中断房间，运行中的旧播放会话需应用重启后更新。网页个人收藏账号可单独退出。
13. 两种音源可以进同一个队列。想按人轮流抽歌，在房间管理里使用“随机播放”与“公平模式”；B 站未准备好的曲目会等待。
14. 在独立播放窗口的“设置 → 歌词 → 桌面歌词”打开无底框的置顶歌词。可直接拖字移动；锁定后鼠标穿透。
15. 本机声音卡住时可在播放栏选择“本机等缓冲”或重试，不会暂停朋友。歌词暂时失败会自动重试，也可手动点“重试歌词”。后台画面优化可在“设置 → 播放与同步”开关。
16. 封面可单独重试或刷新，不中断声音。桌面普通布局下，将鼠标移到封面上即可看到刷新按钮。
17. 开房、邀请、加入房间或扫码出错时，打开 ListenTogether.exe 同目录的 service-lifecycle.log，按时间找故障附近几行；无需发送邀请链接或配置文件。
18. 提示端口不可用时，先看占用进程和 PID。要保留原程序，或遇到 Windows 保留端口，点右上角「高级设置」，改「服务端口」（例如 8081）或「网易云接口端口」（例如 3001），点弹窗底部的「保存配置」，再点「启动本机听歌房」或重试扫码。

19. 启动器默认 07:00 显示晨光，19:00 切换夜色。右上角可预览或更改。播放页在“设置 → 外观”单独设置明暗、封面取色与沉浸播放。
20. 远程邀请不顺时，先点「网络检测」。开启 Windows 系统代理后，申请链接会自动跟随手动代理设置，不用特意开 TUN。若提示 7844 连不上，展开「代理设置与端口分流」查看建议。无需改本机房间端口。

bin 已包含运行组件，不必另装 Java、FFmpeg 或 Cloudflare。申请远程邀请链接遇到 HTTP 429 时，建议等 15 分钟再试。实际恢复时间由 Cloudflare 决定。本机播放和局域网一起听不受影响。
换新包时请先退出旧启动器。新版会沿用这位 Windows 用户的本机口令仓；首次没有找到旧包时，打开「接口与音质 → 从旧版文件夹导入…」，选中旧解压目录即可。
高级设置中的公网地址用于已有固定域名的情况，使用“开启远程房间”无需手填。
本分发包没有预装任何账号、密码或聊天记录。
%LOCALAPPDATA%\ListenTogether\profile 中的敏感登录凭证与管理员密码已使用 Windows DPAPI 绑定当前电脑与 Windows 账户加密存储。单独拷至其他电脑无法解密，本机文件及备份仍请勿外发。旧包导入后原文件不变，仍可能含明文。房间记录 data 和媒体缓存 cached_media 仍在 EXE 旁，不随口令仓迁移。
远程房间默认关闭，不安装系统服务，不修改防火墙或系统代理。
'@
$release = Get-Content -LiteralPath (Join-Path $projectRoot 'cloudflared-release.json') -Raw | ConvertFrom-Json
$runtimeJar = Join-Path $runtime 'server.jar'
Add-Type -AssemblyName System.IO.Compression.FileSystem
$jarArchive = [IO.Compression.ZipFile]::OpenRead($runtimeJar)
try {
    $manifestReader = [IO.StreamReader]::new($jarArchive.GetEntry('META-INF/MANIFEST.MF').Open())
    try { $jarManifest = $manifestReader.ReadToEnd() } finally { $manifestReader.Dispose() }
    $versionMatch = [regex]::Match($jarManifest, '(?m)^Implementation-Version:\s*([^\r\n]+)')
    if (-not $versionMatch.Success) { throw '后台 JAR 缺少版本信息' }
    $backendVersion = $versionMatch.Groups[1].Value.Trim()
} finally { $jarArchive.Dispose() }
$runtimeHashes = [ordered]@{}
foreach ($file in $runtimeFiles) {
    if ($file.Name -ne 'server.jar') {
        $runtimeHashes[$file.Name] = (Get-FileHash -LiteralPath $file.Path -Algorithm SHA256).Hash.ToLowerInvariant()
    }
}
if ($runtimeHashes['cloudflared.exe'] -ne $release.sha256) { throw 'Cloudflare 运行组件与固定版本不符' }
$manifest = @{
    variant = 'ListenTogether integrated Windows'
    release = (Get-Item -LiteralPath $executable).VersionInfo.ProductVersion
    runtime_layout = 'split-v1'
    runtime_sha256 = $runtimeHashes
    upstream_commit = '9969835fba5611d72f44e4c1030e0d96c6af55db'
    backend = $backendVersion
    source_commit = (git -C $projectRoot rev-parse HEAD).Trim()
    source_dirty = [bool](git -C $projectRoot status --porcelain --untracked-files=no)
    backend_sha256 = (Get-FileHash -LiteralPath $runtimeJar -Algorithm SHA256).Hash.ToLowerInvariant()
    launcher_sha256 = $launcherHash
    cloudflared = $release
    private_data_included = $false
} | ConvertTo-Json -Depth 5
if (!$OutputPath) { $OutputPath = Join-Path $projectRoot 'delivery/ListenTogether-Integrated-Friends.zip' }
$zipPath = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputPath)
$directory = Split-Path -Parent $zipPath
New-Item -ItemType Directory -Path $directory -Force | Out-Null
$temporary = Join-Path $directory ('.listentogether-' + [guid]::NewGuid().ToString('N') + '.tmp')
try {
    $zip = [IO.Compression.ZipFile]::Open($temporary, [IO.Compression.ZipArchiveMode]::Create)
    try {
        [IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip,$executable,'ListenTogether.exe') | Out-Null
        foreach ($name in 'LICENSE','LICENSE-UPSTREAM-MIT','README-INTEGRATED.md','NOTICE-INTEGRATED.md','cloudflared-release.json') {
            [IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip,(Join-Path $projectRoot $name),$name) | Out-Null
        }
        [IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip,(Join-Path $projectRoot 'third-party/cloudflared/LICENSE'),'CLOUDFLARED-LICENSE.txt') | Out-Null
        foreach ($file in $runtimeFiles) {
            [IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip,$file.Path,"bin/$($file.Name)") | Out-Null
        }
        foreach ($item in @{ '开始使用.txt' = $quickStart; 'build-manifest.json' = $manifest }.GetEnumerator()) {
            $writer = [IO.StreamWriter]::new($zip.CreateEntry($item.Key).Open(), [Text.UTF8Encoding]::new($true))
            try { $writer.WriteLine($item.Value) } finally { $writer.Dispose() }
        }
    } finally { $zip.Dispose() }
    if (Test-Path -LiteralPath $zipPath) {
        [IO.File]::Replace($temporary, $zipPath, [System.Management.Automation.Language.NullString]::Value)
    }
    else { [IO.File]::Move($temporary, $zipPath) }
} finally {
    if (Test-Path -LiteralPath $temporary) { Remove-Item -LiteralPath $temporary }
}
Write-Host ('完整整合包：' + $zipPath)
