param([string] $Revision = '1.3.9-integrated-webui.29')
$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
if (-not $env:JAVA_HOME) {
    $javaHomeRecord = Join-Path $projectRoot '.tools\java-home.txt'
    if (Test-Path -LiteralPath $javaHomeRecord) { $env:JAVA_HOME = (Get-Content -LiteralPath $javaHomeRecord -Raw).Trim() }
}
if (-not $env:JAVA_HOME -or -not (Test-Path -LiteralPath (Join-Path $env:JAVA_HOME 'bin\javac.exe'))) {
    throw '请为本次构建设置 Java 21 JDK 的 JAVA_HOME'
}
Push-Location (Join-Path $projectRoot 'music-party-web')
$previousWebVersion = $env:VITE_APP_VERSION
try {
    $env:VITE_APP_VERSION = $Revision
    npm ci
    if ($LASTEXITCODE -ne 0) { throw '网页依赖安装失败' }
    npm test
    if ($LASTEXITCODE -ne 0) { throw '网页测试失败' }
    npm run build
    if ($LASTEXITCODE -ne 0) { throw '网页生产构建失败' }
} finally { $env:VITE_APP_VERSION = $previousWebVersion; Pop-Location }
Push-Location $projectRoot
try {
    # Use the disposable build directory for Spring tests, even when a local room has saved a queue.
    & '.\mvnw.cmd' clean test "-Drevision=$Revision" '-Dapp.music-api.queue.persistence-file=target/qa-queue.json'
    if ($LASTEXITCODE -ne 0) { throw '后台测试失败，未替换运行组件' }
    # Assemble generated assets under target, leaving tracked resources untouched.
    $staticOutput = Join-Path $projectRoot 'target\classes\static'
    New-Item -ItemType Directory -Path $staticOutput -Force | Out-Null
    Get-ChildItem -LiteralPath (Join-Path $projectRoot 'music-party-web\dist') | ForEach-Object {
        Copy-Item -LiteralPath $_.FullName -Destination $staticOutput -Recurse -Force
    }
    & '.\mvnw.cmd' package '-DskipTests' "-Drevision=$Revision"
    if ($LASTEXITCODE -ne 0) { throw '后台打包失败，未替换运行组件' }
    $jar = Join-Path $projectRoot "target\MusicParty-$Revision.jar"
    if (-not (Test-Path -LiteralPath $jar)) { throw '没有找到构建后的 JAR' }
    Copy-Item -LiteralPath $jar -Destination (Join-Path $projectRoot 'launcher\bin\server.jar') -Force
    Write-Host "已重建网页及后台：$Revision；下一步运行 build-integrated.ps1"
} finally { Pop-Location }
