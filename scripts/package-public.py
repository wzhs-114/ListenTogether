"""Build a public ZIP, optionally with an audited Java subset and companion source archive."""
import argparse
import hashlib
import io
import json
from pathlib import Path, PurePosixPath
import re
import subprocess
import tempfile
import zipfile

import temurin_runtime

ROOT = Path(__file__).resolve().parents[1]
UPSTREAM_SHA = 'fb99675ba28806864a4bd30ebd92ce73ccd08dbf5ccdb276772c7dac085c4019'


def sha(data):
    return hashlib.sha256(data).hexdigest()


def run(*args):
    return subprocess.check_output(args, cwd=ROOT, creationflags=getattr(subprocess, 'CREATE_NO_WINDOW', 0),
                                   encoding='utf-8').strip()


def checked(archive, name, digest):
    data = archive.read(name)
    if sha(data) != digest:
        raise ValueError(f'Checksum mismatch: {name}')
    return data


def licenses(archive, frontend, launcher, server):
    """Include notices from the locked dependencies and the actual compiled binaries."""
    for app in ('launcher/frontend', 'music-party-web'):
        base = frontend / app
        if (base / 'package-lock.json').read_bytes().replace(b'\r\n', b'\n') != (
                ROOT / app / 'package-lock.json').read_bytes().replace(b'\r\n', b'\n'):
            raise ValueError(f'Wrong dependency lockfile for {app}')
        deps = json.loads((base / 'package-lock.json').read_text(encoding='utf-8'))['packages']
        for name, meta in deps.items():
            if not name or meta.get('dev') or meta.get('optional'):
                continue
            folder = base / name
            pkg = json.loads((folder / 'package.json').read_text(encoding='utf-8'))
            if pkg['version'] != meta['version']:
                raise ValueError(f'Unexpected dependency version: {name}')
            files = [f for f in folder.iterdir() if f.is_file() and f.name.lower().startswith(('license', 'notice'))]
            if not files:
                raise ValueError(f'Missing notice: {name}')
            for file in files:
                archive.write(file, f"licenses/{app}/{name.replace('node_modules/', '')}/{file.name}")
    cache = Path(run('go', 'env', 'GOMODCACHE'))
    archive.write(Path(run('go', 'env', 'GOROOT')) / 'LICENSE', 'licenses/go/LICENSE')
    for mod, version in re.findall(r'^\s*dep\s+(\S+)\s+(\S+)', run('go', 'version', '-m', launcher), re.M):
        name = f'{mod}@{version}'
        folder = cache / name
        notices = [f for f in folder.iterdir() if f.is_file() and f.name.lower().startswith(('license', 'notice', 'copying'))]
        if not notices:
            raise ValueError(f'Missing notice: {mod}')
        for file in notices:
            archive.write(file, f'licenses/go/{name}/{file.name}')
    with zipfile.ZipFile(io.BytesIO(server)) as jar:
        jars = sorted(Path(f).name for f in jar.namelist() if f.startswith('BOOT-INF/lib/') and f.endswith('.jar'))
        archive.writestr('licenses/java-components.txt', '\n'.join(jars) + '\n')
    archive.write(ROOT / 'launcher/THIRDPARTY-LICENSE.md', 'licenses/THIRDPARTY-LICENSE.md')
    archive.write(ROOT / 'third-party/logback/LICENSE.txt', 'licenses/logback/LICENSE.txt')


def package(args):
    if not re.fullmatch(r'\d+\.\d+\.\d+', args.version):
        raise ValueError('Expected public version x.y.z')
    upstream = args.upstream.read_bytes()
    if sha(upstream) != UPSTREAM_SHA:
        raise ValueError('Use the original MusicParty.exe from upstream v1.3.9')
    args.output.mkdir(parents=True, exist_ok=True)
    output = args.output / f'ListenTogether-v{args.version}-Windows-x64.zip'
    companion = args.output / f'ListenTogether-v{args.version}-Java-Sources.zip'
    if output.exists():
        raise FileExistsError(output)
    if args.temurin and companion.exists():
        raise FileExistsError(companion)
    with tempfile.TemporaryDirectory(dir=args.output) as temp, zipfile.ZipFile(args.split) as src:
        m = json.loads(src.read('build-manifest.json').decode('utf-8-sig'))
        if m['runtime_layout'] != 'split-v1' or m['source_dirty'] or m['private_data_included']:
            raise ValueError('Require a clean split build')
        if m.get('release', args.version) != args.version:
            raise ValueError('Release version differs from the split build')
        launcher = Path(temp) / 'ListenTogether.exe'
        launcher.write_bytes(checked(src, launcher.name, m['launcher_sha256']))
        server = checked(src, 'bin/server.jar', m['backend_sha256'])
        m.update(release=args.version, upstream_asset_sha256=UPSTREAM_SHA, upstream_sections={})
        shipped = {'cloudflared.exe', 'licenses/cloudflared/LICENSE'}
        if args.temurin:
            java = temurin_runtime.java_subset(m['runtime_sha256'])
            kit = Path(temp) / companion.name
            temurin_runtime.source_bundle(args.temurin, kit, m['runtime_sha256'], java)
            m['java_sources'] = {'asset': companion.name, 'sha256': sha(kit.read_bytes())}
            shipped.update(java)
        for name, digest in m['runtime_sha256'].items():
            if name in shipped:
                continue
            if (name not in ('netease-api.exe', 'ffmpeg.exe') and not name.startswith('jre/')) or (
                    '..' in PurePosixPath(name).parts or '\\' in name or ':' in name):
                raise ValueError(f'Unexpected runtime path: {name}')
            data = checked(src, 'bin/' + name, digest)
            pos = upstream.find(data[:128])
            if pos < 0 or upstream[pos:pos+len(data)] != data:
                pos = upstream.find(data)
            if pos < 0 or not data:
                raise ValueError(f'Not found in verified upstream: {name}')
            m['upstream_sections'][name] = [pos, len(data)]
        manifest = (json.dumps(m, indent=2, sort_keys=True) + '\n').encode()
        helper = Path(temp).resolve() / '首次使用.exe'
        run('go', 'build', '-trimpath', '-buildvcs=false', '-ldflags', '-s -w -X main.manifestSHA=' + sha(manifest),
            '-o', helper, 'scripts/prepare-runtime/main.go')
        quick = src.read('开始使用.txt').decode('utf-8-sig').splitlines()
        quick = [line.replace('bin 已包含运行组件，不必另装 Java、FFmpeg 或 Cloudflare。', '') for line in quick]
        amount = '120' if args.temurin else '164'
        quick[0] = (f'1. 完整解压到新的可写目录。双击「首次使用.exe」，从 GitHub 补齐约 {amount} MiB 的组件，完成后自动打开。'
                    '以后直接双击 ListenTogether.exe。\n'
                    '   若网络不支持分段，可能下载约 202 MiB 的完整上游文件。\n'
                    '   离线准备可将下列文件保留原名放在首次使用工具旁，再双击该工具。无需运行 MusicParty.exe。\n'
                    '   https://github.com/PluvIIter/MusicParty/releases/download/v1.3.9/MusicParty.exe')
        candidate = Path(temp) / output.name
        with zipfile.ZipFile(candidate, 'w', zipfile.ZIP_DEFLATED) as dst:
            for file in (launcher, helper):
                dst.write(file, file.name)
            dst.writestr('bin/server.jar', server)
            for name in sorted(shipped):
                dst.writestr('bin/' + name, checked(src, 'bin/' + name, m['runtime_sha256'][name]))
            dst.writestr('build-manifest.json', manifest)
            dst.writestr('开始使用.txt', ('\r\n'.join(quick) + '\r\n').encode('utf-8-sig'))
            for name in ('LICENSE', 'LICENSE-UPSTREAM-MIT', 'NOTICE-INTEGRATED.md', 'README-INTEGRATED.md', 'cloudflared-release.json'):
                dst.write(ROOT / name, name)
            dst.write(temurin_runtime.GUIDE, 'docs/TEMURIN-RUNTIME.md')
            licenses(dst, args.frontend, launcher, server)
            if args.temurin:
                dst.writestr('licenses/java-source.txt',
                             f'Temurin 21.0.12+8 (GPLv2 with Classpath Exception)\n'
                             f'https://github.com/wzhs-114/ListenTogether/releases/download/'
                             f'listentogether-v{args.version}/{companion.name}\n'
                             f'SHA-256: {m["java_sources"]["sha256"]}\n')
        if args.temurin:
            kit.rename(companion)
            print(companion, m['java_sources']['sha256'])
        candidate.rename(output)
    print(output)
    print(sha(output.read_bytes()))


if __name__ == '__main__':
    cli = argparse.ArgumentParser()
    cli.add_argument('split', type=Path)
    cli.add_argument('upstream', type=Path)
    cli.add_argument('version')
    cli.add_argument('--frontend', type=Path, default=ROOT, help='Source tree with npm ci for both UIs')
    cli.add_argument('--temurin', type=Path, help='Verified Java source inputs (see docs/TEMURIN-RUNTIME.md)')
    cli.add_argument('--output', type=Path, default=ROOT / 'delivery')
    package(cli.parse_args())
