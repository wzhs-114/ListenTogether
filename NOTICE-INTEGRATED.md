# ListenTogether 授权范围、来源与第三方组件

ListenTogether 基于 PluvIIter/MusicParty 的源码深度重构，基准提交为 `9969835fba5611d72f44e4c1030e0d96c6af55db`。上游源自 EveElseIf/MusicParty，上游 README 声明采用 MIT License。 [PluvIIter/MusicParty](https://github.com/PluvIIter/MusicParty) · [EveElseIf/MusicParty](https://github.com/EveElseIf/MusicParty)

## 授权范围

| 内容 | 适用条款 |
| --- | --- |
| wzhs-114 在本次修订中提供的原创代码、测试、文档及原创改动 | [MITNC-1.0](LICENSE)。第 2 条的排除条件随受许可内容的再分发和衍生作品保留。 |
| 继承自 MusicParty 的代码和文档，包括修改过的文件里的上游部分 | 保留[上游 MIT 声明及原署名](LICENSE-UPSTREAM-MIT)。 |
| 第三方库、工具、资源、生成文件内的第三方内容及运行组件 | 适用各自的许可和声明，见下文及各组件随附文件。 |

**如何核对来源**　[本仓库的上游快照](https://github.com/wzhs-114/ListenTogether/tree/ac5fdc9b8f88d8c6b5912f6bff804d5e1801b608)与上述 MusicParty 基准的文件树相同。[首笔整合改动](https://github.com/wzhs-114/ListenTogether/commit/5b7d841)之后新增的 `launcher/pkg/gateway/`、`launcher/pkg/secretbox/` 和 `scripts/prepare-runtime/` 中的原创实现属于第一类。对 `launcher/app.go`、`music-party-web/src/App.vue` 等混合文件，按相对于基准的原创改动区分。第三方内容无论何时引入，均保留原许可。

[上游 README](https://github.com/wzhs-114/ListenTogether/blob/ac5fdc9b8f88d8c6b5912f6bff804d5e1801b608/README.md) 的 License 一节标明 MIT，免责声明另有仅供学习交流、请勿商用的提示。拟商用上游部分时，请先向上游作者确认。本项目不授予第三方平台内容、音乐、封面或商标的权利。

已按 MIT 分发的副本（包括 [v1.0.0](https://github.com/wzhs-114/ListenTogether/blob/listentogether-v1.0.0/LICENSE) 中按 MIT 授权的部分）保留原许可。再分发含两类代码的版本时，请同时保留 `LICENSE`、`LICENSE-UPSTREAM-MIT`、本声明及所含第三方组件的许可材料。

## Windows 发行包和运行组件

GitHub 发行包内有 ListenTogether 主程序、房间服务、首次使用工具、cloudflared 和许可材料。含 Java 的版本另有下述 Temurin 文件和配套源码附件。公开 ZIP 均不包含 FFmpeg、网易云接口或 Microsoft 运行库。首次使用工具从 [MusicParty v1.3.9 发布页](https://github.com/PluvIIter/MusicParty/releases/tag/v1.3.9) 获取缺失组件所在的文件区间。分段下载按内置清单逐文件校验。若网络返回整份文件或用户自行放置了原版 `MusicParty.exe`，还会核对整份文件 SHA-256 为 `fb99675ba28806864a4bd30ebd92ce73ccd08dbf5ccdb276772c7dac085c4019`。准备工具不执行上游程序。

- ListenTogether 网页及后台：基于上述源码重构，使用 Java 21 / Spring Boot 3.2.5。包含主题、双语歌词、设置页、封面场景取色与过渡及全房间进度调整。缓冲期间可手动重试本机播放。以独立 CSS 实现封面连续融合，接入经校验的 CDN 分区色，不包含网易云官方特效引擎或着色器代码。
- 网易云接口沿用原版 `netease-api.exe`。其中的 [API Enhanced](https://github.com/NeteaseCloudMusicApiEnhanced/api-enhanced) 4.40.0 及其依赖各有独立许可，包括 [@unblockneteasemusic/server 0.28.0](https://github.com/UnblockNeteaseMusic/server/tree/v0.28.0) 的 LGPL-3.0-only。原始 Binaryify MIT 版权声明仅适用于对应内容。
- Java 采用 [Temurin 21.0.12+8](https://github.com/adoptium/temurin21-binaries/releases/tag/jdk-21.0.12%2B8) 裁剪运行时。随附 Java 文件的版本在 `bin/jre/legal/` 中保留各模块的许可与例外。请从同一 Release 获取 `ListenTogether-v版本号-Java-Sources.zip`，下载地址与校验值见 `licenses/java-source.txt`，构建说明见 `docs/TEMURIN-RUNTIME.md`。未随附 Java 的版本由首次使用工具准备整套运行时。
- FFmpeg：原版 `7.0.1-essentials_build-www.gyan.dev`，构建参数包含 `--enable-gpl --enable-version3`。这是 GPL 构建，不应将整个二进制包统称为 MIT。来源 https://www.gyan.dev/ffmpeg/builds/ ，上游 https://ffmpeg.org/ 。
- Cloudflare 远程隧道：cloudflared 2026.10.7，Apache-2.0；官方源 https://github.com/cloudflare/cloudflared 。固定下载地址与 SHA256 见 `cloudflared-release.json`，许可证保留于 `third-party/cloudflared/LICENSE` 并随分发包提供。
- 启动器使用 Wails v2.12.0、Vue 3 等依赖，依赖版本由 `launcher/go.mod` / `go.sum` 与前端 lockfile 记录。

公开 ZIP 中的 `licenses/` 收录 Go 和前端依赖许可、Java 依赖版本清单及网易云接口的原始声明。各 JAR 自带的声明原样保留在 `bin/server.jar` 中。Logback 1.4.14 使用 [EPL 1.0 或 LGPL 2.1](https://github.com/qos-ch/logback/blob/v_1.4.14/LICENSE.txt)，[对应源码](https://github.com/qos-ch/logback/tree/v_1.4.14)。Cloudflared 许可见 `bin/licenses/cloudflared/LICENSE`。本机构建的完整包包含额外的第三方二进制文件，公开再分发前需分别核对对应版本的许可和源码材料。

## Lucide 图标许可

启动器与网页版使用 lucide-vue-next 0.562.0。

```text
ISC License

Copyright (c) for portions of Lucide are held by Cole Bemis 2013-2023 as part of Feather (MIT). All other copyright (c) for Lucide are held by Lucide Contributors 2025.

Permission to use, copy, modify, and/or distribute this software for any
purpose with or without fee is hereby granted, provided that the above
copyright notice and this permission notice appear in all copies.

THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES
WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF
MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR
ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES
WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS, WHETHER IN AN
ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING OUT OF
OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.

---

The MIT License (MIT) (for portions derived from Feather)

Copyright (c) 2013-2023 Cole Bemis

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```
