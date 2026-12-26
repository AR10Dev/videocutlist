#!/usr/bin/env bash
set -euo pipefail

tag=${TAG:-v0.0.0-dev}
if [[ $(go env GOOS)/$(go env GOARCH) != linux/amd64 || ! $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$ ]]; then
  echo "Expected a Linux x64 builder and TAG=vX.Y.Z or vX.Y.Z-rc.1" >&2
  exit 1
fi
version=${tag#v}
name="VideoCutList-$tag"
out="$PWD/dist/desktop/$tag"
signed=false
require_release_checkout() {
  local head tagged status
  head=$(git -C "$root" rev-parse --verify HEAD)
  tagged=$(git -C "$root" rev-parse --verify "refs/tags/$tag^{commit}")
  status=$(git -C "$root" status --porcelain)
  if [[ $head != "$commit" || $tagged != "$commit" || -n $status ]]; then
    echo 'Signing requires a clean checkout of the exact release tag' >&2
    exit 1
  fi
}

if (($#)); then
  if [[ $# != 5 || $1 != --sign || ! -f $2 || ! $3 =~ ^[[:xdigit:]]{64}$ ||
    ! $4 =~ ^[[:xdigit:]]{40}$ || $5 != https://* ]]; then
    echo 'Usage: package.sh [--sign CERT.p12 WINDOWS_CERT_SHA256 GPG_FINGERPRINT HTTPS_TIMESTAMP_URL]' >&2
    exit 2
  fi
  root="$PWD"
  commit=$(git rev-parse --verify HEAD)
  require_release_checkout
  signed=true
  target="$PWD/dist/signed/$tag"
  mkdir -p dist/signed
  test ! -e "$target" || {
    echo "Release already exists: $target" >&2; exit 1
  }
  make desktop
fi
mkdir -p dist
stage=$(mktemp -d "$PWD/dist/package.XXXXXXXX")
if $signed; then out="$stage/release"; fi
mkdir -p "$out"
trap 'rm -rf -- "$stage"' EXIT

sign_windows() {
  osslsigncode sign -pkcs12 "$2" -askpass -h sha256 -ts "$4" -in "$1" -out "$1.signed"
  osslsigncode verify -require-leaf-hash "sha256:$3" -in "$1.signed"
  mv "$1.signed" "$1"
}

pkg="$stage/deb"
install -Dm755 dist/videocutlist-desktop "$pkg/usr/bin/videocutlist-desktop"
install -Dm644 deployments/desktop/videocutlist.desktop "$pkg/usr/share/applications/videocutlist.desktop"
install -Dm644 LICENSE "$pkg/usr/share/doc/videocutlist-desktop/copyright"
mkdir -p "$pkg/DEBIAN"
cat >"$pkg/DEBIAN/control" <<EOF
Package: videocutlist-desktop
Version: ${version/-/\~}
Architecture: amd64
Maintainer: VideoCutList contributors <AR10Dev@users.noreply.github.com>
Section: video
Priority: optional
Depends: libgtk-3-0, libwebkit2gtk-4.1-0, ffmpeg, gstreamer1.0-plugins-good, gstreamer1.0-plugins-bad, gstreamer1.0-libav
Description: Edit video cut lists locally or on a VideoCutList server
EOF
deb="$name-linux-amd64.deb"
dpkg-deb --root-owner-group --build "$pkg" "$out/$deb"

exe="$name-windows-amd64-setup.exe"
tools="$stage/tools"
bash deployments/desktop/build-media-tools.sh "$tools"
ffmpeg_hash=$(sha256sum "$tools/ffmpeg.exe" | cut -d ' ' -f1)
ffprobe_hash=$(sha256sum "$tools/ffprobe.exe" | cut -d ' ' -f1)
pins="-X videocutlist/internal/mediatools.bundledFFmpeg=$ffmpeg_hash -X videocutlist/internal/mediatools.bundledFFprobe=$ffprobe_hash"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags desktop,production,embed_frontend \
  -ldflags="-H windowsgui $pins" -o "$stage/VideoCutList.exe" ./cmd/videocutlist-desktop
if $signed; then sign_windows "$stage/VideoCutList.exe" "$2" "$3" "$5"; fi
makensis -V2 "-DTOOLS=$tools" "-DAPP=$stage/VideoCutList.exe" "-DOUTPUT=$out/$exe" "-DVERSION=$version" deployments/desktop/windows.nsi

if $signed; then
  sign_windows "$out/$exe" "$2" "$3" "$5"
else
  commit=$(git rev-parse HEAD 2>/dev/null || echo unknown)
  if [[ $commit != unknown && -n $(git status --porcelain) ]]; then
    commit+=-dirty
  fi
fi
run=local
if [[ ${GITHUB_ACTIONS:-} == true ]]; then
  run="$GITHUB_SERVER_URL/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID/attempts/$GITHUB_RUN_ATTEMPT"
fi
app_hash=$(sha256sum "$stage/VideoCutList.exe" | cut -d ' ' -f1)
cd "$out"
rm -f SHA256SUMS.asc
cat >BUILDINFO.txt <<EOF
version=$tag
commit=$commit
build=$run
signed=$signed
windows_exe_sha256=$app_hash
ffmpeg_sha256=$ffmpeg_hash
ffprobe_sha256=$ffprobe_hash
EOF
sha256sum "$deb" "$exe" BUILDINFO.txt >SHA256SUMS
if $signed; then
  require_release_checkout
  gpg --local-user "$4" --armor --detach-sign SHA256SUMS
  bash "$root/deployments/desktop/verify-signed.sh" "$tag" "$commit" "$3" "$4"
  mv -T "$out" "$target"
fi
