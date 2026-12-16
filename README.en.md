<div align="center">

<a href="https://github.com/mmyysnd/CineSail">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/logo-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/images/logo-light.svg">
    <img alt="CineSail · 影帆" src="docs/images/logo-light.svg" width="96" height="96">
  </picture>
</a>

<h1>CineSail · 影帆</h1>

<p><strong>A lightweight, playback-first self-hosted video streaming site</strong></p>

<p>One Go binary with an embedded web interface and SQLite. Organize your movies, shows, and home videos<br>in a strictly read-only library and watch from any phone, tablet, or desktop browser.</p>

<p>
  <a href="https://github.com/mmyysnd/CineSail/releases"><img src="https://img.shields.io/github/v/release/mmyysnd/CineSail?style=flat-square&color=d4a259&labelColor=18181b" alt="Release"></a>
  <a href="https://github.com/mmyysnd/CineSail/pkgs/container/cinesail"><img src="https://img.shields.io/badge/ghcr.io-amd64%20%7C%20arm64-3b82f6?style=flat-square&logo=docker&logoColor=white&labelColor=18181b" alt="Docker Image"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/mmyysnd/CineSail?style=flat-square&color=52525b&labelColor=18181b" alt="License"></a>
</p>

<p>
  <a href="README.md">简体中文</a> · <strong>English</strong>
  &nbsp;&nbsp;|&nbsp;&nbsp;
  <a href="#quick-start">Quick Start</a> ·
  <a href="#getting-started">Getting Started</a> ·
  <a href="#https-and-reverse-proxy">HTTPS</a> ·
  <a href="#updates-and-backups">Updates &amp; Backups</a> ·
  <a href="#plugins">Plugins</a> ·
  <a href="#faq">FAQ</a>
</p>

</div>

---

## Highlights

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>Read-Only &amp; Local-First</strong><br>
      Reads existing posters, NFO files, and external subtitles straight from disk. Never renames, moves, or deletes your media, with no forced online scraping.
    </td>
    <td width="50%" valign="top">
      <strong>Direct-Play First</strong><br>
      Streams the original file whenever the browser supports it; steps up to remuxing, audio-only conversion, or hardware-accelerated video transcoding only when required and permitted.
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>Structured Media Library</strong><br>
      Dedicated handling for movies (with multi-version grouping), TV series (seasons and episodes), and general/home videos, plus local and remote <code>.strm</code> sources.
    </td>
    <td width="50%" valign="top">
      <strong>Multi-User &amp; Guest Isolation</strong><br>
      Sign in to sync resume positions, favorites, and watch history across devices. Configure visible libraries and playback permissions per user, with an independent guest toggle.
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>No Client App Needed</strong><br>
      Switch between English, Simplified Chinese, and Traditional Chinese (Taiwan) without reloading. The responsive layout and light and dark themes work across desktop, tablet, and mobile browsers.
    </td>
    <td width="50%" valign="top">
      <strong>Single-Binary &amp; Self-Maintaining</strong><br>
      One executable embeds the frontend and SQLite, handling cache eviction, daily database backups, and disk protection automatically. Extend capabilities via sandboxed plugins.
    </td>
  </tr>
</table>

> [!NOTE]
> CineSail includes no films, streaming sources, or preinstalled plugins. Everything displayed comes strictly from your own collection.

### Playback controls

- Click the video to play or pause and double-click to toggle full screen. Drag the timeline to preview a time, then release to seek.
- On desktops and tablets, playback settings open above the timeline and the controls stay visible. When a side or bottom drawer opens, both bars fade out and on-screen text subtitles move beside or above the drawer.
- In playback settings, press `Esc` to go back one level and again to close the menu. Closing a panel with the keyboard returns focus to the button that opened it.
- The timeline shows elapsed time on the left and total duration on the right. Controls sit underneath. On phones and in tight spaces, the volume slider hides and the mute button stays visible. Open **More actions** for controls that do not fit. Live streams show a Live label in place of the timeline.
- The volume and subtitle timing sliders match the timeline. Drag either slider or focus it and use the left and right arrow keys to adjust volume by 1% or subtitle timing by 0.5 seconds.
- On touchscreens, tap to show or hide controls. Hold for 2× playback and release to restore your speed.
- On phones with a browser that supports orientation lock, entering full screen switches to landscape. You can turn the phone either way. Exiting full screen or leaving the player restores your usual rotation settings.
- For on-demand video, double-tap either side of the picture or press the left or right arrow key to skip 10 seconds by default. The same keys work when the timeline has focus. In **Playback settings**, set **Skip interval** to 5, 10, 15 or 30 seconds, or 1 or 5 minutes. Your browser remembers the selection.
- In landscape or full screen, you can lock the controls. Swipe horizontally to preview a seek, or vertically on the left for picture brightness and on the right for volume. Live streams do not support seeking. Some devices require hardware volume buttons and use system controls in native video full screen.

---

## Quick Start

Official targets: **Linux x86-64 (amd64) and ARM64**. **Docker Compose** is recommended; a **systemd installer** is available for hosts without Docker. **Choose one method**—do not run both side by side.

> [!IMPORTANT]
> **Keep initial setup private**: the first person to complete the wizard becomes the administrator, and setup closes permanently afterward.
> Start on a trusted LAN and do not expose public ports or a public reverse proxy until your admin account is created. On a public server, bind Docker to `127.0.0.1:7245:7245` and use an SSH tunnel for setup; with the installer, restrict access via your cloud firewall first.

### Option 1: Docker Compose (Recommended)

Requires Docker Engine (Linux containers) and Docker Compose v2. Public images are published on [GitHub Packages](https://github.com/mmyysnd/CineSail/pkgs/container/cinesail) and default to the latest stable release, `ghcr.io/mmyysnd/cinesail:latest` (to pin [v0.3.0](https://github.com/mmyysnd/CineSail/releases/tag/v0.3.0), use `ghcr.io/mmyysnd/cinesail:0.3.0`).

1. Create a dedicated directory and download [docker-compose.yml](https://raw.githubusercontent.com/mmyysnd/CineSail/v0.3.0/deploy/docker-compose.yml):

```bash
mkdir -p /opt/cinesail && cd /opt/cinesail
curl -fsSLO https://raw.githubusercontent.com/mmyysnd/CineSail/v0.3.0/deploy/docker-compose.yml
```

2. Create a `.env` file beside it, replacing `/path/to/media` with the absolute path to an **existing** media folder on the host:

```dotenv
CINESAIL_MEDIA='/path/to/media'
CINESAIL_DATA_DIR=/opt/cinesail/data
```

<details>
<summary>Optional <code>.env</code> overrides</summary>

| Variable | Default | Description |
| --- | --- | --- |
| `CINESAIL_BIND` | `0.0.0.0` | Set to `127.0.0.1` for local reverse proxy or SSH tunnel access only |
| `CINESAIL_PORT` | `7245` | Host port exposed by Docker (for example `8080`) |
| `CINESAIL_IMAGE` | `ghcr.io/mmyysnd/cinesail:latest` | Set to `ghcr.io/mmyysnd/cinesail:0.3.0` to pin a release |
| `TZ` | `Asia/Shanghai` | Server time zone used for scheduled scans and backups |

</details>

3. Start the container and check health:

```bash
docker compose up -d
docker exec cinesail cinesail health
```

Open `http://SERVER-IP:7245` (or `http://localhost:7245` on the host itself) to complete the setup wizard.

### Option 2: Docker Run

Replace `/path/to/media` with the absolute path of an existing media directory on your server, then run in the same shell:

```bash
export CINESAIL_MEDIA='/path/to/media'
docker run -d \
  --name cinesail \
  --restart unless-stopped \
  -p 7245:7245 \
  -v /opt/cinesail/data:/data \
  --mount "type=bind,source=$CINESAIL_MEDIA,target=/media,readonly" \
  -e TZ=Asia/Shanghai \
  ghcr.io/mmyysnd/cinesail:latest
```

| Argument | What it means |
| --- | --- |
| `/opt/cinesail/data:/data` | Stores accounts, settings, the library index, and playback progress. **Keep it when updating**, and never place it inside your media folder. |
| `target=/media,readonly` | Mounts media read-only. Enter the **container path** (e.g. `/media/Movies`) in the wizard and console, not the host path. Local targets inside `.strm` files follow the same rule. Add additional mounts such as `/media/movies` and `/media/series` if needed. |
| `-p 7245:7245` | To change the port, edit only the left side (e.g. `8080:7245`). Use `127.0.0.1:7245:7245` when sitting behind a local proxy or SSH tunnel. |
| `TZ=Asia/Shanghai` | Set your local time zone so scheduled scans and daily backups run on time. |

> [!TIP]
> Exported variables apply only to the current shell—set `CINESAIL_MEDIA` again if recreating the container from a new shell. The container runs as `root` by default to simplify mount permissions. To run as a non-root user, insert `--user 1000:1000` (your UID:GID) before the image name, create the data directory beforehand, and grant write access to data plus read/traverse access to media.

### Option 3: Linux Systemd Service (No Docker)

Requires Linux, `systemd`, and root privileges (well suited for Debian 13, Ubuntu 24.04, etc.); Go and Node.js are not required:

```bash
curl -fsSLo cinesail-install.sh https://raw.githubusercontent.com/mmyysnd/CineSail/main/deploy/install.sh && sudo bash cinesail-install.sh
```

The installer downloads the latest stable archive for your architecture, verifies its SHA-256 checksum, installs FFmpeg, creates a dedicated `cinesail` user, and registers a service that starts on boot. Your media folders only need read and directory-traverse permissions for the `cinesail` user—never write access.

| Option | Purpose |
| --- | --- |
| `--port 8080`, `--data /srv/cinesail-data` | Custom port or dedicated empty data directory on first install (defaults: `7245`, `/var/lib/cinesail`). Place custom data under a root-managed location such as `/srv`, not a home, temp, or media directory. |
| `--version VERSION`, `--from-source` | Install a specific release, or compile that release from source on the host instead of downloading a prebuilt binary. |
| `--no-ffmpeg` | Skip FFmpeg installation and use an existing copy (without FFmpeg, only direct playback is available). |
| `--update`, `--uninstall` | Updates keep config and data; uninstall also retains data by default. **Only pass `--purge` if you truly want to delete all CineSail data.** |

Environment config lives in `/etc/cinesail/cinesail.env`. Check status with `systemctl status cinesail` and stream logs with `journalctl -u cinesail -f`.

<details>
<summary><strong>Optional: Build from Source</strong></summary>

- **Build and install as a systemd service**: download `cinesail-install.sh` above, then run:

```bash
sudo bash cinesail-install.sh --version 0.3.0 --from-source
```

- **Build your own Docker image**: from the root of the [v0.3.0 source tree](https://github.com/mmyysnd/CineSail/tree/v0.3.0), run:

```bash
docker build --build-arg VERSION=0.3.0 -t cinesail:local .
```

For Docker Run, replace the image name with `cinesail:local`. For Compose, add `CINESAIL_IMAGE=cinesail:local` to `.env` and run `docker compose up -d --pull never`.

</details>

---

## Getting Started

1. **Finish the setup wizard**: Open the site, pick your language and theme, and create your administrator account (there are no preset credentials).
2. **Add media libraries**: Each library uses one content kind (movies, series, or videos). Add your first library in the wizard or skip it for later. Docker deployments use container paths (e.g. `/media/Movies`); systemd installations use real host paths.
3. **Access the admin console**: The public site intentionally exposes no admin link. Navigate directly to `/console` and sign in as an administrator to manage libraries, users, transcoding, plugins, and settings.

### Media Organization

Give each movie a `Title (Year)` folder; keep alternate cuts or resolutions in the same folder with a suffix (e.g. `Harbour Lights (2025) - 4K.mkv`). Give each TV series its own folder and include `S01E01` markers in episode filenames. External subtitles match the video filename, optionally with a language tag such as `.zh`:

```text
Media/
├── Movies/
│   └── Harbour Lights (2025)/
│       ├── Harbour Lights (2025) - 4K.mkv
│       ├── Harbour Lights (2025) - 1080p.mp4
│       ├── Harbour Lights (2025) - 1080p.zh.srt
│       ├── poster.jpg
│       └── movie.nfo
├── Series/
│   └── Northbound (2024)/
│       └── Season 01/
│           └── Northbound S01E01.mkv
└── Videos/
    └── Family/
        └── First swim.mp4
```

- **Local metadata**: Place `poster.jpg`, `fanart.jpg`, and Kodi-style `movie.nfo` / `tvshow.nfo` alongside your media for offline-ready artwork and descriptions.
- **`.strm` files**: Create a UTF-8 plain-text `.strm` file named like the movie or episode (e.g. `Harbour Lights (2025).strm`) containing a single line with an authorized direct media URL (such as `https://media.example.com/harbour.mp4`, not a web page) or an absolute local/container path. CineSail reads `.strm` files without modifying them.

---

## HTTPS and Reverse Proxy

An IP address and port work out of the box on a trusted LAN. Before exposing your site to the internet, put it behind an HTTPS reverse proxy, open only ports `80` / `443` publicly, and restrict `7245` to localhost or the proxy host.

**Caddy** (on the same host as CineSail; replace `video.example.com` with your domain):

```caddyfile
video.example.com {
    reverse_proxy 127.0.0.1:7245 {
        flush_interval -1
    }
}
```

**Nginx**: Start from [deploy/nginx.conf.example](deploy/nginx.conf.example) and substitute your domain and certificate paths (stream buffering is already disabled and long timeouts are configured).

> [!NOTE]
> Serve CineSail at the root of a domain or subdomain (such as `https://video.example.com`); subpaths like `/cinesail/` are not supported. Afterward, verify that **Settings → Network** reports your real client IP and `https`. If the proxy runs on another host, add only that proxy's IP under **Trusted reverse proxies**.

---

## Updates and Backups

### Updating

Back up first. **Never delete your data directory**, and never open an upgraded database directly with an older binary.

| Method | Procedure |
| --- | --- |
| Docker Compose (public image) | Run `docker compose pull && docker compose up -d` in your Compose folder |
| Docker Run (public image) | Run `docker pull ghcr.io/mmyysnd/cinesail:latest`, then `docker stop cinesail && docker rm cinesail`, and recreate with the same mounts |
| Locally built image | Rebuild from the new source tree with the updated `VERSION`; run `docker compose up -d --pull never` or recreate your Docker Run container |
| Linux installer | Run the update command below (add `--from-source` if compiling locally; uninstall via `sudo bash cinesail-install.sh --uninstall`) |

```bash
curl -fsSLo cinesail-install.sh https://raw.githubusercontent.com/mmyysnd/CineSail/main/deploy/install.sh && sudo bash cinesail-install.sh --update
```

If you pinned a version tag, update the tag before pulling. Whenever a release changes the database schema, CineSail automatically saves a `pre-migrate` backup first. To roll back, stop the service, restore that backup using the steps below, and start the older version.

### Backup and Restore

- **Full backup (recommended)**: Stop the container or service, copy the entire data directory (including hidden files) to a separate disk, then restart. `cinesail.db` stores accounts, favorites, and progress; keep `plugins/` and `metadata/` as well (`cache/` can be omitted). Back up `docker-compose.yml` and `.env` separately—or `/etc/cinesail/` paired with the data directory for systemd installs, preserving ownership and permissions. Original media files are not part of this backup.
- **Online database backups**: Automatic backups under `backups/` contain **only the database**; copy them off-disk regularly. You can also trigger one live in **Settings → Backup & maintenance** or from the CLI:
  - Docker: `docker exec cinesail cinesail backup`
  - Installer: `sudo -u cinesail cinesail backup --data /var/lib/cinesail`
- **Migrating to a fresh machine**: Restore the database using the commands below, then copy `plugins/` and `metadata/` while stopped with access for the `cinesail` user. Do **not** overwrite the new installation's `/etc/cinesail/managed-data` or `.cinesail-install-id`.

Stop the service before restoring, and replace `YOUR-BACKUP.db` with the actual filename (the replaced file is kept as `cinesail.db.replaced-…`):

**Docker (including Compose)** (pass the same `--user` flag if your main container uses one):

```bash
docker stop cinesail && \
docker run --rm --volumes-from cinesail "$(docker inspect --format '{{.Image}}' cinesail)" restore /data/backups/YOUR-BACKUP.db && \
docker start cinesail
```

**Linux installer** (adjust paths if you customized the data directory):

```bash
sudo systemctl stop cinesail && \
sudo -u cinesail cinesail restore /var/lib/cinesail/backups/YOUR-BACKUP.db --data /var/lib/cinesail && \
sudo systemctl start cinesail
```

---

## Plugins

CineSail ships with **no preinstalled plugins**. Upload, configure, and enable trusted plugins in `/console` whenever you want to extend the core experience:

- **Metadata & Artwork**: filename analysis overrides, online metadata scraping, and posters/backdrops (configurable and orderable per movie/series library)
- **Playback & Subtitles**: custom `.strm` link resolvers, online subtitle search and download, and custom player UI controls
- **Automation**: plugin-managed scheduled background tasks

Server-side plugin code runs inside a constrained sandbox limited to hosts declared in its manifest. See the [Plugin Development Specification](docs/plugin-spec.md) to build your own.

---

## FAQ

<details>
<summary><strong>Forgot the administrator password?</strong></summary>

Reset it while the service is running; enter the new password twice and all existing sessions are revoked immediately (substitute your username and data path):

```bash
# Docker
docker exec -it cinesail cinesail reset-password admin

# Linux installer
sudo -u cinesail cinesail reset-password admin --data /var/lib/cinesail
```

</details>

<details>
<summary><strong>How do I enable hardware transcoding (Intel / AMD / NVIDIA)?</strong></summary>

- **Intel / AMD iGPU (VAAPI / Quick Sync)**: Map `/dev/dri` into the container. Non-root container users also need the host's numeric `render` group ID.
- **NVIDIA (NVENC)**: Install the host NVIDIA driver and NVIDIA Container Toolkit, then pass `--gpus all` (or `gpus: all` in Compose 2.30+).

Both configurations are included as commented examples in [deploy/docker-compose.yml](deploy/docker-compose.yml). Check hardware detection under **Playback → Transcoding** in `/console`; CineSail falls back to software encoding automatically if no hardware is available.

</details>

<details>
<summary><strong>Nothing appeared after scanning?</strong></summary>

Verify the library kind, directory path (Docker requires container paths), read/traverse permissions, and that media files are non-empty. Series episodes need markers such as `S01E01`, and folders containing `.nomedia` or `.ignore` are skipped. Run a manual scan on the library in `/console` and review its messages.

</details>

<details>
<summary><strong>Remote <code>.strm</code> video won't play?</strong></summary>

Ensure the `.strm` URL has not expired and serves a playable media stream rather than a web page. For direct browser playback, the origin must allow browser access and HTTPS pages cannot load HTTP sources blocked by mixed-content rules. To relay streams through CineSail, enable the user's **Proxy remote media** permission and confirm the server can reach the source.

</details>

<details>
<summary><strong>New files aren't appearing automatically, or Linux reports exhausted file watches?</strong></summary>

NFS, SMB, and cloud mounts rarely emit filesystem change events—enable **daily scheduled scans** on those libraries. If Linux reports an exhausted watch limit, check `sysctl fs.inotify.max_user_watches` on the host; raise it only if it is currently below `524288` (never lower a higher existing limit):

```bash
echo 'fs.inotify.max_user_watches=524288' | sudo tee /etc/sysctl.d/99-cinesail.conf
sudo sysctl -p /etc/sysctl.d/99-cinesail.conf
```

</details>

<details>
<summary><strong>Port already in use, or unreachable from other devices?</strong></summary>

Change the host port (via `CINESAIL_PORT` in `.env`, the left side of `-p` in Docker Run, or `--port` in the installer) and connect using the new port. Allow traffic only from the networks or IPs that need access rather than disabling your firewall.

</details>

---

<div align="center">

[Changelog](CHANGELOG.md) · [Plugin Specification](docs/plugin-spec.md) · [Docker Image](https://github.com/mmyysnd/CineSail/pkgs/container/cinesail) · [MIT License](LICENSE)

<sub>CineSail is released under the MIT License. Third-party software bundled in the image, including FFmpeg, remains subject to its respective licenses.</sub>

</div>
