# Wails v2.12 does not expose its controller. Compile a small UI-thread adapter
# alongside its Windows frontend without modifying downloaded modules.
function Enable-ListenTogetherWebviewBuild {
    $module = 'github.com/wailsapp/wails/v2'
    $dir = go list -m -f '{{.Dir}}' $module
    if ($LASTEXITCODE -or !$dir) { throw '无法定位 Wails 模块' }
    $source = Join-Path $PSScriptRoot 'wails/listentogether_windows.go'
    $target = Join-Path $dir 'internal/frontend/desktop/windows/listentogether_windows.go'
    $overlay = Join-Path $PWD 'build/webview.overlay.json'
    $map = @{Replace = @{$target = $source}} | ConvertTo-Json -Depth 3
    [IO.File]::WriteAllText($overlay, $map, [Text.UTF8Encoding]::new($false))
    # Go 1.24 otherwise indexes the unmodified module cache before seeing the overlay.
    $env:GODEBUG = ($env:GODEBUG + ',goindex=0').TrimStart(',')
    $env:GOFLAGS = ($env:GOFLAGS + ' "-overlay=' + $overlay + '"').Trim()
    $files = go list -f '{{.GoFiles}}' "$module/internal/frontend/desktop/windows"
    if ($LASTEXITCODE -or $files -notmatch 'listentogether_windows\.go') {
        throw '当前 Go 工具链没有编译 WebView2 适配器，请使用已验证的 Go 1.24.13'
    }
}
