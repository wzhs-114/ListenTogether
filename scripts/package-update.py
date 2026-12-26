"""Build an offline Windows delta updater for ListenTogether."""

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
LAUNCHER_NAMES = ("ListenTogether.exe", "MusicParty.exe")


def sha(path):
    with path.open("rb") as source:
        return hashlib.file_digest(source, "sha256").hexdigest()


def extract(archive, name, destination):
    with archive.open(name) as source, destination.open("wb") as output:
        shutil.copyfileobj(source, output)


def read_release(path, destination):
    with zipfile.ZipFile(path) as archive:
        manifest = json.loads(archive.read("build-manifest.json").decode("utf-8-sig"))
        names = [name for name in archive.namelist() if name in LAUNCHER_NAMES]
        if len(names) != 1:
            raise ValueError(f"Expected exactly one launcher in {path.name}")
        extract(archive, names[0], destination)
    if sha(destination) != manifest["launcher_sha256"]:
        raise ValueError(f"Launcher hash mismatch in {path.name}")
    if not re.fullmatch(r"[0-9.]+-integrated-webui\.[0-9]+", manifest["backend"]):
        raise ValueError(f"Invalid release version in {path.name}")
    if manifest.get("runtime_layout") not in (None, "split-v1"):
        raise ValueError(f"Unknown runtime layout in {path.name}")
    return manifest, names[0]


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


def read_split_runtime(path, manifest):
    hashes = manifest["runtime_sha256"]
    allowed = {"netease-api.exe", "ffmpeg.exe", "cloudflared.exe", "licenses/cloudflared/LICENSE", "jre/release"}
    required = allowed | {"jre/bin/java.exe", "jre/bin/server/jvm.dll", "jre/lib/modules"}
    if not required.issubset(hashes):
        raise ValueError(f"Missing runtime component in {path.name}")
    with zipfile.ZipFile(path) as archive:
        names = [entry.filename for entry in archive.infolist() if entry.filename.startswith("bin/")]
        if len(names) != len(hashes) + 1 or set(names) != {"bin/server.jar"} | {"bin/" + n for n in hashes}:
            raise ValueError(f"Runtime archive and manifest do not match in {path.name}")
        for name, expected in hashes.items():
            if not re.fullmatch(r"[A-Za-z0-9_.+/-]+", name) or not (
                name in allowed or re.match(r"^jre/(bin|conf|legal|lib)/", name)
            ) or any(part in ("", ".", "..") for part in name.split("/")):
                raise ValueError(f"Invalid runtime path in {path.name}: {name}")
            with archive.open("bin/" + name) as source:
                if hashlib.file_digest(source, "sha256").hexdigest() != expected:
                    raise ValueError(f"Runtime checksum mismatch in {path.name}: {name}")
    return hashes


def check_split_base(target_zip, runtime, base_zip, base_manifest, base_exe):
    if base_manifest.get("runtime_layout") == "split-v1":
        if read_split_runtime(base_zip, base_manifest) != runtime:
            raise ValueError(f"Runtime differs in {base_zip.name}; use a full package")
        return
    # The legacy full package needs to have the same components embedded;
    # the updater also checks the files actually released on the user's disk.
    with zipfile.ZipFile(target_zip) as archive, base_exe.open("rb") as old_exe, \
            mmap.mmap(old_exe.fileno(), 0, access=mmap.ACCESS_READ) as old:
        for name in runtime:
            data = archive.read("bin/" + name)
            if data and old.find(data) == -1:
                raise ValueError(f"Embedded runtime differs at {name} in {base_zip.name}; use a full package")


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
    shutil.copyfile(ROOT / "third-party/xdelta/LICENSE", payload / "XDELTA-LICENSE.txt")
    with zipfile.ZipFile(options.xdelta_archive) as archive:
        for destination in (encoder, decoder):
            name, = (n for n in archive.namelist() if PurePosixPath(n).name == destination.name)
            extract(archive, name, destination)

    target = scratch / "target.exe"
    release, target_name = read_release(options.target, target)
    version = release["backend"]
    if options.launcher_label:
        version += f"（{options.launcher_label}）"
    backend_hash = release["backend_sha256"]
    runtime = None
    if release.get("runtime_layout") == "split-v1":
        runtime = read_split_runtime(options.target, release)
        jar = payload / "server.jar"
        with zipfile.ZipFile(options.target) as archive:
            extract(archive, "bin/server.jar", jar)
        if sha(jar) != backend_hash or (options.backend is not None and sha(options.backend) != backend_hash):
            raise ValueError("Backend JAR does not match the target release manifest")
        jar_offset, jar_size = 0, jar.stat().st_size
    else:
        legacy_jar = options.backend or ROOT / "launcher/bin/server.jar"
        backend = legacy_jar.read_bytes()
        jar_size = len(backend)
        if hashlib.sha256(backend).hexdigest() != backend_hash:
            raise ValueError("Backend JAR does not match the target release manifest")
        for name in ("netease-api.exe", "ffmpeg.exe", "cloudflared.exe", "jre/bin/java.exe"):
            if not (legacy_jar.parent / name).is_file():
                raise ValueError(f"Missing runtime component beside the target JAR: {name}")
        with target.open("rb") as executable, mmap.mmap(executable.fileno(), 0, access=mmap.ACCESS_READ) as mapped:
            jar_offset = mapped.find(backend)
            if jar_offset < 0 or mapped.find(backend, jar_offset + 1) >= 0:
                raise ValueError("The exact target JAR must occur once in the launcher")

    env = {**os.environ, "XDELTA": "", "GOOS": "windows", "GOARCH": "amd64"}
    bases = {}
    public_bases = {}
    for path in options.public_base:
        meta, _ = read_release(path, scratch / "public-base.exe")
        if not re.fullmatch(r"\d+\.\d+\.\d+", meta.get("release", "")):
            raise ValueError(f"Invalid public version in {path.name}")
        with zipfile.ZipFile(path) as archived, archived.open("bin/server.jar") as jar_file:
            if hashlib.file_digest(jar_file, "sha256").hexdigest() != meta["backend_sha256"]:
                raise ValueError(f"Public backend does not match its manifest in {path.name}")
        public_bases[meta["launcher_sha256"]] = meta
    backend_changed = False
    exe_sizes = {target.stat().st_size}
    old = scratch / "base.exe"
    for path in options.base:
        manifest, base_name = read_release(path, old)
        backend_changed |= manifest["backend_sha256"] != backend_hash
        base_hash = manifest["launcher_sha256"]
        if base_hash == release["launcher_sha256"] or base_hash in bases:
            raise ValueError(f"Base is the target or appears twice: {path.name}")
        base_version = release_number(manifest["backend"])
        target_version = release_number(release["backend"])
        if base_version > target_version:
            raise ValueError(f"Base must be older than the target: {path.name}")
        rename = base_name == LAUNCHER_NAMES[1] and target_name == LAUNCHER_NAMES[0]
        if base_version == target_version and (
            not (options.launcher_label or options.public_target) or (not rename and manifest["backend_sha256"] != backend_hash)
        ):
            raise ValueError(f"Same-version updates require a launcher label and identical backend, except for the rename: {path.name}")
        if runtime is not None:
            check_split_base(options.target, runtime, path, manifest, old)
        else:
            check_runtime_files(target, old, legacy_jar)
        delta = payload / f"{base_hash}.vcdiff"
        subprocess.run([encoder, "-D", "-e", "-S", "none", "-s", old, target, delta],
                       env=env, creationflags=subprocess.CREATE_NO_WINDOW, check=True)
        public_base = public_bases.pop(base_hash, None)
        if public_base and any(public_base[k] != manifest[k] for k in ("backend_sha256", "runtime_sha256")):
            raise ValueError(f"Public and full release components differ for {path.name}")
        bases[base_hash] = "v" + public_base["release"] if public_base else manifest["backend"]
        exe_sizes.add(old.stat().st_size)
        print(f"{manifest['backend']}: {delta.stat().st_size:,} bytes", flush=True)

    if public_bases:
        raise ValueError("Missing matching complete --base for a public release")

    # A launcher-only update must not download another copy of the same JAR.
    if runtime is not None and not backend_changed:
        (payload / "server.jar").unlink()
    public = {}
    split_manifest = None
    if runtime is not None:
        with zipfile.ZipFile(options.target) as archive:
            extract(archive, "build-manifest.json", payload / "split-manifest.json")
        split_manifest = sha(payload / "split-manifest.json")
    if options.public_target:
        with zipfile.ZipFile(options.public_target) as archive:
            meta = json.loads(archive.read("build-manifest.json").decode("utf-8-sig"))
            if not runtime or any(meta[k] != release[k] for k in ("runtime_sha256", "launcher_sha256", "backend_sha256")):
                raise ValueError("Public target differs from the complete build")
            if not re.fullmatch(r"\d+\.\d+\.\d+", meta["release"]):
                raise ValueError("Invalid public version")
            version = "v" + meta["release"]
            for name in ("首次使用.exe", "build-manifest.json"):
                extract(archive, name, payload / name)
                public[name] = sha(payload / name)
    (payload / "release.json").write_text(json.dumps({
        "Version": version, "ExeHash": release["launcher_sha256"], "ExeName": target_name,
        "JarHash": backend_hash, "JarOffset": jar_offset, "JarSize": jar_size, "Bases": bases,
        "Runtime": runtime, "Public": public, "SplitManifest": split_manifest,
        "ExeSizes": sorted(exe_sizes),
    }), encoding="utf-8")
    shutil.copytree(ROOT / "scripts/update/art", scratch / "art")
    sources = [scratch / name for name in ("main_windows.go", "discovery_windows.go", "guide_windows.go", "panel_windows.go")]
    for source in sources:
        shutil.copyfile(ROOT / "scripts/update" / source.name, source)
    tests = scratch / "discovery_windows_test.go"
    shutil.copyfile(ROOT / "scripts/update" / tests.name, tests)
    subprocess.run([options.go, "test", "-count=1", *sources, tests],
                   cwd=ROOT / "launcher", env=env, creationflags=subprocess.CREATE_NO_WINDOW, check=True)
    updater = scratch / "ListenTogether-Update.exe"
    subprocess.run([options.go, "build", "-trimpath", "-ldflags", "-s -w -H windowsgui", "-o", updater, *sources],
                   cwd=ROOT / "launcher", env=env, creationflags=subprocess.CREATE_NO_WINDOW, check=True)

    versions = "、".join(dict.fromkeys(bases.values()))
    full_install = (
        "备份旧版启动器和 bin 目录，再用完整包替换这两项。"
        if runtime is not None else
        "备份旧版启动器和 bin 目录，把旧 bin 移开，再解压新版；启动时会释放配套组件。"
    )
    readme = f"""ListenTogether 离线更新包 · {version}

支持的旧版：{versions}（按原发行文件校验）。
1. 将 ListenTogether-Update.exe 解压到任意本机目录并双击。它会自动查找一起听。
2. 找不到时，请保持提示窗口打开，像平时一样打开旧版。看到“已找到”后，正常退出一起听，更新程序会自动继续。
3. 点“开始更新”。更新完成后照常打开一起听即可。若原快捷方式指向旧文件名，请为新版建立快捷方式。

如需回退，先退出程序并移走新版启动器，再把备份目录的旧版启动器放回原处。如有 server.jar，把它放回 bin 目录。备份里的 build-manifest.json 和首次使用.exe 也要放回启动器目录。
新装、旧版校验不符、运行组件缺失或有变化时，使用完整包。若要在旧目录解压完整包，先退出程序，{full_install}不要复制试用目录里的个人设置和数据。
请保留随包的 LICENSE、LICENSE-UPSTREAM-MIT 和 NOTICE-INTEGRATED.md。既有版本及其第三方组件的许可继续有效。
本更新程序包含 Xdelta 3.2.2 解码器，许可证见 XDELTA-LICENSE.txt。
来源：{XDELTA_SOURCE}
"""
    options.output.parent.mkdir(parents=True, exist_ok=True)
    temporary = scratch / "update.zip"
    with zipfile.ZipFile(temporary, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=6) as archive:
        archive.write(updater, updater.name)
        archive.writestr("更新说明.txt", readme.encode("utf-8-sig"))
        for name in ("LICENSE", "LICENSE-UPSTREAM-MIT", "NOTICE-INTEGRATED.md"):
            archive.write(ROOT / name, name)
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
    if options.signing_key:
        dest = options.output.parent.resolve()
        shutil.copyfile(updater, dest / updater.name)
        body = json.dumps(dict(Version=meta["release"], SHA256=sha(updater), Size=updater.stat().st_size,
                               Bases=list(bases)), separators=(",", ":")).encode()
        subprocess.run([options.go, "run", "../scripts/sign-update/main_windows.go", "-key",
                        options.signing_key.resolve(), "-out", dest / "listentogether-update.json"],
                       cwd=ROOT / "launcher", input=body, creationflags=subprocess.CREATE_NO_WINDOW, check=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--base", action="append", required=True, type=Path)
    parser.add_argument("--public-base", action="append", default=[], type=Path,
                        help="Check the public release against its complete --base and show its public version")
    parser.add_argument("--target", required=True, type=Path)
    parser.add_argument("--backend", type=Path, help="Legacy embedded release JAR (defaults to launcher/bin/server.jar); optional cross-check for a split release")
    parser.add_argument("--xdelta-archive", required=True, type=Path)
    parser.add_argument("--go", default="go")
    parser.add_argument("--launcher-label", help="Display label for a launcher-only revision of the same backend")
    parser.add_argument("--output", required=True, type=Path)
    parser.add_argument("--public-target", type=Path, help="Matching public ZIP with first-run helper and manifest")
    parser.add_argument("--signing-key", type=Path, help="Local DPAPI signing key. Also prepare signed online update assets")
    options = parser.parse_args()
    if options.signing_key and not options.public_target:
        parser.error("--signing-key requires --public-target")
    # Keep the compiler and decoder staging files private and disposable.
    with tempfile.TemporaryDirectory(prefix="listentogether-update-") as folder:
        build(options, Path(folder))
