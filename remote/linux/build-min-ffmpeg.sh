#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
# Build the minimal FFmpeg used by hppet-remote for pipe-based H.265/AV1
# encoding and H.264/H.265/AV1 decoding. Keeping the FFmpeg dependency closure
# small avoids bundling Ubuntu's full ffmpeg/libavfilter dependency tree in the
# AppImage.
set -euo pipefail

root=$(cd -- "$(dirname -- "$0")/../.." && pwd)
out=${1:-$root/target/min-ffmpeg/ffmpeg}
work=${FFMPEG_BUILD_DIR:-$root/target/min-ffmpeg}
version=7.1.1
sha256=733984395e0dbbe5c046abda2dc49a5544e7e0e1e2366bba849222ae9e3a03b1
tarball="$work/ffmpeg-$version.tar.xz"

mkdir -p "$work/src" "$(dirname -- "$out")"
if [[ ! -f "$tarball" ]]; then
    curl -fsSL --retry 5 --retry-delay 2 -o "$tarball.tmp" "https://ffmpeg.org/releases/ffmpeg-$version.tar.xz"
    mv -f "$tarball.tmp" "$tarball"
fi
echo "$sha256  $tarball" | sha256sum -c -

src="$work/src/ffmpeg-$version"
if [[ ! -d "$src" ]]; then
    tar -xJf "$tarball" -C "$work/src"
fi
cd "$src"

extra=()
if ! command -v nasm >/dev/null 2>&1 && ! command -v yasm >/dev/null 2>&1; then
    extra+=(--disable-x86asm)
fi

./configure \
    --prefix="$work/install" \
    --disable-everything \
    --disable-autodetect \
    --disable-doc \
    --disable-debug \
    --disable-network \
    --disable-avdevice \
    --disable-postproc \
    --disable-ffplay \
    --disable-ffprobe \
    --disable-shared \
    --enable-static \
    --enable-gpl \
    --enable-libx265 \
    --enable-libaom \
    --enable-libdav1d \
    --enable-swscale \
    --enable-avfilter \
    --enable-protocol=pipe \
    --enable-decoder=rawvideo,h264,hevc,libdav1d \
    --enable-encoder=rawvideo,wrapped_avframe,libx265,libaom_av1 \
    --enable-parser=h264,hevc,av1 \
    --enable-demuxer=rawvideo,h264,hevc,obu \
    --enable-muxer=hevc,ivf,yuv4mpegpipe \
    --enable-filter=scale,format \
    "${extra[@]}"

make -j"$(nproc)"
install -m 0755 ffmpeg "$out"
strip --strip-all "$out" 2>/dev/null || true
echo "built minimal ffmpeg: $out"
