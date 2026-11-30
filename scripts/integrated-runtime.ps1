# Only stage the shipped runtime, never an installation's mutable files.
function Get-IntegratedRuntimeFiles([string] $Root) {
    $direct = @('server.jar', 'netease-api.exe', 'ffmpeg.exe', 'cloudflared.exe', 'licenses/cloudflared/LICENSE', 'jre/release')
    $required = $direct + @('jre/bin/java.exe', 'jre/bin/server/jvm.dll', 'jre/lib/modules')
    foreach ($name in $required) {
        $file = Get-Item -LiteralPath (Join-Path $Root $name) -ErrorAction SilentlyContinue
        if (!$file -or $file.PSIsContainer -or !$file.Length -or ($file.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
            throw "配套组件缺失或不完整：bin/$name"
        }
    }
    foreach ($name in $direct) {
        [pscustomobject]@{ Name = $name; Path = (Join-Path $Root $name) }
    }
    foreach ($subdir in 'bin','conf','legal','lib') {
        $tree = Get-Item -LiteralPath (Join-Path $Root "jre/$subdir")
        if (!$tree.PSIsContainer -or ($tree.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
            throw "无效的 Java 配套组件目录：bin/jre/$subdir"
        }
        Get-ChildItem -LiteralPath $tree.FullName -Recurse -Force | ForEach-Object {
            if ($_.Attributes -band [IO.FileAttributes]::ReparsePoint) {
                throw "Java 配套组件不允许包含链接：$($_.Name)"
            }
            if (!$_.PSIsContainer) {
                $relative = $_.FullName.Substring($tree.FullName.Length + 1).Replace('\','/')
                [pscustomobject]@{ Name = "jre/$subdir/$relative"; Path = $_.FullName }
            }
        }
    }
}
