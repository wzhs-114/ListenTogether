# ListenTogether 来源与第三方组件

ListenTogether 基于 PluvIIter/MusicParty 的源码深度重构，基准提交为 `9969835fba5611d72f44e4c1030e0d96c6af55db`。上游源自 EveElseIf/MusicParty，上游 README 声明采用 MIT License。 [PluvIIter/MusicParty](https://github.com/PluvIIter/MusicParty) · [EveElseIf/MusicParty](https://github.com/EveElseIf/MusicParty)

## 本次本机试用包

- ListenTogether 网页及后台：基于上述源码重构，使用 Java 21 / Spring Boot 3.2.5。包含主题、双语歌词、设置页、封面场景取色与过渡及全房间进度调整。缓冲期间可手动重试本机播放。以独立 CSS 实现封面连续融合，接入经校验的 CDN 分区色，不包含网易云官方特效引擎或着色器代码。
- 网易云接口：复用原版 `netease-api.exe`，上游引用 NeteaseCloudMusicApiEnhanced/api-enhanced。现有声明见 `launcher/THIRDPARTY-LICENSE.md`，其中原始 Binaryify 版权及 MIT 文本保留。
- Java：复用原版精简运行时 21.0.12；具体许可证位于包内 `bin/jre/legal/`，随组件保留。
- FFmpeg：原版 `7.0.1-essentials_build-www.gyan.dev`，构建参数包含 `--enable-gpl --enable-version3`。这是 GPL 构建，不应将整个二进制包统称为 MIT。来源 https://www.gyan.dev/ffmpeg/builds/ ，上游 https://ffmpeg.org/ 。
- Cloudflare 远程隧道：cloudflared 2026.10.7，Apache-2.0；官方源 https://github.com/cloudflare/cloudflared 。固定下载地址与 SHA256 见 `cloudflared-release.json`，许可证保留于 `third-party/cloudflared/LICENSE` 并随分发包提供。
- 启动器使用 Wails v2.12.0、Vue 3 等依赖，依赖版本由 `launcher/go.mod` / `go.sum` 与前端 lockfile 记录。

`delivery/` 下的本机试用产物不纳入源码仓库。公开发布完整二进制整合包前，需要按实际选用的组件版本整理许可证、来源及对应源码材料；当前交付没有宣称完成完整二进制再分发材料核验。源码发布与本机使用不依赖上传账号配置或这些二进制组件。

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
