param([string] $DestinationDirectory = (Join-Path (Split-Path -Parent $PSScriptRoot) 'launcher\bin'))
$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
$release = Get-Content -LiteralPath (Join-Path $projectRoot 'cloudflared-release.json') -Raw | ConvertFrom-Json
New-Item -ItemType Directory -Path $DestinationDirectory -Force | Out-Null
$target = Join-Path $DestinationDirectory 'cloudflared.exe'
$needsDownload = -not (Test-Path -LiteralPath $target)
if (-not $needsDownload) { $needsDownload = (Get-FileHash -LiteralPath $target -Algorithm SHA256).Hash.ToLowerInvariant() -ne $release.sha256 }
if ($needsDownload) {
    $temporary = Join-Path $DestinationDirectory 'cloudflared.download'
    Invoke-WebRequest -Uri $release.url -OutFile $temporary -TimeoutSec 180
    if ((Get-FileHash -LiteralPath $temporary -Algorithm SHA256).Hash.ToLowerInvariant() -ne $release.sha256) {
        throw 'Cloudflare 组件校验失败，未替换现有组件'
    }
    Move-Item -LiteralPath $temporary -Destination $target -Force
}
$licenseDirectory = Join-Path $DestinationDirectory 'licenses\cloudflared'
New-Item -ItemType Directory -Path $licenseDirectory -Force | Out-Null
Copy-Item -LiteralPath (Join-Path $projectRoot 'third-party\cloudflared\LICENSE') -Destination $licenseDirectory -Force
Write-Host ('Cloudflare 远程连接组件已校验：' + $release.tag)
