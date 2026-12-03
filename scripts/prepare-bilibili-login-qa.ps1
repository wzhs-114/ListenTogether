param([string] $ServerJar, [switch] $Playback)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$launcher = Join-Path $root 'launcher'
if (-not $ServerJar) {
    if ($Playback) { throw 'Pass the candidate server.jar with the new Web UI using -ServerJar.' }
    $ServerJar = Join-Path $launcher 'bin/server.jar'
}
$jar = (Resolve-Path -LiteralPath $ServerJar).Path
foreach ($dir in '.tools/go/bin', '.tools/compatible/go/bin', '.tools/bin') {
    $localTools = Join-Path $root $dir
    if (Test-Path -LiteralPath $localTools) { $env:Path = "$localTools;$env:Path" }
}
foreach ($command in 'go', 'wails', 'npm') { Get-Command $command -ErrorAction Stop | Out-Null }
foreach ($file in 'bin/netease-api.exe', 'bin/ffmpeg.exe', 'bin/jre/bin/java.exe') {
    if (-not (Test-Path -LiteralPath (Join-Path $launcher $file) -PathType Leaf)) {
        throw "Missing launcher runtime file: $file"
    }
}

$exe = if ($Playback) { 'ListenTogether-Playback-QA.exe' } else { 'ListenTogether-Bilibili-QA.exe' }
Push-Location $launcher
try {
    wails build -platform windows/amd64 -tags bililogin_qa -o $exe -nocolour
    if ($LASTEXITCODE -ne 0) { throw 'Could not build the local QA launcher.' }
} finally {
    Pop-Location
}

$prefix = if ($Playback) { '.tools/playback-qa-' } else { '.tools/bili-login-qa-' }
$destination = Join-Path $root ($prefix + [guid]::NewGuid().ToString('N').Substring(0, 8))
$runtime = Join-Path $destination 'bin'
New-Item -ItemType Directory -Path $runtime -ErrorAction Stop | Out-Null
Copy-Item -LiteralPath (Join-Path $launcher "build/bin/$exe") -Destination $destination
Copy-Item -LiteralPath $jar -Destination (Join-Path $runtime 'server.jar')

$room = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 0)
$api = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 0)
try {
    $room.Start()
    $api.Start()
    $roomPort = [string] $room.LocalEndpoint.Port
    $apiPort = [string] $api.LocalEndpoint.Port
} finally {
    $api.Stop()
    $room.Stop()
}

# Match launcher/pkg/secretbox: the disposable QA admin password must not be
# written as plaintext even before the first launch.
if ($PSVersionTable.PSEdition -eq 'Core') {
    Add-Type -AssemblyName System.Security.Cryptography.ProtectedData
} else {
    Add-Type -AssemblyName System.Security
}
$plain = [Text.Encoding]::UTF8.GetBytes([guid]::NewGuid().ToString('N'))
try {
    $entropy = [Text.Encoding]::UTF8.GetBytes('ListenTogether.MusicParty.v1')
    $sealed = [Security.Cryptography.ProtectedData]::Protect($plain, $entropy, [Security.Cryptography.DataProtectionScope]::CurrentUser)
} finally {
    [Array]::Clear($plain, 0, $plain.Length)
}
$cfg = @{
    serverIp = '127.0.0.1'
    serverPort = $roomPort
    baseUrl = "http://127.0.0.1:$roomPort"
    neteaseApiPort = $apiPort
    adminPassword = 'dpapi:v1:' + [Convert]::ToBase64String($sealed).TrimEnd('=')
    neteaseEnabled = [bool] $Playback
    bilibiliEnabled = $true
    autoStart = $false
    openOnStart = $false
}
[IO.File]::WriteAllText((Join-Path $destination 'launcher_config.json'), ($cfg | ConvertTo-Json), [Text.UTF8Encoding]::new($false))
Write-Output (Join-Path $destination $exe)
