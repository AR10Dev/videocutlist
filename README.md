# VideoCutList

VideoCutList is a self-hosted web application for organizing video media, reviewing clips, and preparing exports. It scans configured media roots and uses FFmpeg/FFprobe for media operations.

**Upgrading an existing installation?** Read the [upgrade and rollback guide](docs/runbooks/upgrade.md) first. Databases from before Goose require a separate installation; do not delete or overwrite the original files.

## Quick start (local source)

Build from the repository root with Go 1.27.5 or newer, Node.js 26.15.0, pnpm 12.29.0 and Make:

```sh
pnpm --dir web install --frozen-lockfile
make build
```

The resulting `./videocutlist` embeds the browser UI. You need FFmpeg and FFprobe on the server, but not Node.js or pnpm. If the executables aren't on your path, set `VIDEOCUTLIST_FFMPEG_PATH` and `VIDEOCUTLIST_FFPROBE_PATH`.

**Start or restart** with the same data directory each time. To browse videos, replace `{}` below with a mapping such as `{"media":"/absolute/path/to/videos"}`. Keep the alias and path stable and originals outside the cache and export directories.

```sh
data="$HOME/.local/share/videocutlist"
(umask 077; mkdir -p "$data/cache" "$data/exports")
VIDEOCUTLIST_DATABASE_PATH="$data/videocutlist.db" \
VIDEOCUTLIST_CACHE_DIR="$data/cache" \
VIDEOCUTLIST_EXPORT_DIR="$data/exports" \
VIDEOCUTLIST_MEDIA_ROOTS_JSON='{}' \
VIDEOCUTLIST_LISTEN_ADDRESS=127.0.0.1 \
VIDEOCUTLIST_PORT=8787 \
./videocutlist
```

Open <http://127.0.0.1:8787>. Stop with Ctrl-C. The default authentication mode is `none`; keep this setup on loopback.

**Where are my projects?** Saved projects live in `$data/videocutlist.db`. A new temporary directory starts an empty installation. If you used `mktemp -d` before, reuse that directory while it still exists and [back it up](docs/runbooks/production.md) before cleanup. The development target `make run` uses a separate `.cache/videocutlist` directory by default.

If a project is missing, keep the tab open. Restart with the original database and choose **Retry save**, or choose **Save as new project** to keep a copy in the current installation. **Recover local edits** can restore a draft when available in the same browser at the same address. It is not a backup.

The server works without an open browser. Projects and background jobs belong to that server, not to a browser or MCP session. Run one instance beside each machine's media and connect to the intended instance; instances do not automatically synchronize libraries or transfer originals.

For a first edit, see [Make a clip and troubleshoot common problems](docs/editing.md). It covers cut order, export accuracy, save conflicts and browser downloads.

## Configuration and deployment

The server reads `VIDEOCUTLIST_*` environment variables. Database, cache, and export paths are required. See [`deployments/containers/videocutlist.env.example`](deployments/containers/videocutlist.env.example) for container defaults and authentication examples, and the [container runbook](docs/runbooks/containers.md) for Compose setup, storage, proxy, and exposure guidance.

Precise exports require FFmpeg’s `libx264` and `aac` encoders. Merging multiple cuts with precise encoding also requires `alac` for temporary audio. Leave room on the export volume for both the temporary clips and the final file.

Authentication modes are `none`, `bearer`, and `trusted_proxy`. `none` is restricted to a loopback listener. Bearer mode requires a control-free token of at least 32 bytes; generate one with `openssl rand -hex 32` and store it as a secret. Trusted-proxy mode requires explicit trusted peer CIDRs. Only use it when the server is reachable solely through those proxy peers; forwarded client-address headers are not a substitute for network isolation. Review allowed origins and public-base-URL settings when deploying behind a reverse proxy.

MCP is disabled by default. Enabling it exposes the `/mcp` endpoint; create scoped MCP credentials through application settings and grant only required permissions/media/project scope. MCP credentials are separate from HTTP bearer authentication. Do not expose MCP to untrusted networks.

### Cloning an installation database

A database clone carries the source installation's opaque identity. To make the clone a separate installation, stop the server using the clone, then delete only its identity row while the database is offline:

```sh
sqlite3 /path/to/cloned-videocutlist.db 'DELETE FROM installation_identity;'
```

Start the cloned server afterward; it creates a new identity automatically. Do not run this command against the source database. This reset changes only installation identity and leaves the cloned projects, credentials, and other database content intact.

## Support and development

The project supports the latest release. It supports the current design only; backward compatibility with older databases or configurations is not promised. Back up application data before upgrades. To run the project checks, see `make check`; `make smoke` also runs browser end-to-end tests.

See [SECURITY.md](SECURITY.md) for vulnerability reporting and [LICENSE](LICENSE) for license terms.
