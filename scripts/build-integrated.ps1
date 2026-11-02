param(
    [Parameter(Mandatory = $true)] [string] $RuntimeDirectory
)
$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
$runtimeRoot = (Resolve-Path -LiteralPath $RuntimeDirectory).Path
foreach ($relative in @('server.jar', 'netease-api.exe', 'ffmpeg.exe', 'jre\bin\java.exe')) {
    if (-not (Test-Path -LiteralPath (Join-Path $runtimeRoot $relative) -PathType Leaf)) {
        throw "配套组件缺失：$relative"
    }
}
foreach ($command in @('go', 'npm', 'wails')) {
    if (-not (Get-Command $command -ErrorAction SilentlyContinue)) { throw "请先安装 $command，并加入 PATH" }
}
$launcherRoot = Join-Path $projectRoot 'launcher'
$targetRuntime = Join-Path $launcherRoot 'bin'
if ([IO.Path]::GetFullPath($runtimeRoot).TrimEnd('\') -ne [IO.Path]::GetFullPath($targetRuntime).TrimEnd('\')) {
    New-Item -ItemType Directory -Path $targetRuntime -Force | Out-Null
    foreach ($name in @('server.jar','netease-api.exe','ffmpeg.exe','jre')) {
        Copy-Item -LiteralPath (Join-Path $runtimeRoot $name) -Destination $targetRuntime -Recurse -Force
    }
}
& (Join-Path $PSScriptRoot 'fetch-cloudflared.ps1') -DestinationDirectory $targetRuntime
Push-Location $launcherRoot
try {
    wails build -platform windows/amd64
    if ($LASTEXITCODE -ne 0) { throw '启动器构建失败' }
    go test ./...
    if ($LASTEXITCODE -ne 0) { throw '测试失败' }
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw '静态检查失败' }
    Write-Host ('构建完成：' + (Join-Path $launcherRoot 'build\bin\MusicParty.exe'))
} finally { Pop-Location }
