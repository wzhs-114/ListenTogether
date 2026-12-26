"""Pin the audited Temurin subset and the source materials for its release."""
import hashlib
import json
from pathlib import Path
import zipfile

# Reproduced on Windows from the official JDK. Reject *any* change to the tree
# before applying the Microsoft runtime exclusion below.
JRE_SHA = '81d22fa71cbc1d6801435c40e6456817873a8162015f6f48b4c3705b7b4a9aeb'
SOURCES = {
    'OpenJDK21U-jdk-sources_21.0.12_8.tar.gz': '4a7347be4f598178adffc9d91a468a857c1eaf95756837afb213bc9986032af9',
    'OpenJDK21U-jdk_x64_windows_hotspot_21.0.12_8.zip.json': 'e90bec67a0d5afd6543ddd76aa0a67a2f0016bc9c273d85db6f8e5fc1667a2c9',
    'temurin-build.zip': '3f1818f38aef1dd44d8d7586ec029a5d550f08873f0e998a0f1199c061058579',
}
GUIDE = Path(__file__).resolve().parents[1] / 'docs/TEMURIN-RUNTIME.md'


def java_subset(hashes):
    jre = {n: h for n, h in hashes.items() if n.startswith('jre/')}
    if hashlib.sha256(json.dumps(jre, sort_keys=True).encode()).hexdigest() != JRE_SHA:
        raise ValueError('Unreviewed Java runtime. Recheck sources and licenses.')
    excluded = ('jre/bin/api-ms-', 'jre/bin/ucrtbase.', 'jre/bin/msvcp', 'jre/bin/vcruntime')
    shipped = {k for k in jre if not k.startswith(excluded)}
    if len(shipped) != 136:
        raise ValueError('Unexpected Java subset')
    return shipped


def source_bundle(folder, target, hashes, shipped):
    with zipfile.ZipFile(target, 'x', zipfile.ZIP_STORED) as bundle:
        for name, expected in SOURCES.items():
            data = (folder / name).read_bytes()
            if hashlib.sha256(data).hexdigest() != expected:
                raise ValueError(f'Wrong Temurin source asset: {name}')
            bundle.writestr(zipfile.ZipInfo(name), data)
        bundle.writestr(zipfile.ZipInfo(GUIDE.name), GUIDE.read_bytes())
        bundle.writestr(zipfile.ZipInfo('runtime-sha256.json'), json.dumps(
            {name: hashes[name] for name in shipped}, indent=2, sort_keys=True) + '\n')
