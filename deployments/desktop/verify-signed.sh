#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 4 || ! $1 =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$ ||
  ! $2 =~ ^[a-f0-9]{40}$ || ! $3 =~ ^[[:xdigit:]]{64}$ || ! $4 =~ ^[[:xdigit:]]{40}$ ]]; then
  echo 'Usage (in release folder): verify-signed.sh TAG COMMIT WINDOWS_CERT_SHA256 GPG_FINGERPRINT' >&2
  exit 2
fi
name="VideoCutList-$1"
setup="$name-windows-amd64-setup.exe"
gpg --batch --assert-signer "$4" --verify SHA256SUMS.asc SHA256SUMS
sha256sum "$name-linux-amd64.deb" "$setup" BUILDINFO.txt | cmp - SHA256SUMS
grep -Fx "version=$1" BUILDINFO.txt
grep -Fx "commit=$2" BUILDINFO.txt
grep -Fx 'signed=true' BUILDINFO.txt
osslsigncode verify -require-leaf-hash "sha256:$3" -in "$setup"
