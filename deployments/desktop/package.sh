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
mkdir -p "$out"
stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT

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
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags desktop,production,embed_frontend \
  -ldflags="-H windowsgui" -o "$stage/VideoCutList.exe" ./cmd/videocutlist-desktop
makensis -V2 "-DAPP=$stage/VideoCutList.exe" "-DOUTPUT=$out/$exe" "-DVERSION=$version" deployments/desktop/windows.nsi

commit=$(git rev-parse HEAD 2>/dev/null || echo unknown)
if [[ $commit != unknown && -n $(git status --porcelain) ]]; then
  commit+=-dirty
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
signed=false
windows_exe_sha256=$app_hash
EOF
sha256sum "$deb" "$exe" BUILDINFO.txt >SHA256SUMS
