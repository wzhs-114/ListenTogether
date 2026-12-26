# ListenTogether Windows 版随附的 Java 组件

本说明适用于清单中有 `java_sources` 的 Windows x64 包。用户只需下载 Windows 包，解压并运行「首次使用.exe」。开发者可从同一 Release 免费下载 `ListenTogether-v版本号-Java-Sources.zip`，具体地址及校验值见 Windows 包内的 `licenses/java-source.txt`。发布者应把源码包与对应的程序包同时提供并一起保留。

## 来源及授权

- [Eclipse Temurin 21.0.12+8](https://github.com/adoptium/temurin21-binaries/releases/tag/jdk-21.0.12%2B8) Windows x64 HotSpot。保留 `bin/jre/legal/` 下的 GPLv2、Classpath Exception、Assembly Exception 和各模块第三方声明。例外仅适用于相应文件，ListenTogether 原创部分的许可不适用于这些组件。
- 随包提供裁剪后的模块、Java 可执行文件、配置和声明，共 136 个文件。未修改 OpenJDK 源码。原运行目录的 49 个 Microsoft Windows 运行库文件不在此 ZIP 中，首次使用工具从指定的 MusicParty 发布物中单独准备它们。它们不属于本源码包的 OpenJDK 授权范围。FFmpeg 和网易云接口同样另行准备。
- 源码附件中的 `runtime-sha256.json` 仅列出实际随 Windows ZIP 提供的 Java 文件，相对路径以 `bin/` 为起点。完整的运行组件清单见 Windows 包内的 `build-manifest.json`。

## 对应源码与构建材料

源码包内的三个上游文件可分别从以下地址取得。打包时按 `scripts/temurin_runtime.py` 中固定的 SHA-256 核对原件。维护者把三项按此处的文件名放在同一目录，作为 `package-public.py --temurin` 的输入。

1. [OpenJDK21U-jdk-sources_21.0.12_8.tar.gz](https://github.com/adoptium/temurin21-binaries/releases/download/jdk-21.0.12%2B8/OpenJDK21U-jdk-sources_21.0.12_8.tar.gz) 包括 JDK 源码和构建文件，源码标签为 `jdk-21.0.12+8_adopt`。
2. [OpenJDK21U-jdk_x64_windows_hotspot_21.0.12_8.zip.json](https://github.com/adoptium/temurin21-binaries/releases/download/jdk-21.0.12%2B8/OpenJDK21U-jdk_x64_windows_hotspot_21.0.12_8.zip.json) 记录 Temurin 的版本、工具链、配置和构建参数。
3. [temurin-build.zip](https://codeload.github.com/adoptium/temurin-build/zip/e6ba7dec3d07654074559310376a3ae89da5f4ac) 为该份元数据中 buildRef 指向的 [Adoptium 构建脚本](https://github.com/adoptium/temurin-build/tree/e6ba7dec3d07654074559310376a3ae89da5f4ac)，保留其中的 LICENSE 和 NOTICE。自行编译 JDK 参阅该归档中的构建说明及前一项 Windows 配置。

## 使用官方 JDK 复现运行目录

下载并解压 [Windows x64 JDK ZIP](https://github.com/adoptium/temurin21-binaries/releases/download/jdk-21.0.12%2B8/OpenJDK21U-jdk_x64_windows_hotspot_21.0.12_8.zip)，SHA-256 为 `9ba963ee2371874a74185d18bc7bb2ab9407df7683300855ed7606e0662321d0`。将源码附件中的清单放在同一工作目录，确认输出目录 `jre` 尚不存在。在 PowerShell 运行以下命令。

```powershell
$modules = 'java.base,java.logging,java.naming,java.desktop,java.management,java.security.jgss,java.instrument,java.sql,jdk.unsupported,java.net.http,java.xml,jdk.crypto.ec,jdk.crypto.cryptoki'
& './jdk-21.0.12+8/bin/jlink.exe' '-J-Duser.language=en' '-J-Duser.country=US' '-J-XX:+UnlockExperimentalVMOptions' '-J-XX:hashCode=2' --add-modules $modules --strip-debug --no-man-pages --no-header-files '--compress=2' --output jre
if ($LASTEXITCODE) { throw 'jlink failed' }
$hashes = Get-Content -Raw runtime-sha256.json | ConvertFrom-Json
foreach ($item in $hashes.PSObject.Properties) {
    if ((Get-FileHash -LiteralPath $item.Name -Algorithm SHA256).Hash -ne $item.Value) { throw $item.Name }
}
```

这里的 JVM 选项只控制本次裁剪工具的进程，不修改系统配置或播放器设置。目标是重现已有预编译 JDK 的裁剪结果。以实际文件清单为准。
