"""Check a trusted local Windows release build, without launching the user's player."""
import argparse
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import subprocess
import tempfile
import zipfile


def sha(path):
    with path.open('rb') as f:
        return hashlib.file_digest(f, 'sha256').hexdigest()


def prepare(base, success):
    result = subprocess.run([base / '首次使用.exe', '--prepare-only'], cwd=base, capture_output=True,
                            creationflags=subprocess.CREATE_NO_WINDOW, timeout=120,
                            env={**os.environ, 'HTTPS_PROXY': 'http://127.0.0.1:1'})
    if (result.returncode == 0) != success:
        raise RuntimeError(f'Unexpected status: {result.returncode} {result.stdout[-160:]}')


def check(package, original, upstream):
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
        for name in ('LICENSE', 'LICENSE-UPSTREAM-MIT', 'NOTICE-INTEGRATED.md'):
            assert z.read(name).replace(b'\r\n', b'\n') == (project / name).read_bytes().replace(b'\r\n', b'\n'), name
        for name in names:
            assert not name.startswith('/') and not any(x in name for x in ('\\', ':'))
            assert '..' not in PurePosixPath(name).parts
            assert name in allowed or name.startswith('licenses/')
        z.extractall(root)
        metadata = root / 'build-manifest.json'
        raw = metadata.read_bytes()
        m = json.loads(raw)
        original = json.loads(source.read('build-manifest.json').decode('utf-8-sig'))
        assert all(m[k] == value for k, value in original.items())
        assert sha(root / 'ListenTogether.exe') == original['launcher_sha256']
        assert sha(root / 'bin/server.jar') == original['backend_sha256']
        assert sha(upstream) == m['upstream_asset_sha256']
        local = root / 'MusicParty.exe'
        local.write_bytes(b'corrupt download')
        prepare(root, False)
        assert not (root / 'bin/jre').exists()
        local.write_bytes(upstream.read_bytes())
        metadata.write_bytes(raw + b' ')
        prepare(root, False)
        assert not (root / 'bin/jre').exists()
        metadata.write_bytes(raw)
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
    args = parser.parse_args()
    check(args.package, args.original, args.upstream)
