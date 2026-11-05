param()
$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
$executable = Join-Path $projectRoot 'launcher\build\bin\MusicParty.exe'
if (-not (Test-Path -LiteralPath $executable -PathType Leaf)) { throw '请先运行 build-integrated.ps1' }
$destination = Join-Path $projectRoot 'delivery\MusicParty-Integrated-Friends'
New-Item -ItemType Directory -Path $destination -Force | Out-Null
# Archive only this explicit allowlist, never an arbitrary runtime folder.
$files = @('MusicParty.exe','README-INTEGRATED.md','NOTICE-INTEGRATED.md','cloudflared-release.json','CLOUDFLARED-LICENSE.txt','开始使用.txt','build-manifest.json')
Copy-Item -LiteralPath $executable -Destination (Join-Path $destination 'MusicParty.exe') -Force
foreach ($name in @('README-INTEGRATED.md','NOTICE-INTEGRATED.md','cloudflared-release.json')) {
    Copy-Item -LiteralPath (Join-Path $projectRoot $name) -Destination (Join-Path $destination $name) -Force
}
Copy-Item -LiteralPath (Join-Path $projectRoot 'third-party\cloudflared\LICENSE') -Destination (Join-Path $destination 'CLOUDFLARED-LICENSE.txt') -Force
@'
1. 把压缩包完整解压到可写文件夹，再双击 MusicParty.exe。
2. 点击“扫码登录”，用手机网易云音乐确认你自己的账号；设置管理员密码。
3. 点击“启动一起听”，在听歌页面设置房间密码。
4. 异地一起听：点击“开启远程房间”，等待就绪，再点击“复制远程邀请链接”。把链接和房间密码发给朋友。
5. 朋友用浏览器打开邀请链接即可。作为房主的这台电脑需保持联网并运行。
6. “关闭远程房间”会停用邀请链接，本机听歌可继续；停止一起听或退出启动器也会关闭远程连接。
7. 重新开启或应用并重启后，请重新复制和发送邀请链接。
8. 听歌页“设置”可调个人主题、歌词译文和“沉浸播放”；“房间管理”验证管理员密码后，可开放成员调整全房间进度。
9. 想在朋友房间使用自己的网易云红心：在自己的整合版扫码，再在“加入朋友的房间”粘贴邀请链接。拇指是房间点赞，红心是个人网易云收藏；歌单搜索导入方式保持原样。
10. 播放页面默认在独立窗口最大化打开，保留任务栏；顶部空白处可拖动、双击最大化／还原，右上角提供窗口按钮。关闭播放窗口后房间继续运行，退出启动器才会停止配套服务。
11. 基础页“音质”卡片可查看并进入房主播放音质设置。所有成员跟随房主音源；修改后需保存并应用重启，实际档位依账号和歌曲而定。
12. 扫码页可随时刷新二维码；退出房主播放账号不会中断房间，运行中的旧播放会话需应用重启后更新。网页个人收藏账号可单独退出。
13. 本机声音卡住时会自动尝试恢复；失败后使用播放栏的本机重试入口。复制播放诊断可帮助排查，诊断不含账号、密码或完整音频链接。
14. 封面不可用时可点“重试封面”，正常封面也有“刷新封面”。刷新只作用于当前封面和取色，不中断声音。

第一次打开可能需要准备配套组件。临时隧道有网络波动，失败时可以重新开启。
高级设置中的公网地址用于已有固定域名的情况，使用“开启远程房间”无需手填。
本分发包没有预装任何账号、密码或聊天记录。
后续生成的 launcher_config.json、.bak、personal_account.json、localweb_ports.json、data 和 cached_media 属于你的本机数据，不要整体转发。
远程房间默认关闭，不安装系统服务，不修改防火墙或系统代理。
'@ | Set-Content -LiteralPath (Join-Path $destination '开始使用.txt') -Encoding utf8
$release = Get-Content -LiteralPath (Join-Path $projectRoot 'cloudflared-release.json') -Raw | ConvertFrom-Json
$runtimeJar = Join-Path $projectRoot 'launcher\bin\server.jar'
Add-Type -AssemblyName System.IO.Compression.FileSystem
$jarArchive = [IO.Compression.ZipFile]::OpenRead($runtimeJar)
try {
    $manifestReader = [IO.StreamReader]::new($jarArchive.GetEntry('META-INF/MANIFEST.MF').Open())
    try { $jarManifest = $manifestReader.ReadToEnd() } finally { $manifestReader.Dispose() }
    $versionMatch = [regex]::Match($jarManifest, '(?m)^Implementation-Version:\s*([^\r\n]+)')
    if (-not $versionMatch.Success) { throw '后台 JAR 缺少版本信息' }
    $backendVersion = $versionMatch.Groups[1].Value.Trim()
} finally { $jarArchive.Dispose() }
@{
    variant = 'MusicParty integrated Windows - clean friend trial'
    upstream = 'PluvIIter/MusicParty@9969835fba5611d72f44e4c1030e0d96c6af55db'
    backend = $backendVersion
    source_commit = (git -C $projectRoot rev-parse HEAD).Trim()
    backend_sha256 = (Get-FileHash -LiteralPath $runtimeJar -Algorithm SHA256).Hash.ToLowerInvariant()
    launcher_sha256 = (Get-FileHash -LiteralPath $executable -Algorithm SHA256).Hash.ToLowerInvariant()
    cloudflared = $release
    private_data_included = $false
} | ConvertTo-Json -Depth 5 | Set-Content -LiteralPath (Join-Path $destination 'build-manifest.json') -Encoding utf8
$archivePaths = $files | ForEach-Object { Join-Path $destination $_ }
$zipPath = Join-Path $projectRoot 'delivery\MusicParty-Integrated-Friends.zip'
Compress-Archive -LiteralPath $archivePaths -DestinationPath $zipPath -Force
Write-Host ('给朋友发送这个文件：' + $zipPath)
