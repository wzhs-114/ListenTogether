# Isolated hidden WebView2 test. Needs the built launcher frontend and production room JAR.
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
. (Join-Path $PSScriptRoot 'webview-memory.ps1')
$qa = Join-Path $root '.tools/qa/tint30'
[void][IO.Directory]::CreateDirectory($qa)
$exe = Join-Path $qa 'memory.test.exe'
$priorDebug = $env:GODEBUG
$priorFlags = $env:GOFLAGS
Push-Location (Join-Path $root 'launcher')
try {
    Enable-ListenTogetherWebviewBuild
    go test -c -trimpath -tags 'desktop,production,split_runtime' -o $exe .
    if ($LASTEXITCODE) { throw '无法构建 WebView2 测试' }
    node (Join-Path $PSScriptRoot 'qa-window-memory.cjs') $exe
    if ($LASTEXITCODE) { throw 'WebView2 内存与播放测试失败' }
} finally {
    $env:GODEBUG = $priorDebug
    $env:GOFLAGS = $priorFlags
    Pop-Location
}
