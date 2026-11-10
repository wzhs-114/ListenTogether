"""Build an offline Windows delta updater from released MusicParty archives."""

import argparse
import hashlib
import json
import mmap
import os
from pathlib import Path, PurePosixPath
import re
import shutil
import subprocess
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parent.parent
XDELTA_SOURCE = "https://github.com/jmacd/xdelta/releases/tag/v3.2.2"
XDELTA_ARCHIVE_SHA256 = "d48f7651d86b78fdca397057b46601f89131f37219675df736db70af44ec3379"


def sha(path):
    with path.open("rb") as source:
        return hashlib.file_digest(source, "sha256").hexdigest()


def extract(archive, name, destination):
    with archive.open(name) as source, destination.open("wb") as output:
        shutil.copyfileobj(source, output)


def read_release(path, destination):
    with zipfile.ZipFile(path) as archive:
        manifest = json.loads(archive.read("build-manifest.json").decode("utf-8-sig"))
        extract(archive, "MusicParty.exe", destination)
    if sha(destination) != manifest["launcher_sha256"]:
        raise ValueError(f"Launcher hash mismatch in {path.name}")
    if not re.fullmatch(r"[0-9.]+-integrated-webui\.[0-9]+", manifest["backend"]):
        raise ValueError(f"Invalid release version in {path.name}")
    return manifest


def check_runtime_files(target, old, backend):
    # Already extracted runtime files are kept by the launcher. A changed
    # component needs a full installation instead of this two-file update.
    with target.open("rb") as new_exe, old.open("rb") as old_exe, \
            mmap.mmap(new_exe.fileno(), 0, access=mmap.ACCESS_READ) as new, \
            mmap.mmap(old_exe.fileno(), 0, access=mmap.ACCESS_READ) as base:
        for path in backend.parent.rglob("*"):
            if path == backend or not path.is_file():
                continue
            data = path.read_bytes()
            if data and (new.find(data) < 0 or base.find(data) < 0):
                raise ValueError(f"Embedded runtime differs at {path.relative_to(backend.parent)}; use a full package")


def release_number(version):
    core, webui = version.split("-integrated-webui.")
    return tuple(map(int, core.split("."))), int(webui)


def build(options, scratch):
    payload = scratch / "payload"
    payload.mkdir()
    if sha(options.xdelta_archive) != XDELTA_ARCHIVE_SHA256:
        raise ValueError("Unexpected Xdelta Windows x86-64 archive hash")
    encoder = scratch / "xdelta3.exe"
    decoder = payload / "xdelta3decode.exe"
    with zipfile.ZipFile(options.xdelta_archive) as archive:
        for destination in (encoder, decoder):
            name, = (n for n in archive.namelist() if PurePosixPath(n).name == destination.name)
            extract(archive, name, destination)

    target = scratch / "target.exe"
    release = read_release(options.target, target)
    version = release["backend"]
    if options.launcher_label:
        version += f"（{options.launcher_label}）"
    backend = options.backend.read_bytes()
    backend_hash = hashlib.sha256(backend).hexdigest()
    if backend_hash != release["backend_sha256"]:
        raise ValueError("Backend JAR does not match the target release manifest")
    for name in ("netease-api.exe", "ffmpeg.exe", "cloudflared.exe", "jre/bin/java.exe"):
        if not (options.backend.parent / name).is_file():
            raise ValueError(f"Missing runtime component beside the target JAR: {name}")
    with target.open("rb") as executable, mmap.mmap(executable.fileno(), 0, access=mmap.ACCESS_READ) as mapped:
        jar_offset = mapped.find(backend)
        if jar_offset < 0 or mapped.find(backend, jar_offset + 1) >= 0:
            raise ValueError("The exact target JAR must occur once in the launcher")

    env = {**os.environ, "XDELTA": "", "GOOS": "windows", "GOARCH": "amd64"}
    bases = {}
    exe_sizes = {target.stat().st_size}
    old = scratch / "base.exe"
    for path in options.base:
        manifest = read_release(path, old)
        base_hash = manifest["launcher_sha256"]
        if base_hash == release["launcher_sha256"] or base_hash in bases:
            raise ValueError(f"Base is the target or appears twice: {path.name}")
        base_version = release_number(manifest["backend"])
        target_version = release_number(release["backend"])
        if base_version > target_version:
            raise ValueError(f"Base must be older than the target: {path.name}")
        if base_version == target_version and (not options.launcher_label or manifest["backend_sha256"] != backend_hash):
            raise ValueError(f"Same-version updates require a launcher label and identical backend: {path.name}")
        check_runtime_files(target, old, options.backend)
        delta = payload / f"{base_hash}.vcdiff"
        subprocess.run([encoder, "-D", "-e", "-S", "none", "-s", old, target, delta],
                       env=env, creationflags=subprocess.CREATE_NO_WINDOW, check=True)
        bases[base_hash] = manifest["backend"]
        exe_sizes.add(old.stat().st_size)
        print(f"{manifest['backend']}: {delta.stat().st_size:,} bytes", flush=True)

    (payload / "release.json").write_text(json.dumps({
        "Version": version, "ExeHash": release["launcher_sha256"],
        "JarHash": backend_hash, "JarOffset": jar_offset, "JarSize": len(backend), "Bases": bases,
        "ExeSizes": sorted(exe_sizes),
    }), encoding="utf-8")
    sources = [scratch / name for name in ("main_windows.go", "discovery_windows.go")]
    for source in sources:
        shutil.copyfile(ROOT / "scripts/update" / source.name, source)
    updater = scratch / "MusicParty-Update.exe"
    subprocess.run([options.go, "build", "-trimpath", "-ldflags", "-s -w -H windowsgui", "-o", updater, *sources],
                   cwd=ROOT / "launcher", env=env, creationflags=subprocess.CREATE_NO_WINDOW, check=True)

    versions = "、".join(dict.fromkeys(bases.values()))
    readme = f"""MusicParty 离线更新包 · {version}

支持的旧版：{versions}（按原发行文件校验）。
1. 退出旧版启动器与播放窗口。
2. 将 MusicParty-Update.exe 解压到任意本机目录并双击。更新程序会通过快捷方式和常见位置寻找旧版。
3. 确认找到的目录。找到多份或没找到时，按提示选旧版 MusicParty.exe。更新完成后重新打开原来的程序。

如需回退，把备份目录的 MusicParty.exe 放回原处；如有 server.jar，把它放回 bin 目录。
新装或旧版校验不符时，使用对应的完整包。若要在旧目录用完整包升级，先退出程序并备份原 MusicParty.exe 和 bin 目录，把旧 bin 移开，再解压新版，启动时会重新释放配套组件。
本更新程序包含 Xdelta 3.2.2 解码器，许可证见 XDELTA-LICENSE.txt。
来源：{XDELTA_SOURCE}
"""
    options.output.parent.mkdir(parents=True, exist_ok=True)
    temporary = scratch / "update.zip"
    with zipfile.ZipFile(temporary, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=6) as archive:
        archive.write(updater, "MusicParty-Update.exe")
        archive.writestr("更新说明.txt", readme.encode("utf-8-sig"))
        archive.write(ROOT / "third-party/xdelta/LICENSE", "XDELTA-LICENSE.txt")
    # Publish only a complete archive, keeping any previous result if copying fails.
    with tempfile.NamedTemporaryFile(dir=options.output.parent, suffix=".tmp", delete=False) as output:
        pending = Path(output.name)
    try:
        shutil.copyfile(temporary, pending)
        os.replace(pending, options.output)
    finally:
        pending.unlink(missing_ok=True)
    print(f"{options.output} ({options.output.stat().st_size:,} bytes)")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--base", action="append", required=True, type=Path)
    parser.add_argument("--target", required=True, type=Path)
    parser.add_argument("--backend", type=Path, default=ROOT / "launcher/bin/server.jar")
    parser.add_argument("--xdelta-archive", required=True, type=Path)
    parser.add_argument("--go", default="go")
    parser.add_argument("--launcher-label", help="Display label for a launcher-only revision of the same backend")
    parser.add_argument("--output", required=True, type=Path)
    options = parser.parse_args()
    # Keep the compiler and decoder staging files private and disposable.
    with tempfile.TemporaryDirectory(prefix="musicparty-update-") as folder:
        build(options, Path(folder))
