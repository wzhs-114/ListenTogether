"""Check a trusted local Windows release build, without launching the user's player."""
import argparse
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import subprocess
import tempfile
import zipfile

import temurin_runtime


def sha(path):
    with path.open('rb') as f:
        return hashlib.file_digest(f, 'sha256').hexdigest()


def prepare(base, success, online=False):
    result = subprocess.run([base / '首次使用.exe', '--prepare-only'], cwd=base, capture_output=True,
                            creationflags=subprocess.CREATE_NO_WINDOW, timeout=900 if online else 120,
                            env=None if online else {**os.environ, 'HTTPS_PROXY': 'http://127.0.0.1:1', 'NO_PROXY': ''})
    if (result.returncode == 0) != success:
        raise RuntimeError(f'Unexpected status: {result.returncode} {result.stdout[-160:]}')
    if online:
        print(result.stdout.decode('utf-8', errors='replace').replace('\r', '\n')[-360:])


def check(package, original, upstream, online):
    with (zipfile.ZipFile(package) as z, zipfile.ZipFile(original) as source,
          tempfile.TemporaryDirectory(prefix='ListenTogether 离线 ') as temp):
        root = Path(temp)
        names = z.namelist()
        assert len(names) == len(set(n.casefold() for n in names)) and z.testzip() is None
        allowed = {'LICENSE', 'LICENSE-UPSTREAM-MIT', 'README-INTEGRATED.md', 'NOTICE-INTEGRATED.md',
                   'cloudflared-release.json',
                   'build-manifest.json', '开始使用.txt', '首次使用.exe', 'ListenTogether.exe',
                   'bin/cloudflared.exe', 'bin/licenses/cloudflared/LICENSE', 'bin/server.jar'}
        assert allowed.issubset(names)
        project = Path(__file__).resolve().parents[1]
        if 'docs/TEMURIN-RUNTIME.md' in names:
            allowed.add('docs/TEMURIN-RUNTIME.md')
            assert z.read('docs/TEMURIN-RUNTIME.md') == temurin_runtime.GUIDE.read_bytes()
        m = json.loads(z.read('build-manifest.json'))
        if 'java_sources' in m:
            source_name = f'ListenTogether-v{m["release"]}-Java-Sources.zip'
            assert m['java_sources']['asset'] == source_name
            companion = package.with_name(source_name)
            assert sha(companion) == m['java_sources']['sha256']
            pointer = z.read('licenses/java-source.txt').decode()
            assert source_name in pointer and m['java_sources']['sha256'] in pointer
            java = temurin_runtime.java_subset(m['runtime_sha256'])
            assert len(m['upstream_sections']) == 51
            assert set(m['upstream_sections']) == set(m['runtime_sha256']) - java - {
                'cloudflared.exe', 'licenses/cloudflared/LICENSE'}
            allowed.update('bin/' + k for k in java)
            with zipfile.ZipFile(companion) as kit:
                assert sorted(kit.namelist()) == sorted([*temurin_runtime.SOURCES,
                                                        'runtime-sha256.json', 'TEMURIN-RUNTIME.md'])
                assert kit.read('TEMURIN-RUNTIME.md') == temurin_runtime.GUIDE.read_bytes()
                assert json.loads(kit.read('runtime-sha256.json')) == {k: m['runtime_sha256'][k] for k in java}
                for name, digest in temurin_runtime.SOURCES.items():
                    with kit.open(name) as file:
                        assert hashlib.file_digest(file, 'sha256').hexdigest() == digest
            assert allowed.issubset(names)
        for name in ('LICENSE', 'LICENSE-UPSTREAM-MIT', 'NOTICE-INTEGRATED.md'):
            assert z.read(name).replace(b'\r\n', b'\n') == (project / name).read_bytes().replace(b'\r\n', b'\n'), name
        for name in names:
            assert not name.startswith('/') and not any(x in name for x in ('\\', ':'))
            assert '..' not in PurePosixPath(name).parts
            assert name in allowed or name.startswith('licenses/')
        z.extractall(root)
        metadata = root / 'build-manifest.json'
        raw = metadata.read_bytes()
        original = json.loads(source.read('build-manifest.json').decode('utf-8-sig'))
        assert all(m[k] == value for k, value in original.items())
        assert sha(root / 'ListenTogether.exe') == original['launcher_sha256']
        assert sha(root / 'bin/server.jar') == original['backend_sha256']
        assert sha(upstream) == m['upstream_asset_sha256']
        missing = [root / 'bin' / name for name in m['upstream_sections']]
        assert missing and not any(p.exists() for p in missing)
        if online:
            with tempfile.TemporaryDirectory(prefix='ListenTogether 联网 ') as remote:
                z.extractall(remote)
                prepare(Path(remote), True, online=True)
                for name, digest in original['runtime_sha256'].items():
                    assert sha(Path(remote) / 'bin' / name) == digest, name
        local = root / 'MusicParty.exe'
        local.write_bytes(b'corrupt download')
        prepare(root, False)
        assert not any(p.exists() for p in missing)
        local.write_bytes(upstream.read_bytes())
        metadata.write_bytes(raw + b' ')
        prepare(root, False)
        assert not any(p.exists() for p in missing)
        metadata.write_bytes(raw)
        prepare(root, True)
        (root / 'bin/ffmpeg.exe').unlink()
        prepare(root, True)
        local.unlink()
        prepare(root, True)
        for name, digest in original['runtime_sha256'].items():
            assert sha(root / 'bin' / name) == digest, name
        conflict = root / 'bin/netease-api.exe'
        conflict.write_bytes(b'do not replace me')
        prepare(root, False)
        assert conflict.read_bytes() == b'do not replace me'
        print('PASS ZIP:', len(names), 'entries. Runtime:', len(m['runtime_sha256']),
              'files verified. Offline, repeat, malformed source, manifest and conflict tests passed.')


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('package', type=Path)
    parser.add_argument('original', type=Path)
    parser.add_argument('upstream', type=Path)
    parser.add_argument('--online', action='store_true', help='Also test GitHub in a clean temp directory')
    args = parser.parse_args()
    check(args.package, args.original, args.upstream, args.online)
