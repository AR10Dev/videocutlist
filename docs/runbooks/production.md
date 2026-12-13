# Production operations

Use one application process per installation, with the SQLite database on local storage, not a shared/network filesystem. Start with the [container deployment](containers.md) and its read-only media mount. Passing local tests is not a capacity guarantee or a security certification for your deployment.

## HTTPS reverse proxy

For a Caddy proxy running on the **same host** as the loopback-published Compose service, a minimal Caddyfile is:

```caddyfile
video.example.com {
    reverse_proxy 127.0.0.1:8787
}
```

Replace the hostname with your own DNS name. Caddy obtains and renews public certificates when DNS, inbound ports, and certificate-authority reachability are configured correctly. Persist Caddy's certificate/account storage. Do not use a test CA or disable TLS verification in production. Validate the configuration with `caddy validate --config /path/to/Caddyfile` before reloading it.

Keep these application settings in the private `videocutlist.env`:

```dotenv
VIDEOCUTLIST_AUTH_MODE=bearer
VIDEOCUTLIST_BEARER_TOKEN=<a randomly generated secret>
VIDEOCUTLIST_TRUSTED_PROXY_CIDRS=127.0.0.1/32
```

The trusted CIDR is the **transport peer observed by the application**, not the browser address. Container networking can translate the host's loopback connection to a bridge/gateway address; inspect your runtime and use the exact peer CIDR instead if necessary. Do not trust all private networks or `/0`. A proxy in another container needs an isolated network and its actual peer address, not this host-loopback example.

Bearer authentication is still required through the proxy. Let the client supply its application token; do not inject a global token into every unauthenticated request. Do not log authorization headers or put tokens in URLs. Leave MCP disabled unless needed; its separately issued scoped credentials are not the HTTP bearer token.

Caddy replaces untrusted incoming `X-Forwarded-For`, `X-Forwarded-Host`, and `X-Forwarded-Proto` by default. Do not configure additional upstream trusted proxies unless you control them and understand their header behavior. The application must trust only the proxy peer to recognize the external HTTPS origin. Keep its direct port loopback-only and firewall container networks. In `trusted_proxy` authentication mode the peer itself grants access: use it only behind an authenticating proxy with enforced network isolation. Bearer mode avoids relying on peer trust for authentication.

Do not buffer event streams or impose a short total response timeout: detection/job observation uses SSE. Caddy recognizes `text/event-stream` and flushes it immediately by default. Keep the frontend and API on the same public origin unless deliberately configuring exact `VIDEOCUTLIST_ALLOWED_ORIGINS`; CORS is not authentication. Do not add wildcard origins to work around a proxy error.

Verify from an independent client:

- HTTPS certificate verification succeeds without insecure flags; HTTP redirects to HTTPS.
- An unauthenticated API request returns 401; an authorized request works. `/health` and `/ready` are public probes, not authentication tests.
- Spoofed forwarded headers do not change authorization or admit a foreign browser origin.
- Preview playback, SSE updates, and a real export/download work through the proxy.
- The backend port is unreachable from untrusted hosts; secrets do not appear in proxy logs.

## Backup and restore

The simplest consistent backup is an **offline backup**. Schedule downtime, let active exports complete or cancel them, then stop the application. Do not copy only a live `.db` file: SQLite's WAL may contain committed changes. Do not manually delete `-wal` or `-shm` files.

For the default relative directories, use the same image that was running the service. Run from `deployments/containers` (adjust paths for customized mounts):

```sh
(
    set -eu
    # Choose a new, private directory outside the application mounts.
    umask 077
    backup_dir=$(mktemp -d /secure/backup/videocutlist.XXXXXXXX)
    docker compose stop videocutlist
    # Record checksums for exports the stopped installation still owns.
    docker compose run --rm --no-deps videocutlist export-backup-proof
    # Copy the stopped database, exports (including manifests), and settings.
    # On failure, stop here and investigate before restarting the application.
    sudo tar -cpf - data exports videocutlist.env > "$backup_dir/state.tar"
    (cd "$backup_dir" && sha256sum state.tar > state.tar.sha256)
    docker compose start videocutlist
)
```

Prepare `/secure/backup` as a private, writable backup location first. For rootless Podman, use `podman compose` and replace `sudo tar` with `podman unshare tar`: the host user cannot read mode-0600 files owned by the container UID. Use the same approach for additional export destinations you intend to back up.

Protect the archive as a secret: the environment and database may contain credentials and private project metadata. Store the image digest/version and proxy configuration alongside it. Source media requires its **own** backup; preserve media-root aliases and paths. Preview cache is regenerable and need not be backed up. Copy backups off-host with encryption and a retention policy.

Rehearse restoration into **new, empty directories**, never over a running installation:

1. Verify the archive checksum. Extract the trusted archive into an isolated restore directory with `sudo tar --numeric-owner -xpf` (Docker) or `podman unshare tar --numeric-owner -xpf` (rootless Podman). Leave the original installation and backup unchanged.
2. With the restored application stopped, run `sqlite3 -readonly /restore/data/videocutlist.db 'PRAGMA integrity_check;'` with the same privileges used for extraction. Require exactly `ok`; do not open the only backup copy for repair.
3. Point Compose mounts at the restored data and exports, an empty writable cache, and matching read-only media. Verify UID 10001 can access the writable mounts, including inside Podman's user namespace. Use the recorded image, a separate Compose project and loopback port, and no external access or MCP for the drill.
4. **Before starting the restored application**, run `docker compose run --rm --no-deps videocutlist export-restore-ownership` (or use `podman compose`). It verifies the backup proofs and records the restored files' new identities so expiry still works. Do not replace missing proof with a filename or size match. Older backups without proof require manual retention management for unverified files.
5. Start the restored installation. Verify readiness, authenticated project contents/revisions, media resolution, an existing restored download, and a new export/download. Measure downtime and data age against your recovery objectives. Do not point two processes at the same data directory.

Online database backups require SQLite's backup API or `VACUUM INTO`, plus a deliberate consistency policy for exports/configuration; a live filesystem copy is not an equivalent shortcut.

## Capacity and monitoring

Start with the shipped `VIDEOCUTLIST_PREVIEW_GLOBAL_LIMIT=2` and `VIDEOCUTLIST_EXPORT_LIMIT=1`. More concurrent FFmpeg processes can worsen latency or exhaust memory. Set host/container CPU, memory, process and disk limits for your media workload; do not disable the OOM killer. Watch free space on database, cache and export volumes. Cache size limits do not cap export storage.

Measure on representative codecs, durations, resolutions, catalog sizes and storage. Include cold/warm preview, seeking, stream-copy versus precise exports, concurrent read/write requests, disconnects and cancellation. Record p50/p95/p99, errors, queue delay, CPU/RSS, disk use and output correctness. A short loopback run on a tiny fixture is a regression baseline, not a production throughput or soak result.

Protect `/metrics` with authentication and network policy. Monitor readiness, HTTP failures/latency, job failures/queueing, preview cache hit/miss, FFmpeg failures, `database_pool_wait_count`, `database_pool_wait_duration_seconds`, and database connection use. The database pool is intentionally limited to one connection; measure contention before changing it. HTTP duration summaries are not mergeable fleet-percentile histograms. Add host-level disk/memory/process monitoring and alerts, and verify that alerts actually reach an operator.

## Primary references

- [Caddy reverse proxy: headers and streaming](https://caddyserver.com/docs/caddyfile/directives/reverse_proxy)
- [Caddy automatic HTTPS](https://caddyserver.com/docs/automatic-https)
- [SQLite WAL: local-storage requirements and persistent WAL state](https://www.sqlite.org/wal.html)
- [SQLite supported backup techniques](https://www.sqlite.org/backup.html)
- [Go database connection-pool behavior](https://go.dev/doc/database/manage-connections)
- [Docker resource constraints](https://docs.docker.com/engine/containers/resource_constraints/)
