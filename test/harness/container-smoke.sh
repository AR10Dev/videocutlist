#!/usr/bin/env bash
set -euo pipefail

repo=$(git rev-parse --show-toplevel)
engine=${VIDEOCUTLIST_TEST_ENGINE:-podman}
case "$engine" in
podman | docker) ;;
*)
  echo 'VIDEOCUTLIST_TEST_ENGINE must be podman or docker.' >&2
  exit 1
  ;;
esac
for tool in "$engine" node; do
  command -v "$tool" >/dev/null || {
    echo "$tool is required for the container smoke test." >&2
    exit 1
  }
done
if [ "$engine" = podman ] && [ "$(podman info --format '{{.Host.Security.Rootless}}')" != true ]; then
  echo 'Run this disposable smoke test with rootless Podman.' >&2
  exit 1
fi
"$engine" compose version >/dev/null
umask 077
work=$(mktemp -d)
project="vcl-smoke-$(basename "$work" | tr '[:upper:].' '[:lower:]-')"
image=${VIDEOCUTLIST_TEST_IMAGE:-"localhost/$project:local"}
container=
compose() { (cd "$work" && "$engine" compose -p "$project" "$@"); }
# Match the bind mounts' owner to the image UID in the runtime's user namespace.
volume_owner() {
  if [ "$engine" = podman ]; then
    podman unshare "$@"
  else
    sudo -n "$@"
  fi
}
cleanup() {
  status=$?
  trap - EXIT
  if [ "$status" -ne 0 ] && [ -n "$container" ]; then
    "$engine" logs --tail 100 "$container" >&2 || true
  fi
  compose down >/dev/null 2>&1 || true
  volume_owner rm -rf -- "$work"
  if [ -z "${VIDEOCUTLIST_TEST_IMAGE:-}" ]; then
    "$engine" image rm "$image" >/dev/null 2>&1 || true
  fi
  exit "$status"
}
trap cleanup EXIT

if [ -z "${VIDEOCUTLIST_TEST_IMAGE:-}" ]; then
  flags=()
  if [ "$engine" = podman ]; then flags=(--format docker); fi
  "$engine" build "${flags[@]}" -f "$repo/deployments/containers/Dockerfile" -t "$image" "$repo"
fi
if [ -n "${VIDEOCUTLIST_TEST_ARCH:-}" ]; then
  arch=$("$engine" image inspect --format '{{.Architecture}}' "$image")
  if [ "$arch" != "$VIDEOCUTLIST_TEST_ARCH" ]; then
    echo "Expected image architecture $VIDEOCUTLIST_TEST_ARCH, got $arch." >&2
    exit 1
  fi
fi
expected_image=$("$engine" image inspect --format '{{.Id}}' "$image")
cp "$repo/deployments/containers/compose.yaml" "$work/compose.yaml"
cp "$repo/deployments/containers/videocutlist.env.example" "$work/videocutlist.env"
token=$(node -e 'console.log(require("node:crypto").randomBytes(32).toString("hex"))')
printf 'VIDEOCUTLIST_BEARER_TOKEN=%s\n' "$token" >>"$work/videocutlist.env"
mkdir "$work/data" "$work/cache" "$work/exports" "$work/media"
volume_owner chown 10001:10001 "$work/data" "$work/cache" "$work/exports" "$work/media"
"$engine" run --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges \
  --volume "$work/media:/fixture" --entrypoint ffmpeg "$image" \
  -hide_banner -loglevel error -f lavfi -i testsrc2=size=320x180:rate=25 \
  -f lavfi -i sine=frequency=440:sample_rate=48000 -t 4 \
  -c:v libx264 -g 10 -pix_fmt yuv420p -c:a aac /fixture/clip.mp4
export VIDEOCUTLIST_IMAGE="$image"
VIDEOCUTLIST_HOST_PORT=$(node --input-type=module -e '
  import net from "node:net";
  const server = net.createServer();
  server.listen(0, "127.0.0.1", () => {
    console.log(server.address().port);
    server.close();
  });
')
export VIDEOCUTLIST_HOST_PORT
export VIDEOCUTLIST_BIND_ADDRESS=127.0.0.1 VIDEOCUTLIST_DATA_DIR="$work/data"
export VIDEOCUTLIST_CACHE_DIR="$work/cache" VIDEOCUTLIST_EXPORT_DIR="$work/exports"
export VIDEOCUTLIST_MEDIA_DIR="$work/media"
compose up -d
container=$(compose ps -q)
[ -n "$container" ]
[ "$("$engine" inspect --format '{{.HostConfig.ReadonlyRootfs}}' "$container")" = true ]
# shellcheck disable=SC2016 # These substitutions run inside the container.
"$engine" exec "$container" sh -ec '
  [ "$(id -u)" = 10001 ]
  grep -Eq "^CapEff:[[:space:]]+0+$" /proc/1/status
  grep -Eq "^CapBnd:[[:space:]]+0+$" /proc/1/status
  grep -Eq "^NoNewPrivs:[[:space:]]+1$" /proc/1/status
  if touch /etc/vcl-smoke 2>/dev/null; then exit 1; fi
  if touch /srv/videocutlist/media/vcl-smoke 2>/dev/null; then exit 1; fi
  test -r /srv/videocutlist/media/clip.mp4
  temp=$(mktemp /tmp/vcl-smoke.XXXXXX)
  rm "$temp"
'
# Confirm Compose ran the local image that will be published, not a pulled tag.
actual_image=$("$engine" inspect --format '{{.Image}}' "$container")
if [ "${actual_image#sha256:}" != "${expected_image#sha256:}" ]; then
  echo 'Compose did not run the intended local image.' >&2
  exit 1
fi
address=$("$engine" port "$container" 8787/tcp)
VIDEOCUTLIST_TEST_URL="http://$address" VIDEOCUTLIST_TEST_TOKEN="$token" \
  node "$repo/test/harness/container-smoke.mjs" "$container" "$engine"
if [ "$engine" = podman ]; then
  podman healthcheck run "$container"
else
  for _ in {1..45}; do
    health=$(docker inspect --format '{{.State.Health.Status}}' "$container")
    if [ "$health" = healthy ]; then break; fi
    sleep 1
  done
  [ "$health" = healthy ]
fi
echo 'Container smoke test passed: hardening, media, preview/cache, exports, temporary files, restart persistence.'
