# CineSail · 影帆

**English** · [简体中文](README.md)

Turn your movies, shows and home videos into a read-only library you can watch in any browser. Pick up where you left off on a phone, tablet or computer. Your files and watch history stay on your server.

![The dark home page with a featured film, a play button and recently added posters](docs/images/home.jpg)

| Player | Admin console (light theme) |
| --- | --- |
| ![A local film playing directly with Chinese subtitles and playback settings](docs/images/player.jpg) | ![The console shows library totals, playback sessions and maintenance tasks](docs/images/console.jpg) |

The screenshots show films and posters generated with the project's own tools. Your site displays your collection; CineSail does not include any films or streaming sources.

## Highlights

- Read existing posters, NFO files and subtitles without renaming, moving or deleting your media. Online metadata lookup is optional.
- Play the original file when the browser supports it; remux, convert audio or transcode video only when necessary.
- Group alternate versions of a film, organize a series by season and episode, or give family videos a category of their own.
- Sign in to sync progress, favorites and watch history across devices. Guest viewing is a separate choice for the administrator.
- Switch between English and Chinese, or between light and dark themes. No client app is required.
- One executable serves the web interface and uses SQLite. The console manages accounts, scans, playback permissions and automatic backups.

## Quick start

Supported targets: **Linux x86-64 (amd64) and ARM64**. Docker is recommended; a systemd installer is available for hosts without Docker. **Choose one method**, not both.

**Keep setup private:** the first person to complete the wizard becomes the administrator. Start on a trusted LAN. Do not open a public port, forward a router port or enable a public reverse proxy until you have created your account. On a public server, bind Docker to `127.0.0.1:7245:7245` and use an SSH tunnel for setup; for the installer, restrict access using the cloud firewall first. Once completed, setup closes permanently.

### Docker (recommended)

[View the public image, version tags and supported architectures on GitHub Packages](https://github.com/mmyysnd/CineSail/pkgs/container/cinesail).

You need Docker Engine running Linux containers. The Compose option also needs Docker Compose v2. Both methods below pull the stable image, `ghcr.io/mmyysnd/cinesail:latest`, without cloning or building the source. To stay on [v0.1.0](https://github.com/mmyysnd/CineSail/releases/tag/v0.1.0), use `ghcr.io/mmyysnd/cinesail:0.1.0` instead.

#### Option A: Docker run

Replace `/path/to/media` with the absolute path of an **existing** media folder on the server. Run in the same shell:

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
| `/opt/cinesail/data:/data` | The left-hand side stores accounts, settings, the library index and progress. **Keep it when updating.** Do not put it inside your media directory. |
| `target=/media,readonly` | Media is mounted read-only. Enter the **container path**, such as `/media/Movies`, in the wizard, not the host path. Local targets in `.strm` files follow the same rule. Add more mounts with distinct destinations such as `/media/movies` and `/media/series` if needed. |
| `-p 7245:7245` | To use port 8080, change just the left side to `8080:7245`. This form listens on all interfaces; use `127.0.0.1:7245:7245` for a local proxy or an SSH tunnel. |
| `TZ=Asia/Shanghai` | Set your time zone so scheduled scans and backups run when expected. |

Exported variables apply only in the current shell. If you recreate the container from a new shell, set the media path again, or use Compose below to keep those settings. The container runs as root by default for access to the mounts. To run as a different user, insert `--user 1000:1000` before the image name (use your UID:GID). Create the data directory first and give that user write access to data, read access to media and permission to traverse parent directories.

#### Option B: Docker Compose

Download [docker-compose.yml](https://raw.githubusercontent.com/mmyysnd/CineSail/v0.1.0/deploy/docker-compose.yml) into a dedicated folder. Create `.env` beside it with the contents below, replacing the path on the first line with your media directory:

```dotenv
CINESAIL_MEDIA='/path/to/media'
CINESAIL_DATA_DIR=/opt/cinesail/data
```

For local-only access, add `CINESAIL_BIND=127.0.0.1` to `.env`. To change the port, add `CINESAIL_PORT=8080`; to pin the version, add `CINESAIL_IMAGE=ghcr.io/mmyysnd/cinesail:0.1.0`. In **the folder with the Compose file**, run:

```bash
docker compose up -d
```

For either Docker method, `docker exec cinesail cinesail health` checks the service. Open `http://SERVER-IP:7245`, replacing `SERVER-IP` with your server's address, and complete the setup wizard. On the server itself, use `http://localhost:7245`.

### Without Docker: install a Linux service

You need Linux, systemd and administrator access. Debian 13 and Ubuntu 24.04 are suitable hosts; Go and Node.js are not required. In a folder where you want to keep the installer, run:

```bash
curl -fsSLo cinesail-install.sh https://raw.githubusercontent.com/mmyysnd/CineSail/main/deploy/install.sh && sudo bash cinesail-install.sh
```

You can also download and read the script before running it with `sudo`. It downloads the latest stable package for your architecture, verifies its SHA-256 checksum, creates the `cinesail` user and registers a service that starts on boot. The installer prints the site address. The `cinesail` user must be able to read the media and traverse its directories; it does not need write access to your films.

| Installer option | Purpose |
| --- | --- |
| `--port 8080`, `--data /srv/cinesail-data` | Set a custom port or a dedicated empty data directory on first install. Defaults: `7245` and `/var/lib/cinesail`. Place custom data under a root-managed directory such as `/srv`, not a home, temporary or media directory. |
| `--version VERSION`, `--from-source` | Choose an existing release, or build the selected release from source on this host instead of using a prebuilt binary. |
| `--no-ffmpeg` | Skip FFmpeg installation and use an existing copy. Without FFmpeg, only direct playback is available. |
| `--update`, `--uninstall` | An update keeps your settings and data; uninstall also retains data by default. **Only add `--purge` if you really want to remove CineSail data.** |

Deployment settings live in `/etc/cinesail/cinesail.env`. Check status with `systemctl status cinesail` and follow the logs with `journalctl -u cinesail -f`.

### Optional: build from source

If you prefer to compile instead of using a prebuilt binary, download the installer above and run `sudo bash cinesail-install.sh --version 0.1.0 --from-source`. It builds the selected tag and installs it as a service. To build your own Docker image instead, run the following from the root of the [v0.1.0 source tree](https://github.com/mmyysnd/CineSail/tree/v0.1.0):

```bash
docker build --build-arg VERSION=0.1.0 -t cinesail:local .
```

For Docker run, replace the image name with `cinesail:local`. For Compose, add `CINESAIL_IMAGE=cinesail:local` to `.env`, then run `docker compose up -d --pull never`.

## Start watching

1. Open the site, choose a language and appearance, and create your administrator account. There are no preset credentials.
2. Add your first category or skip it for now. Choose one kind per category (movies, series or videos). For the example below, add `/media/Movies`, `/media/Series` and `/media/Videos` separately. A systemd installation uses the actual absolute paths on the host instead.
3. Choose whether guests can watch, then finish the wizard. After the scan, pick a poster on the home page and press Play. To add more categories, enter `/console` in the address bar and sign in as administrator; there is no admin link on the public site.

### Media filenames

Give each film a `Title (Year)` folder. Keep alternate versions together and add a version label after the title, for example `Harbour Lights (2025) - 4K.mkv`. Give each series its own folder and include the season and episode in each filename: `S01E01` means season 1, episode 1. External subtitles use the video's base name, optionally followed by a language tag such as `.zh`:

```text
Movies/Harbour Lights (2025)/Harbour Lights (2025).mp4
Movies/Harbour Lights (2025)/Harbour Lights (2025).zh.srt
Series/Northbound (2024)/Season 01/Northbound S01E01.mkv
Videos/Family/First swim.mp4
```

Place `poster.jpg` and `movie.nfo` beside a film if you have them. For a remote source, use a UTF-8 plain-text `.strm` file named like the film, for example `Harbour Lights (2025).strm`. It can contain a single line such as `https://media.example.com/harbour.mp4` (replace it with a direct video URL you are authorized to use, not a web page) or an absolute path to a local video. CineSail only reads these files.

## Update

Make a backup first. **Keep the data directory.** Do not open an upgraded database directly with an old version of the program.

| Installation | Procedure |
| --- | --- |
| Compose, public image | In the Compose directory, run `docker compose pull && docker compose up -d`. |
| Docker run, public image | Run `docker pull ghcr.io/mmyysnd/cinesail:latest`, then `docker stop cinesail && docker rm cinesail`. Repeat your original `docker run` command with the same data and media mounts. |
| Locally built image | Rebuild from the new source tree as above, setting `VERSION` to the new release number. With Compose, run `docker compose up -d --pull never`; with Docker run, replace the container as above, still using `cinesail:local`. |
| Installer | Use the command below to update to the latest stable release. Add `--from-source` if you want to compile on the server. To uninstall instead, use `sudo bash cinesail-install.sh --uninstall`. |

If you pinned an image version, change its tag to the version you want before pulling and recreating the container.

```bash
curl -fsSLo cinesail-install.sh https://raw.githubusercontent.com/mmyysnd/CineSail/main/deploy/install.sh && sudo bash cinesail-install.sh --update
```

When a release changes the database schema, CineSail first creates a backup with `pre-migrate` in its name. To roll back, stop the service, follow [Backup and restore](#backup-and-restore) to restore the pre-upgrade database, then start the old version.

## Backup and restore

**Recommended full backup:** stop the container or service, copy the entire data directory (including hidden files) to a different disk, then restart. `cinesail.db` holds accounts, favorites and progress. Include `plugins/` and `metadata/`; you can omit `cache/`. Keep your Compose file and `.env` separately. With the installer, back up all of `/etc/cinesail/` together with the data directory, preserving ownership and permissions. This does not back up the original media files.

If migrating your library to a **fresh installation** on another machine, use the commands below to restore the old database and copy `plugins/` and `metadata/` while the service is stopped, with access for the `cinesail` user. Do not overwrite the new installation's `/etc/cinesail/managed-data` or `.cinesail-install-id` in the data directory; this pair identifies the data the installer is allowed to manage.

Automatic backups contain **only the database** and live under `backups/` in the data directory. Copy them off that disk regularly. The console can back up the live database in **Settings → Backup & maintenance**. From the terminal, use `docker exec cinesail cinesail backup` or, for the installer, `sudo -u cinesail cinesail backup --data /var/lib/cinesail`.

To restore a database, identify the desired backup first and replace `YOUR-BACKUP.db` below with its actual filename. If you customized the data directory, adjust the systemd paths too. The service must be stopped. The replaced database is kept as `cinesail.db.replaced-…`.

**Docker (including Compose):** run a temporary maintenance container with the **same image and mounts**. If the original container used `--user`, add the same `--user` to `docker run` here.

```bash
docker stop cinesail && \
docker run --rm --volumes-from cinesail "$(docker inspect --format '{{.Image}}' cinesail)" restore /data/backups/YOUR-BACKUP.db && \
docker start cinesail
```

**Installer:**

```bash
sudo systemctl stop cinesail && \
sudo -u cinesail cinesail restore /var/lib/cinesail/backups/YOUR-BACKUP.db --data /var/lib/cinesail && \
sudo systemctl start cinesail
```

## HTTPS and domains

An IP address and port are enough on a trusted LAN. Use HTTPS before sharing the site over the internet. Point your domain to the server, expose the proxy's ports 80/443, and restrict port 7245 to the local host or proxy. This `Caddyfile` assumes Caddy and CineSail are on the same host. Replace `video.example.com` with your own domain:

```caddyfile
video.example.com {
    reverse_proxy 127.0.0.1:7245 {
        flush_interval -1
    }
}
```

Caddy obtains a certificate and forwards the client IP and protocol. For Nginx, use the [example configuration](deploy/nginx.conf.example) and replace the domain and certificate paths with your own. The example assumes Nginx receives requests directly from clients and disables buffering for video streams.

Serve from the root of a domain, not a subpath such as `/cinesail/`. Verify that **Settings → Network** shows the actual client IP and `https`. If the proxy runs elsewhere, trust only its actual address.

## FAQ

- **Forgot the administrator password?** Use `docker exec -it cinesail cinesail reset-password admin` or `sudo -u cinesail cinesail reset-password admin --data /var/lib/cinesail`. Substitute your actual username and data directory. Enter the new password twice; previous sessions are revoked.
- **How do I enable hardware transcoding?** Map `/dev/dri` into the container for an Intel/AMD iGPU. A non-root container user also needs the host's numeric `render` group ID. NVIDIA requires the host driver, NVIDIA Container Toolkit and `--gpus all` (or `gpus: all` with Compose 2.30 or newer). The [Compose example](deploy/docker-compose.yml) includes both device configurations. Check detection in **Playback → Transcoding**. Software encoding is used if no hardware is available.
- **Nothing appeared after scanning?** Check the category kind, directory, read permissions and that the files aren't empty. Use episode markers such as `S01E01`. Directories with `.nomedia` are skipped. Run a scan from the category in the console and read its messages.
- **Remote video won't play?** Make sure the `.strm` URL still works and returns media. With a direct connection, the origin must allow the browser to access it; HTTPS pages cannot rely on an HTTP source that the browser blocks. For server-side forwarding, check the user's remote-media proxy permission and verify that the server can reach the source.
- **New files not showing up?** For NFS, SMB or cloud mounts, enable the category's daily scan. If Linux reports an exhausted file-watch limit, run `sysctl fs.inotify.max_user_watches` on the host. If the value is below `524288` and you need more watches, set `fs.inotify.max_user_watches=524288` in `/etc/sysctl.d/99-cinesail.conf`, then run `sudo sysctl -p /etc/sysctl.d/99-cinesail.conf`. Do not lower an existing higher limit.
- **Port in use or inaccessible from another device?** Change the host port as shown above (installer: `--port`), then use that port in the browser. Allow connections only from the network or addresses that need access; do not disable the whole firewall to troubleshoot.

## Plugins

CineSail does not preinstall plugins. Trusted plugins can supply metadata, artwork, subtitles, source resolvers and player controls. Upload, configure and enable them in the console as needed. See the [plugin specification](docs/plugin-spec.md).

## Documentation and license

[Quick start](#quick-start) · [Media filenames](#media-filenames) · [Backup and restore](#backup-and-restore) · [Changelog](CHANGELOG.md)

CineSail is licensed under the [MIT License](LICENSE). Third-party software in the image, including FFmpeg, is covered by its own licenses.
