#!/usr/bin/env bash
# Linux x86-64: bash build-media-tools.sh NEW_OUTPUT_DIRECTORY
# Requires make, gcc, gcc-mingw-w64-x86-64, pkg-config, nasm, xz-utils and curl.
set -euo pipefail

ffmpeg="ffmpeg-9.1.tar.xz"
x264=x264_0.165.3223+git20250910.0480cb0.orig.tar.xz
here=$(dirname "$(realpath "$0")")
mkdir "${1:?supply a new output directory}"
out=$(realpath "$1")
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
mkdir "$out/source"
cp "$here/build-media-tools.sh" "$out/source/"

source_archive() {
  local url=$1 hash=$2 name=$3 src="$out/source/$3.tar.xz"
  if [[ -f $here/$name.tar.xz ]]; then
    cp "$here/$name.tar.xz" "$src"
  else
    curl --fail --silent --show-error --location --proto '=https' --max-time 180 -o "$src" "$url"
  fi
  printf '%s  %s\n' "$hash" "$src" | sha256sum --check --strict
  mkdir "$work/$name"
  tar -xJf "$src" --strip-components=1 -C "$work/$name"
}
source_archive "https://ffmpeg.org/releases/$ffmpeg" 1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433 ffmpeg
source_archive "https://deb.debian.org/debian/pool/main/x/x264/$x264" de68ca43d0c6e09baeb86a38ed5cde86b0a84a21d6babcc569804201dc9df133 x264

host=x86_64-w64-mingw32
jobs=$(nproc)
cd "$work/x264"
./configure --host="$host" --cross-prefix="$host-" --prefix="$work/prefix" \
  --enable-static --disable-cli --disable-opencl
make -j"$jobs" install-lib-static
cp COPYING "$out/x264-COPYING.txt"

cd "$work/ffmpeg"
export PKG_CONFIG_PATH="" PKG_CONFIG_LIBDIR="$work/prefix/lib/pkgconfig"
./configure --target-os=mingw32 --arch=x86_64 --cross-prefix="$host-" \
  --pkg-config=pkg-config --pkg-config-flags=--static --extra-ldflags=-static \
  --disable-autodetect --disable-ffplay --disable-doc --disable-debug --disable-network \
  --enable-gpl --enable-libx264
make -j"$jobs" ffmpeg.exe ffprobe.exe
cp ffmpeg.exe ffprobe.exe "$out/"
cp COPYING.GPLv2 "$out/FFmpeg-COPYING.txt"
cp LICENSE.md "$out/FFmpeg-LICENSE.md"
cat >"$out/NOTICE.txt" <<EOF
FFmpeg and FFprobe (https://ffmpeg.org) with x264 (https://www.videolan.org/developers/x264.html)
Copyright the FFmpeg developers and the x264 authors. GPL version 2 or later, without warranty.
This software is based in part on the work of the Independent JPEG Group.
See FFmpeg-COPYING.txt, FFmpeg-LICENSE.md and x264-COPYING.txt.

Unmodified corresponding sources in source/: ffmpeg.tar.xz = $ffmpeg
and x264.tar.xz = $x264. Rebuild with source/build-media-tools.sh on Linux.
EOF
