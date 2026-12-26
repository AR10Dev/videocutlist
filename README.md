# VideoCutList

**Cut and reorder videos without changing the originals.** Work offline in the Windows or Linux desktop app, or use the same editor with a self-hosted server. Mark the parts you want, arrange them in any order, and let FFmpeg export individual clips or a finished sequence.

[Quick start](#quick-start) · [First export](#your-first-export) · [Configuration](#configuration) · [Troubleshooting](#troubleshooting) · [Backups](#backup-and-restore) · [Development](#development) · [Security](#security)

![VideoCutList showing a sunset preview, five named cuts, a thumbnail timeline and an audio waveform](.github/editor.webp)

## Features

- **Browse your library.** Open folders on your device or server and preview videos without uploading them to a third party.
- **Find the right moment.** Zoom into the waveform and filmstrip, or review pauses, black sections and scene changes with **Auto-detect**.
- **Edit without rewriting media.** Trim, split, label and reorder cuts. Keep alternate takes in the project but exclude them from the export.
- **Export in the background.** Queue several videos at once. Download the results or write them to an export folder. Server jobs continue after you close the editor.
- **Automate workflows.** Use the [HTTP API](api/api.openapi.yaml) or enable the optional Model Context Protocol (MCP) server with scoped credentials.

## Quick start

**VideoCutList v1 is in development.** For videos on this computer, use the [desktop app](#desktop-app). No server is required. To host a library for your browser or desktop clients, clone the repository on the media host and use [Docker Compose or Podman](#docker-compose) or [build from source](#build-from-source). Both server options listen at <http://127.0.0.1:8787>.

### Desktop app

**Current builds are unsigned.** Windows may show a SmartScreen or unknown publisher warning. Download only from a trusted [release](https://github.com/AR10Dev/videocutlist/releases) or a [build you trust](.github/workflows/desktop.yml). If you cannot verify the source, do not run the installer.

Check the SHA-256 of `SHA256SUMS` against the **Desktop** job summary for that build. Then compare the installer's hash with its line in `SHA256SUMS`. Use `Get-FileHash <filename>` in PowerShell or `sha256sum <filename>` on Linux. `BUILDINFO.txt` lists the source commit and build run. Checksums detect changes, not the publisher's identity.

- **Windows:** Install the Microsoft Edge WebView2 Runtime if missing. Run the `-windows-amd64-setup.exe` installer and open **VideoCutList** from Start. The installer includes private copies of FFmpeg and FFprobe. No separate codec download or `PATH` change is needed. Close the app before upgrading or uninstalling.
- **Linux:** On Ubuntu 24.04 x64, run `sudo apt install ./VideoCutList-<tag>-linux-amd64.deb` with the actual filename. This installs WebKitGTK, GStreamer codecs and FFmpeg. Launch **VideoCutList** from the applications menu or run `videocutlist-desktop`.

On first launch, choose where to work:

- **This device** → choose a **Media folder** → **Open workspace**. Editing works offline. Each media folder path has its own projects and [export preferences](#where-clips-are-saved).
- **Connect to a server** → enter the server's [HTTPS base URL](#network-access-and-authentication) and access token → **Connect**. Use the final URL, not a redirect or an API route. The server handles media and export jobs. Projects, preferences and recovery drafts stay separate between workspaces. Files do not sync.

Choose **Open automatically at startup** to set a default. To reconnect to a protected server automatically, also select **Remember token in system keyring** (Windows Credential Manager or Linux Secret Service). Otherwise enter the token each session. **Project menu → Switch workspace** returns to the picker. Save first and wait for local jobs and downloads to finish; switching stops them. Server jobs continue. Forgetting a workspace removes its recent entry and saved token, not its projects or media.

#### Media tools

For local editing, open **Settings → Media tools** to check versions, paths and missing features. If the workspace cannot open, select **This device → Media tools** on the workspace screen instead. Connecting to a server does not require local media tools.

- **Use automatic** checks the bundled copies against the hashes built into the Windows app. If either file is missing or damaged, rerun the installer. It does not silently run a different program. Builds without a bundle, including Linux, use the system tools.
- **Use system tools** searches `PATH`. **Locate installation…** lets you select a trusted folder containing both programs. Verification runs them immediately. On Windows both need the `fd` input protocol.
- A verified choice applies to all local workspaces the next time you open them. Missing encoders or filters can limit preview, detection or export without preventing editing.

### Docker Compose

For a **new installation** on Linux, use Docker with Compose, OpenSSL and curl. The image includes FFmpeg and FFprobe. Release images target Linux `amd64` and `arm64`; the commands below build for your host.

```sh
docker build -f deployments/containers/Dockerfile -t videocutlist:local .
cd deployments/containers
mkdir -p data cache exports media
sudo chown 10001:10001 data cache exports
(
  set -Ceu
  umask 077
  token=$(openssl rand -hex 32)
  {
    cat videocutlist.env.example
    printf '\nVIDEOCUTLIST_BEARER_TOKEN=%s\n' "$token"
  } > videocutlist.env
)
```

From `deployments/containers`, put a video in `media/` or run `export VIDEOCUTLIST_MEDIA_DIR=/absolute/path/to/videos`. The container reads that folder as `/srv/videocutlist/media` **read-only**. UID 10001 needs read access to the files and traversal access to the directories.

```sh
export VIDEOCUTLIST_IMAGE=videocutlist:local
docker compose up -d
curl -fsS --retry 10 --retry-connrefused --retry-delay 1 -w 'HTTP %{http_code}\n' http://127.0.0.1:8787/ready
```

Once you see `HTTP 200`, [open the editor](http://127.0.0.1:8787) and enter the `VIDEOCUTLIST_BEARER_TOKEN` from your private `videocutlist.env`. The browser keeps it in the current tab's memory and asks again on reload. Stop with `docker compose stop`.

Keep using the same image and media directory. In a new shell, repeat the `export` commands or save those settings in `deployments/containers/.env`. Otherwise Compose defaults to `:latest` and `./media`.

<details>
<summary>Compose settings and rootless Podman</summary>

- The [Compose file](deployments/containers/compose.yaml) also accepts `VIDEOCUTLIST_HOST_PORT` in the shell or `.env` to change the host port. The separate [`videocutlist.env`](deployments/containers/videocutlist.env.example) configures the **server inside** the container.
- With rootless Podman, build with `podman build --format docker -f deployments/containers/Dockerfile -t videocutlist:local .` to retain the health check. Replace `sudo chown` with `podman unshare chown` and `docker compose` with `podman compose`. Install a Compose provider first.
- Compose drops all capabilities, disables privilege escalation and uses a read-only root filesystem with a temporary `/tmp`. A bare `docker run` does not apply these protections automatically.

</details>

<details>
<summary>Rootless Podman with systemd (Quadlet) instead of Compose</summary>

For a fresh installation with rootless Podman and a systemd user session, build from the repository root. The [Quadlet unit](deployments/containers/videocutlist.container) maps your user to UID 10001 in the container. Keep these directories owned by your user. It mounts `~/Videos` read-only; adjust the unit if your media is elsewhere. Do not run Compose on the same port.

```sh
podman build --format docker -f deployments/containers/Dockerfile -t localhost/videocutlist:local .
(
  set -Ceu
  umask 077
  mkdir -p ~/.config/containers/systemd ~/.config/videocutlist ~/Videos \
    ~/.local/share/videocutlist-server/data ~/.local/share/videocutlist-server/exports \
    ~/.cache/videocutlist-server
  token=$(openssl rand -hex 32)
  {
    cat deployments/containers/videocutlist.env.example
    printf '\nVIDEOCUTLIST_BEARER_TOKEN=%s\n' "$token"
  } > ~/.config/videocutlist/videocutlist.env
  cat deployments/containers/videocutlist.container > ~/.config/containers/systemd/videocutlist.container
)
```

After setup succeeds, run `systemctl --user daemon-reload` and `systemctl --user start videocutlist.service`. Check `curl -fsS http://127.0.0.1:8787/ready`. Open the editor with the token from `~/.config/videocutlist/videocutlist.env`. The unit starts with your user session. Check logs with `journalctl --user -u videocutlist.service` and stop with `systemctl --user stop videocutlist.service`.

</details>

### Build from source

Build with Go 1.27.5 or newer, Node.js 26.15.0, pnpm 12.29.0 and Make. The binary embeds the web UI. Install FFmpeg and FFprobe on the server. Startup checks both programs and reports missing encoders or filters. If either is outside `PATH`, set its [executable path](#configuration).

```sh
pnpm --dir web install --frozen-lockfile
make build
```

Replace `/absolute/path/to/videos` with a readable folder on the server. Reuse the **same data directory** on every restart. Saved projects live in `$data/videocutlist.db`. A new data directory starts with no saved projects. If you used a temporary directory, [back it up](#backup-and-restore) before the system clears it.

```sh
data="$HOME/.local/share/videocutlist"
(umask 077; mkdir -p "$data/cache" "$data/exports")
VIDEOCUTLIST_DATABASE_PATH="$data/videocutlist.db" \
VIDEOCUTLIST_CACHE_DIR="$data/cache" \
VIDEOCUTLIST_EXPORT_DIR="$data/exports" \
VIDEOCUTLIST_MEDIA_ROOTS_JSON='{"videos":"/absolute/path/to/videos"}' \
VIDEOCUTLIST_LISTEN_ADDRESS=127.0.0.1 \
VIDEOCUTLIST_PORT=8787 \
./videocutlist
```

[Open the editor](http://127.0.0.1:8787). Stop with `Ctrl+C`. This setup uses the default `none` authentication mode. Keep it on loopback.

## Your first export

1. Select a video. Play or seek to the start of a clip and choose **Set in** (`I`). Move to the end and choose **Set out** (`O`). Press `C` to start another cut.
2. Drag a cut's edge on the timeline to trim it, or drag its middle to move it without changing its duration. Hold `Shift` to ignore snapping. Press `Esc` to cancel a drag.
3. In **Cuts**, label the clips and use the grips or move buttons to change **export order** without changing timestamps. Uncheck a cut to skip it. Press `R` to preview the included cuts in order.
4. Save the project and wait for **Saved**. This saves the edit list, not a copy of the video.
5. Open **Export → Export options**. Select **Included cuts** and **One file per video** to join each video's cuts, or **One file per cut** for separate clips. **Gaps between cuts** instead exports the portions outside the included ranges in time order.
6. Check the destination and output count, then choose **Create clips**. Track progress in **Queue**. Save temporary downloads before they expire, or collect files from the selected export folder.

| Export mode | When to use it | Trade-off |
| --- | --- | --- |
| **Fast copy** | Speed matters and approximate boundaries are acceptable. | Avoids re-encoding when possible. Cuts between keyframes can start early or include extra frames. |
| **Precise encode** | The first and last frames matter. | Uses more CPU and temporary disk space. FFmpeg needs `libx264` and `aac`, plus `alac` for temporary audio when joining multiple cuts. |

### Editing and managing projects

- **Find media.** Search across all indexed folders, filter by file type or sort by name, date, duration or size. If a scan skips unreadable files, fix those files and rescan. Other readable videos remain available.
- **Navigate.** Use `,` and `.` for adjacent frames and `[` and `]` for keyframes. `Space` plays or pauses, `Ctrl` + wheel zooms at the pointer and `Shift` + wheel pans. `B` splits a cut. `Shift` + `/` opens shortcut help. Change preview speed and letter shortcuts in **Settings → General**. Shortcuts apply outside text fields and dialogs.
- **Edit several cuts.** Select rows in **Cuts** to include, exclude or delete them together. Undo the group with `Ctrl`/`Cmd` + `Z`. In **Auto-detect → Advanced**, try **Speech** or **Long pauses** and adjust **Range padding**. Accepted ranges append without reordering existing cuts.
- **Keep versions.** Use **Project tools** to duplicate a project or download its JSON. Neither copies the videos. **Revision history** opens one of up to 25 previous saves as a draft. Save to make it the newest revision, or reload to discard it. Prefer JSON for whole projects or CSV to retain exclusions; chapters text loses exclusion flags.
- **Reuse export options.** **Export presets** save processing, container, arrangement, cut selection and naming, not tracks or destinations. In a batch, check each video's settings. **Queue** shows progress, download expiry and older batches. On this device, use **Open output folder** for completed folder exports.

### Where clips are saved

On **This device**, choose a **Destination** in **Export**. Check **Output preview** before creating clips. The ellipsis stands for a unique suffix; exports never overwrite an original or an existing clip.

- **Subfolder beside source** is the default for new workspaces. For example, clips from `Trips/Holiday.mp4` go in `Trips/Exports/`. To change the name, enter one folder name (not a path) and choose **Apply**.
- **Same folder as source** puts clips next to each original, even when the videos are in different folders.
- **Browse for a custom folder** opens the system picker. You can choose a writable folder inside or outside the library. Existing workspaces keep their previous **Export folder**.
- **Temporary downloads** are available for 24 hours. Save a copy under a new filename before it expires.

**Remember this choice for new videos** sets the default for this workspace. Clear it to return to the workspace default for new videos. Videos already in a project keep their own destinations. Use **Selected videos** to check or change each one before a batch export.

Leave the hidden VideoCutList manifests with your clips. They let a library refresh skip generated files without hiding other videos in the same folder. When connected to a server, you can choose only from destinations configured by its administrator.

## Configuration

These variables configure self-hosted servers, not **This device**. Run one server per installation. Each server owns its library, saved projects and job queue. Instances do not synchronize automatically. Keep SQLite on local storage and originals outside the cache and temporary download directories.

| Environment variable | Purpose |
| --- | --- |
| `VIDEOCUTLIST_DATABASE_PATH` | Required. Persistent SQLite file for projects, settings and jobs. |
| `VIDEOCUTLIST_CACHE_DIR` | Required. Writable, regenerable preview data. |
| `VIDEOCUTLIST_EXPORT_DIR` | Required. Writable space for output files and temporary clips. |
| `VIDEOCUTLIST_DESTINATIONS_JSON` | Optional. Replaces the destination list. For a writable media root, an entry such as `{"id":"clips","label":"Clips","kind":"source_adjacent","mediaRoot":"/video","subfolder":"Exports"}` saves under each source folder. Use `"sameFolder":true` instead of `subfolder` to save alongside originals. Omitting both keeps the legacy `.videocutlist-exports` folder. |
| `VIDEOCUTLIST_MEDIA_ROOTS_JSON` | Map stable aliases to server paths, e.g. `{"shows":"/video/shows","talks":"/video/talks"}`. Use `{}` for an empty library. |
| `VIDEOCUTLIST_FFMPEG_PATH`, `VIDEOCUTLIST_FFPROBE_PATH` | Override executable paths if the tools are not on `PATH`. |
| `VIDEOCUTLIST_AUTH_MODE` | `none` (loopback only), `bearer` or `trusted_proxy`. Compose uses `bearer`. |
| `VIDEOCUTLIST_PREVIEW_GLOBAL_LIMIT`, `VIDEOCUTLIST_EXPORT_LIMIT` | Compose starts with two preview workers and one export worker. Measure resource use before increasing either. |

See the [example environment](deployments/containers/videocutlist.env.example) for cache and preview settings. The preview cache limit does not cap export storage. Check disk space for both intermediate files and final output.

### Network access and authentication

Keep the backend private. For remote access, use HTTPS and `bearer` authentication. Set `VIDEOCUTLIST_BEARER_TOKEN` to a secret of at least 32 bytes with no control characters, for example the output of `openssl rand -hex 32`. Never put tokens in URLs, logs or source control.

MCP is disabled by default. Set `VIDEOCUTLIST_MCP_ENABLED=true` to enable `/mcp`, then create **separate** credentials in Settings. Limit permissions, media and project scope. The HTTP bearer token is not an MCP credential. Keep MCP off untrusted networks.

<details>
<summary>HTTPS reverse proxy and production checks</summary>

For [Caddy](https://caddyserver.com/docs/caddyfile/directives/reverse_proxy) on the same host as the loopback-published service, replace the hostname below with your DNS name:

```caddyfile
video.example.com {
    reverse_proxy 127.0.0.1:8787
}
```

- Configure DNS and certificate renewal, persist Caddy's storage and validate the Caddyfile before reloading. Keep certificate verification enabled. Let clients supply their own token; do not inject a shared token at the proxy.
- Set `VIDEOCUTLIST_TRUSTED_PROXY_CIDRS` to the exact **transport peer** the server sees, not the browser IP. A container bridge may translate loopback to a gateway address. Trust only controlled peers, never whole private networks or `/0`. In `trusted_proxy` mode the peer itself grants access. Use it only behind an authenticating proxy that clients cannot bypass.
- Keep the UI and API on the same origin. Review `VIDEOCUTLIST_PUBLIC_BASE_URL` and allow only exact additional origins in `VIDEOCUTLIST_ALLOWED_ORIGINS` if needed. CORS is not authentication. Do not buffer server-sent events or cut off long-running job streams.
- Verify HTTPS, an unauthorized API request returning `401` in bearer mode, an authenticated request, preview, queue updates and a download. Check that spoofed forwarded headers cannot grant access and the direct backend port is unreachable from untrusted hosts.
- `/health` and `/ready` are public probes, not authentication tests. Protect `/metrics`. Monitor errors, queue delay, FFmpeg failures, cache misses, SQLite pool waits, memory and free disk space. Test concurrency on representative media before setting resource limits.

</details>

## Troubleshooting

| Symptom | What to do |
| --- | --- |
| A project is missing or a save failed | **Keep the tab open.** Check the server, database path, connection and free space. Restore the original installation and choose **Retry save**, or **Save as new project** on the current server. **Recover local edits** may offer a draft at the same browser address. Do not clear site data. |
| Another client saved first | **Save local work as new project** preserves both versions. **Reload remote project** replaces your local edits. |
| A video is missing | Clear the search and file type filter. Check **Settings → Media library**, restore the path and read access, then **Rescan library**. If a project reports missing or changed media, choose the replacement in **Media** and confirm **Relink**. Recheck cut times and tracks before saving; relinking resets track selection. |
| Preview is unavailable | Use a browser with Media Source Extensions and H.264/AAC support. If all browsers fail, check FFmpeg, FFprobe and cache space. You can still seek and set markers manually. |
| **Create clips** is unavailable | Read the messages in **Export**. Check the destination and included cuts for each selected video. If the source changed, rescan and verify the cut times. |
| A download will not start | Use HTTPS or localhost, allow service workers and check that the proxy serves the app, download worker and media routes. |

## Backup and restore

**Desktop:** Save projects, finish jobs and quit the app. Connect all media and export drives. The checksums below establish which exports belong to the workspace; **they do not copy your files**.

1. Start the app with `--maintenance` to skip automatic opening. On Linux, run `videocutlist-desktop --maintenance`. In Windows PowerShell, run `& "$env:LOCALAPPDATA\Programs\VideoCutList\VideoCutList.exe" --maintenance`.
2. Select a local workspace in **Recent workspaces** without opening it. Choose **Backup and restore → Prepare checksums**. Repeat for each workspace, then quit.
3. Copy the entire VideoCutList folder (`%APPDATA%\VideoCutList` on Windows, `$XDG_CONFIG_HOME/VideoCutList` or `~/.config/VideoCutList` on Linux), all export folders including hidden manifests, and original media. Keep the backup private. Server projects need a server backup; saved tokens stay in the OS keyring.
4. To restore, quit the app, restore the trusted copies to their original paths, then start with `--maintenance` again. Before opening any workspace, select each restored workspace and choose **Backup and restore → Verify restored exports**. Temporary downloads resume their expiry rules. Files without proofs remain unmanaged.

**Server:** Save every open edit, finish or cancel jobs, then stop the server. Never copy just a live `.db` file or delete its sidecar files. SQLite can have committed changes in its [write-ahead log](https://www.sqlite.org/wal.html). Keep the whole database directory, including `-wal` and `-shm` files if present.

Keep the database, export files and manifests, configuration, proxy settings and exact binary or image digest together. Back up original media separately, preserving root aliases and paths. The cache can be rebuilt. Encrypt off-host backups: the database and environment can contain credentials.

<details>
<summary>Make an offline backup and rehearse a restore</summary>

With the server stopped, run `./videocutlist export-backup-proof` with the same environment as the service **before copying exports**. This records checksums for files the installation owns. For Compose, use the same image and mount settings as the running service. From `deployments/containers` with the default directories and a private, writable `/secure/backup`:

```sh
(
  set -eu
  umask 077
  backup_dir=$(mktemp -d /secure/backup/videocutlist.XXXXXXXX)
  docker compose stop videocutlist
  docker compose run --rm --no-deps videocutlist export-backup-proof
  sudo tar -cpf - data exports videocutlist.env > "$backup_dir/state.tar"
  (cd "$backup_dir" && sha256sum state.tar > state.tar.sha256)
  docker compose start videocutlist
)
```

If a step fails, investigate before restarting. Include custom destinations and configuration separately. For rootless Podman use `podman compose` and `podman unshare tar` instead of `sudo tar`.

1. Verify `sha256sum -c state.tar.sha256` in the backup directory. Extract the trusted archive into a **new, empty directory** with `sudo tar --numeric-owner -xpf state.tar -C /restore` or the Podman equivalent. Retain the untouched archive.
2. As the database owner, run `sqlite3 -readonly /restore/data/videocutlist.db 'PRAGMA integrity_check;'`. Require exactly `ok`.
3. Configure a separate, isolated instance with the restored data and exports, an empty writable cache, the same read-only media paths and a different loopback port. Disable MCP. For Compose use a distinct project and verify UID 10001 has access.
4. **Before starting the restored server**, run `./videocutlist export-restore-ownership` with the restored configuration, or `docker compose run --rm --no-deps videocutlist export-restore-ownership` against the restored mounts. This verifies the proofs and updates file identities for expiry. Manage unverified files from older backups manually; names and sizes alone do not prove ownership.
5. Verify readiness, project revisions, media resolution, a restored download and a new export. Never run two servers against the same data.

</details>

<details>
<summary>Give an independent clone a new installation identity</summary>

A normal restore keeps the original identity. Only for a separate clone, stop the cloned server and run the following against the **clone only**, never the source:

```sh
sqlite3 /path/to/cloned-videocutlist.db 'DELETE FROM installation_identity;'
```

The clone generates a new identity at startup. Copied projects and credentials remain intact; review access before exposing the clone.

</details>

## Development

The [Go server](cmd/videocutlist) embeds the [SolidJS frontend](web/src). The [OpenAPI contract](api/api.openapi.yaml) drives the generated clients and server types.

Use the [source build tools](#build-from-source) plus `golangci-lint`, ShellCheck and `shfmt` as pinned or installed in [CI](.github/workflows/ci.yml). Run `make web-install` to install both sets of locked JavaScript dependencies.

| Command | Purpose |
| --- | --- |
| `make check` | Lint, type-check, build, run unit tests and `go vet`. |
| `make smoke` | Run `make check` and the Chromium end-to-end suite. |
| `make test-real-media` | Fetch a checksum-verified video fixture, exercise real exports and run browser tests. |
| `go test ./internal/db -run '^$' -bench '^BenchmarkCatalogSearch$' -cpu 1,4 -benchmem` | Exercise concurrent searches over 10,000 indexed videos. |
| `make test-podman` | Check a disposable rootless Compose installation, authentication, storage and restart. |
| `make generate-go-api` and `pnpm --dir web run api:generate` | Regenerate bindings after changing the API contract. |

Install Chromium with `pnpm --dir web exec playwright install chromium` before browser tests. `make run` uses `.cache/videocutlist` by default, separate from the quick-start installation.

For a [bug report](https://github.com/AR10Dev/videocutlist/issues), include the version, browser, steps, expected and actual results, and request ID if available. Remove credentials, private filenames and sensitive log data. For a pull request, describe the change and the checks you ran.

### Building the desktop app

On an Ubuntu 24.04 x64 builder with the [source build tools](#build-from-source), use:

```sh
sudo apt install build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev nsis dpkg gcc-mingw-w64-x86-64 nasm xz-utils curl
pnpm --dir web install --frozen-lockfile
make desktop-packages
(cd dist/desktop/v0.0.0-dev && sha256sum -c SHA256SUMS)
```

`make desktop` builds just the Linux executable at `dist/videocutlist-desktop`. Packaging also cross-compiles the Windows app and creates the per-user installer. Override `TAG` for versioned builds. The [desktop workflow](.github/workflows/desktop.yml) tests the Linux and Windows packages and keeps a downloadable `desktop-<attempt>` artifact for 14 days. Choose a successful run for the commit you want; pull request builds can contain unreviewed code.

Packaging downloads and verifies pinned [FFmpeg and x264 source archives](deployments/desktop/build-media-tools.sh) and builds separate Windows executables. The installer includes the GPL v2-or-later tools, notices and licenses under `%LOCALAPPDATA%\Programs\VideoCutList\tools`. Its `source` folder contains the matching archives and build script. To rebuild the tools offline on Linux with the dependencies above, copy that folder and run `bash source/build-media-tools.sh new-output-directory`. Review applicable licensing and patent requirements before redistribution.

### Verifying a signed desktop release

Development packages remain unsigned. For a signed release, obtain the expected tag, full commit ID, Windows certificate SHA-256 and signing key fingerprint independently of the download. Use a trusted checkout of the verification script, the trusted public key, GnuPG with `--assert-signer` support and osslsigncode with `-require-leaf-hash`. From the downloaded release directory run:

```sh
bash /path/to/videocutlist/deployments/desktop/verify-signed.sh \
  "$TAG" "$COMMIT" "$WINDOWS_CERT_SHA256" "$GPG_FINGERPRINT"
```

Require a successful exit. The signature covers the checksums for both packages and build metadata. The verifier also checks the Windows installer signature. Checksums alone do not authenticate a release.

Maintainers: only from a clean checkout of the exact release tag, with the Linux build tools above and authorized signing keys, run:

```sh
TAG="$TAG" bash deployments/desktop/package.sh --sign \
  "$P12_PATH" "$WINDOWS_CERT_SHA256" "$GPG_FINGERPRINT" "$HTTPS_TIMESTAMP_URL"
```

Keep the certificate outside the checkout and enter its password at the prompt. This signs the Windows app and installer, signs the checksum list and verifies the staged files before placing them in `dist/signed/$TAG/`. It does not publish them. Test both installers on their target systems before release.

The [container workflow](.github/workflows/containers.yml) tests Docker Compose on native Linux amd64 and arm64 runners without publishing. Release images record the source repository, commit and tag in the OCI `source`, `revision` and `version` labels. Images are unsigned too.

## Security

Before the first release, report issues against the commit you tested. After launch, only the latest release will receive security fixes.

[Report a vulnerability privately](https://github.com/AR10Dev/videocutlist/security/advisories/new) through GitHub. Include the affected release or commit, impact and minimal reproduction steps without real credentials or private media. **Do not open a public issue for an unpatched vulnerability.**

If private reporting is unavailable, contact the maintainers privately through GitHub. Maintainers acknowledge reports and coordinate remediation and disclosure through GitHub Security Advisories. No response time is guaranteed.

## License

VideoCutList is available under the [MIT License](LICENSE).
