param(
    [Parameter(Mandatory = $true)] [string] $RuntimeDirectory,
    [string] $ReleaseVersion, [string] $UpdatePublicKey
)
$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
. (Join-Path $PSScriptRoot 'integrated-runtime.ps1')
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
$files = @(Get-IntegratedRuntimeFiles $targetRuntime)
. (Join-Path $PSScriptRoot 'webview-memory.ps1')
$priorDebug = $env:GODEBUG
$priorFlags = $env:GOFLAGS
Push-Location $launcherRoot
try {
    Enable-ListenTogetherWebviewBuild
    $flags=@()
    if ($ReleaseVersion -or $UpdatePublicKey) {
        if ($ReleaseVersion -notmatch '^\d+\.\d+\.\d+$' -or $UpdatePublicKey -notmatch '^[0-9a-f]{64}$') { throw '请提供公开版本号和 64 位十六进制更新公钥' }
        $flags=@('-ldflags',"-X main.releaseVersion=$ReleaseVersion -X main.updatePublicKey=$UpdatePublicKey")
    }
    wails build -trimpath -platform windows/amd64 -tags split_runtime @flags
    if ($LASTEXITCODE -ne 0) { throw '启动器构建失败' }
    go test -tags split_runtime ./...
    if ($LASTEXITCODE -ne 0) { throw '测试失败' }
    go vet -tags split_runtime ./...
    if ($LASTEXITCODE -ne 0) { throw '静态检查失败' }
    $output = Join-Path $launcherRoot 'build/bin'
    foreach ($file in $files) {
        $destination = Join-Path $output "bin/$($file.Name)"
        New-Item -ItemType Directory -Path (Split-Path -Parent $destination) -Force | Out-Null
        Copy-Item -LiteralPath $file.Path -Destination $destination -Force
    }
    $exe = Join-Path $output 'ListenTogether.exe'
    (Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash | Set-Content -LiteralPath (Join-Path $output '.split-runtime-exe') -Encoding ascii
    Write-Host "构建完成：$exe（请保留同目录的 bin）"
} finally {
    $env:GODEBUG = $priorDebug
    $env:GOFLAGS = $priorFlags
    Pop-Location
}
