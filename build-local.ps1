# ListenTogether Local Build Script
# Requirements: Node.js, Java 21, Go, Wails CLI, pkg (npm install -g pkg)

$apiEnhancedPath = $env:MUSICPARTY_API_ENHANCED_PATH
if (-not $apiEnhancedPath) {
    $apiEnhancedPath = Join-Path (Split-Path -Parent $PSScriptRoot) 'api-enhanced'
}
if (-not (Test-Path -LiteralPath (Join-Path $apiEnhancedPath 'package.json') -PathType Leaf)) {
    throw 'Set MUSICPARTY_API_ENHANCED_PATH to the api-enhanced source directory.'
}
$apiEnhancedPath = (Resolve-Path -LiteralPath $apiEnhancedPath).Path

echo "--- 1. Building Frontend ---"
cd music-party-web
npm install
npm run build
cd ..

echo "--- 2. Building Java Backend ---"
# Copy frontend dist to static
if (Test-Path "src/main/resources/static") { rm -r src/main/resources/static }
mkdir -p src/main/resources/static
cp -r music-party-web/dist/* src/main/resources/static/
mvn clean package -DskipTests

echo "--- 3. Building Netease API ---"
Set-Location -LiteralPath $apiEnhancedPath
npm install
npx pkg . -t node18-win-x64 -o $PSScriptRoot/launcher/bin/netease-api.exe
cd $PSScriptRoot

echo "--- 4. Preparing Launcher Assets ---"
if (-Not (Test-Path "launcher/bin")) { mkdir launcher/bin }
cp target/MusicParty-*.jar launcher/bin/server.jar

echo "--- 5. Building Wails Launcher ---"
cd launcher
wails build -platform windows/amd64
cd ..

echo "DONE! Your EXE is at: launcher/build/bin/ListenTogether.exe"
