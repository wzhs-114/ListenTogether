"""Exercise a trusted test updater in a temporary Windows installation only."""
import argparse
import ctypes
from ctypes import wintypes
from hashlib import sha256
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import time
import zipfile


def check(value, message):
    if not value:
        raise RuntimeError(message)


def hashes(root):
    return {name: sha256((root / name).read_bytes()).hexdigest() for name in
            ('ListenTogether.exe', 'bin/server.jar', '首次使用.exe', 'build-manifest.json', 'data/sentinel.txt')}


def main(args):
    api = ctypes.WinDLL("kernel32", use_last_error=True)
    lock = api.CreateFileW
    lock.argtypes = [wintypes.LPCWSTR, wintypes.DWORD, wintypes.DWORD, wintypes.LPVOID,
                     wintypes.DWORD, wintypes.DWORD, wintypes.HANDLE]
    lock.restype = wintypes.HANDLE
    with tempfile.TemporaryDirectory(prefix='lt-lock-test-') as tmp:
        root = Path(tmp)
        with zipfile.ZipFile(args.base) as base, zipfile.ZipFile(args.public_base) as public:
            for name in base.namelist():
                if name.startswith('bin/'):
                    base.extract(name, root)
            for name in ('ListenTogether.exe', '首次使用.exe', 'build-manifest.json'):
                public.extract(name, root)
        (root / 'data').mkdir()
        (root / 'data/sentinel.txt').write_text('retained')
        exe = root / 'ListenTogether.exe'
        helper = root / '.listentogether-next.exe'
        shutil.copyfile(args.updater, helper)
        before = hashes(root)
        with zipfile.ZipFile(args.public_target) as target:
            meta = json.loads(target.read('build-manifest.json').decode('utf-8-sig'))
            after = {**before, 'ListenTogether.exe': meta['launcher_sha256'], 'bin/server.jar': meta['backend_sha256']}
            for name in ('首次使用.exe', 'build-manifest.json'):
                after[name] = sha256(target.read(name)).hexdigest()
        check(before['bin/server.jar'] != after['bin/server.jar'], 'use two different backends')
        for persistent in (True, False):
            backups = set(root.glob('ListenTogether-backup-*'))
            h = lock(str(exe), 0x80000000, 1, None, 3, 0, None)
            check(h != ctypes.c_void_p(-1).value, 'failed to lock test launcher')
            try:
                with subprocess.Popen([helper, '--quiet'], cwd=root, creationflags=subprocess.CREATE_NO_WINDOW) as p:
                    if not persistent:
                        # Wait until replaces have begun. Do not read the EXE
                        # itself as that may introduce another sharing violation.
                        end = time.monotonic() + 12
                        while time.monotonic() < end and p.poll() is None:
                            if sha256((root / 'build-manifest.json').read_bytes()).hexdigest() == after['build-manifest.json']:
                                break
                            time.sleep(0.02)
                        time.sleep(0.30)
                        api.CloseHandle(wintypes.HANDLE(h))
                        h = None
                    try:
                        code = p.wait(timeout=20)
                    except subprocess.TimeoutExpired:
                        p.kill()
                        raise
            finally:
                if h is not None:
                    api.CloseHandle(wintypes.HANDLE(h))
            check(len(set(root.glob('ListenTogether-backup-*')) - backups) == 1, 'missing backup')
            check((code != 0) == persistent, 'unexpected updater exit code')
            check(hashes(root) == (before if persistent else after), 'unexpected file contents')
            print('PASS persistent lock, rollback' if persistent else 'PASS transient lock, recovery')
        # An installed public base already owns the runtime, even when the
        # new public ZIP ships a different subset. Never fetch it again.
        subprocess.run([root / '首次使用.exe', '--prepare-only'], cwd=root, capture_output=True,
                       creationflags=subprocess.CREATE_NO_WINDOW, check=True, timeout=60,
                       env={**os.environ, 'HTTPS_PROXY': 'http://127.0.0.1:1', 'NO_PROXY': ''})
        for name, expected in meta['runtime_sha256'].items():
            check(sha256((root / 'bin' / name).read_bytes()).hexdigest() == expected, name)
        check(hashes(root) == after, 'offline verification changed the installation')
        print('PASS offline preparation after upgrade, all runtime hashes match')


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    for option in ('base', 'public-base', 'public-target', 'updater'):
        parser.add_argument('--' + option, required=True, type=Path)
    main(parser.parse_args())
