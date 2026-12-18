#!/usr/bin/env bash
set -euo pipefail

if ((EUID != 0)); then
  echo "run as root (for example: sudo $0)" >&2
  exit 1
fi
caps=${VIDEOCUTLIST_TAILSCALE_APP_CAPS:-}
[[ -n $caps ]] || {
  echo "VIDEOCUTLIST_TAILSCALE_APP_CAPS is required" >&2
  exit 2
}
case $caps in
*[!A-Za-z0-9./,:_-]*)
  echo "VIDEOCUTLIST_TAILSCALE_APP_CAPS has invalid characters" >&2
  exit 2
  ;;
esac
command -v tailscale >/dev/null || {
  echo "tailscale is not installed" >&2
  exit 1
}
systemctl is-active --quiet tailscaled || {
  echo "tailscaled is not active" >&2
  exit 1
}
systemctl is-active --quiet videocutlist || {
  echo "videocutlist is not active" >&2
  exit 1
}
target=http://127.0.0.1:8787
curl --fail --silent --show-error "$target/ready" >/dev/null

# Serve and Funnel report the same ServeConfig, including foreground sessions.
check_serve() {
  tailscale serve status --json | python3 -IS -c '
import json
import sys

def unique_fields(pairs):
    fields = dict(pairs)
    if len(fields) != len(pairs):
        sys.exit("Ambiguous Tailscale status: duplicate JSON key")
    return fields

def check_private(config):
    if not isinstance(config, dict) or config.keys() - {"TCP", "Web", "Services", "AllowFunnel", "Foreground"}:
        sys.exit("Unrecognized Tailscale Serve configuration")
    if not all(isinstance(value, dict) for value in config.values()):
        sys.exit("Invalid Tailscale Serve configuration")
    if any(enabled is not False for enabled in config.get("AllowFunnel", {}).values()):
        sys.exit("Funnel is enabled or its state is unclear; disable it before using Serve")
    for session in config.get("Foreground", {}).values():
        check_private(session)

try:
    status = json.load(sys.stdin, object_pairs_hook=unique_fields)
    if status is None and sys.argv[1] == "before":
        sys.exit(0)
    check_private(status)
    if sys.argv[1] == "after" and not any(
        host.endswith(":443") and server["Handlers"].get("/", {}).get("Proxy") == sys.argv[2]
        for host, server in status.get("Web", {}).items()
    ):
        sys.exit("Serve is not proxying " + sys.argv[2] + " on port 443")
except (ValueError, KeyError, TypeError, AttributeError):
    sys.exit("Cannot read Tailscale Serve status")
' "$1" "$target"
}

check_serve before
tailscale serve --bg --https=443 "--accept-app-caps=$caps" "$target"
check_serve after
