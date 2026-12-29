"""Build the Android receiver as a separate PIE in the APK's nativeLibraryDir."""
import argparse
import hashlib
import os
from pathlib import Path
import shutil
import subprocess

ROOT = Path(__file__).resolve().parents[2]
OUT = ROOT / 'target/remote-android'
MAIN = ROOT / 'go/modules/androidbridge/kotlin/src/main'
SOURCE = ROOT / 'target/remote/cache/mbedtls-3.6.4.tar.bz2'
MBED = OUT / 'mbedtls-3.6.4'
RTC = ROOT / 'remote/upstream/tailrtc'
ABIS = {'arm64': ('arm64-v8a', 'aarch64-linux-android'), 'amd64': ('x86_64', 'x86_64-linux-android')}
DIGEST = 'ec35b18a6c593cf98c3e30db8b98ff93e8940a8c4e690e66b41dfc011d678110'


def run(*cmd, **kwargs):
    subprocess.run([str(x) for x in cmd], check=True, **kwargs)


def sources():
    OUT.mkdir(parents=True, exist_ok=True)
    if not SOURCE.is_file():
        SOURCE.parent.mkdir(parents=True, exist_ok=True)
        run('curl', '-fLsS', '--retry', '3', '-o', SOURCE,
            'https://github.com/Mbed-TLS/mbedtls/releases/download/mbedtls-3.6.4/' + SOURCE.name)
    if hashlib.sha256(SOURCE.read_bytes()).hexdigest() != DIGEST:
        raise ValueError('Mbed TLS source digest mismatch')
    if not (MBED / '.extracted').is_file():
        run('tar', '-xjf', SOURCE, '-C', OUT)
        (MBED / '.extracted').touch()
    cfg = RTC / 'third_party/mbedtls_tailrtc_config.h'
    dst = MBED / 'include/mbedtls/mbedtls_config.h'
    if cfg.read_bytes() != dst.read_bytes():
        shutil.copyfile(cfg, dst)


def build(arch, ndk):
    abi, triple = ABIS[arch]
    build_dir = OUT / abi
    cc = next((ndk / 'toolchains/llvm/prebuilt').glob('*/bin/clang.exe' if os.name == 'nt' else '*/bin/clang'))
    run('cmake', '-S', ROOT / 'remote/android', '-B', build_dir, '-G', 'Ninja',
        '-DCMAKE_TOOLCHAIN_FILE=' + str(ndk / 'build/cmake/android.toolchain.cmake'),
        '-DANDROID_ABI=' + abi, '-DANDROID_PLATFORM=android-26',
        '-DANDROID_SUPPORT_FLEXIBLE_PAGE_SIZES=ON', '-DCMAKE_BUILD_TYPE=Release',
        '-DMBED_SOURCE=' + MBED.as_posix())
    run('cmake', '--build', build_dir, '--target', 'tailrtc', 'mbedtls', '--parallel', '8')
    dest = MAIN / 'jniLibs' / abi / 'libhppetremote.so'
    dest.parent.mkdir(exist_ok=True, parents=True)
    env = dict(os.environ, GOOS='android', GOARCH=arch, CGO_ENABLED='1',
               CC=f'"{cc.as_posix()}" --target={triple}26',
               CGO_CFLAGS=f'"-I{RTC.as_posix()}/include" -O2',
               CGO_LDFLAGS=f'"-L{build_dir.as_posix()}/lib" -ltailrtc -lmbedtls -lmbedx509 -lmbedcrypto -lm -Wl,-z,max-page-size=16384')
    run('go', 'build', '-buildmode=pie', '-tags', 'tailrtc', '-trimpath', '-ldflags=-s -w',
        '-o', dest, './cmd/hppet-receiver', cwd=ROOT / 'go', env=env)
    print(f'Receiver ready: {dest}')


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('--arch', choices=ABIS, action='append')
    args = parser.parse_args()
    ndk = Path(os.getenv('ANDROID_NDK_HOME') or os.getenv('NDK_HOME') or
               Path(os.environ['ANDROID_HOME']) / 'ndk/27.2.12479018').resolve()
    sources()
    for arch in args.arch or ABIS:
        build(arch, ndk)
