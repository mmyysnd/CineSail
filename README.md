# CineSail · 影帆

[English](README.en.md) · **简体中文**

把家里的电影、剧集和视频放进一个只读片库，在手机、平板或电脑的浏览器里接着看。影片和观看记录都留在你自己的服务器上。

![深色首页：影片大图、播放入口与最近添加的海报](docs/images/home.jpg)

| 播放器 | 管理后台（浅色） |
| --- | --- |
| ![本地影片直接播放，带中文字幕和播放设置](docs/images/player.jpg) | ![概览里的片库统计、播放会话与维护任务](docs/images/console.jpg) |

截图中的影片与海报由项目工具生成。部署后展示的是你自己的收藏，影帆不附带影片或片源。

## 特点

- 直接读取已有的海报、NFO 和字幕；不会改名、移动或删除影片，也不强制联网找资料。
- 能原画播放就不转码；遇到浏览器不支持的格式，再按需换封装、转音频或转视频。
- 同一部电影的多个版本放在一起，剧集按季和集整理，家庭视频也可以单独建分类。
- 登录后可在不同设备续播、收藏和查观看历史；管理员可以单独开放访客观看。
- 中英文、深浅主题随时切换，不需要给观看设备安装客户端。
- 一个程序内含网页和 SQLite 数据库支持；后台可管理账户、扫描、播放权限与自动备份。

## 快速部署

支持 **Linux x86-64（amd64）和 ARM64**。推荐 Docker；如不用 Docker，可选择下方的 systemd 安装方式。**只选一种方式**，不需要同时启动两个服务。

**先保护初始化入口：**第一个完成向导的人就是管理员。请先在可信局域网部署，不要打开公网端口、路由器端口转发或公开反向代理，直到你创建好管理员账户。在公网服务器上，Docker 端口请绑定为 `127.0.0.1:7245:7245`，通过 SSH 隧道进入向导；用安装脚本时，先用云防火墙限制来源。初始化一旦完成就永久关闭。

### Docker（推荐）

[在 GitHub Packages 查看公开镜像、版本标签与支持的架构](https://github.com/mmyysnd/CineSail/pkgs/container/cinesail)。

需要可运行 Linux 容器的 Docker Engine，Compose 方式还需要 Docker Compose v2。以下两种方式默认从 `ghcr.io/mmyysnd/cinesail:latest` 下载稳定版，不需要克隆源码或自行编译。如果想固定使用 [v0.1.0](https://github.com/mmyysnd/CineSail/releases/tag/v0.1.0)，请使用镜像 `ghcr.io/mmyysnd/cinesail:0.1.0`。

#### 方式一：直接运行

先把 `/path/to/media` 替换为**服务器上已经存在**的影片文件夹的绝对路径。在同一终端运行：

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

| 参数 | 怎么选 |
| --- | --- |
| `/opt/cinesail/data:/data` | 左边是保存账户、设置、片库和进度的地方。**更新时务必保留**，不要放进影片文件夹。 |
| `target=/media,readonly` | 影片只读。向导中要填**容器内**的路径，如 `/media/Movies`，不是服务器路径；`.strm` 的本地目标也一样。多个目录可增加挂载，分别用 `/media/movies`、`/media/series` 等不同目标。 |
| `-p 7245:7245` | 要用 8080，只改左边为 `8080:7245`。此写法会监听所有网卡；只供本机代理或 SSH 隧道访问时用 `127.0.0.1:7245:7245`。 |
| `TZ=Asia/Shanghai` | 按服务器所在地设置时区，让定时扫描与备份在预期时间运行。 |

`export` 的变量只在当前终端有效。以后新开终端重建容器时，请重新指定媒体目录，或使用下面的 Compose 保存这些设置。容器默认用 root 以方便访问挂载目录。也可以在镜像名之前加 `--user 1000:1000`（换成你的 UID:GID）；请先创建数据目录，确保该用户能写数据、读影片，并能进入影片所在的各级目录。

#### 方式二：Docker Compose

把 [docker-compose.yml](https://raw.githubusercontent.com/mmyysnd/CineSail/v0.1.0/deploy/docker-compose.yml) 下载到一个专用文件夹。在同一文件夹新建 `.env`，内容如下，将第一行替换为实际媒体目录：

```dotenv
CINESAIL_MEDIA='/path/to/media'
CINESAIL_DATA_DIR=/opt/cinesail/data
```

若只供本机访问，可在 `.env` 再加 `CINESAIL_BIND=127.0.0.1`；换端口加 `CINESAIL_PORT=8080`；固定版本加 `CINESAIL_IMAGE=ghcr.io/mmyysnd/cinesail:0.1.0`。到 **Compose 文件所在目录**运行：

```bash
docker compose up -d
```

两种 Docker 方式启动后，都可运行 `docker exec cinesail cinesail health` 检查服务。打开 `http://服务器IP:7245`（换成实际地址；在服务器本机可用 `http://localhost:7245`），完成初始化向导。

### 不使用 Docker：安装为 Linux 服务

需要 Linux、systemd 和管理员权限；适合 Debian 13、Ubuntu 24.04 等服务器，无需 Go 或 Node.js。在准备保留安装脚本的文件夹运行：

```bash
curl -fsSLo cinesail-install.sh https://raw.githubusercontent.com/mmyysnd/CineSail/main/deploy/install.sh && sudo bash cinesail-install.sh
```

也可以先下载并阅读脚本再用 `sudo` 运行。安装器按机器架构下载最新稳定版程序，核对 SHA-256 校验值，然后创建 `cinesail` 用户并注册开机启动的服务。完成时会打印访问地址。影片目录须让 `cinesail` 用户可读、可进入，不需要写权限。

| 安装参数 | 用途 |
| --- | --- |
| `--port 8080`、`--data /srv/cinesail-data` | 首次安装时更改端口或指定专用的空数据目录；默认是 `7245` 和 `/var/lib/cinesail`。自定义目录请放在 `/srv` 等由 root 管理的位置，不要用主目录、临时目录或片库。 |
| `--version 版本号`、`--from-source` | 指定已发布的版本；或下载所选版本源码，在本机编译而非使用成品。 |
| `--no-ffmpeg` | 不安装 FFmpeg，使用已有的；没有 FFmpeg 时只能直接播放。 |
| `--update`、`--uninstall` | 更新保留配置和数据；卸载也默认保留数据。**只有确定不再需要影帆数据时才加 `--purge`。** |

部署配置在 `/etc/cinesail/cinesail.env`；服务状态看 `systemctl status cinesail`，日志看 `journalctl -u cinesail -f`。

### 可选：从源码构建

不想使用预编译程序时，可下载上述安装脚本，运行 `sudo bash cinesail-install.sh --version 0.1.0 --from-source`，由安装器编译指定标签并安装为服务。若要自行构建 Docker 镜像，请进入 [v0.1.0 源码](https://github.com/mmyysnd/CineSail/tree/v0.1.0)的项目根目录运行：

```bash
docker build --build-arg VERSION=0.1.0 -t cinesail:local .
```

直接运行时将镜像名替换为 `cinesail:local`；使用 Compose 时在 `.env` 添加 `CINESAIL_IMAGE=cinesail:local`，然后运行 `docker compose up -d --pull never`。

## 开始使用

1. 打开站点，选择语言与外观，创建管理员并保存好密码；没有预设账户。
2. 选择首个媒体分类，或先跳过。每个分类选择一种形态（电影、剧集、普通视频），可按下面的例子分别添加 `/media/Movies`、`/media/Series`、`/media/Videos`。安装脚本用户则填写服务器上的真实绝对路径。
3. 决定是否允许访客观看，完成向导。扫描完成后，在首页点海报，再点播放。要再加分类，在地址栏输入 `/console` 并用管理员登录；前台没有后台入口。

### 媒体文件命名

电影推荐按「片名 (年份)」建文件夹。多个版本放在同一文件夹，用相同片名加版本标注，例如 `Harbour Lights (2025) - 4K.mkv`。剧集每部剧用一个文件夹，文件名中的 `S01E01` 表示第 1 季第 1 集。外挂字幕沿用视频文件名，可在扩展名前加 `.zh` 这样的语言标记：

```text
Movies/Harbour Lights (2025)/Harbour Lights (2025).mp4
Movies/Harbour Lights (2025)/Harbour Lights (2025).zh.srt
Series/Northbound (2024)/Season 01/Northbound S01E01.mkv
Videos/Family/First swim.mp4
```

影片旁可放 `poster.jpg` 和 `movie.nfo`。远端片源可建同名 UTF-8 纯文本 `.strm`，例如 `Harbour Lights (2025).strm`，里面单独一行写 `https://media.example.com/harbour.mp4`（换成你有权观看且可播放的直链，不是网页地址）；也可写影片的本地绝对路径。影帆只读取这些文件。

## 更新

建议先做一次备份。**不要删除数据目录**，也不要拿旧程序直接打开已经升级的数据库。

| 安装方式 | 操作 |
| --- | --- |
| Compose，公开镜像 | 在 Compose 文件夹运行 `docker compose pull && docker compose up -d`。 |
| 直接运行，公开镜像 | `docker pull ghcr.io/mmyysnd/cinesail:latest`，再 `docker stop cinesail && docker rm cinesail`，重跑原先的 `docker run`，沿用相同数据和媒体挂载。 |
| 自己构建的镜像 | 从新版源码按上例重新构建，`VERSION` 改成新版本号。Compose 用户运行 `docker compose up -d --pull never`；直接运行用户按上一行更换容器，继续用 `cinesail:local`。 |
| 安装脚本 | 用下面的命令更新到最新稳定版。如需在服务器上编译，更新时也加 `--from-source`。卸载用 `sudo bash cinesail-install.sh --uninstall`。 |

如果固定了镜像版本，先把镜像标签改成目标版本，再拉取并重建容器。

```bash
curl -fsSLo cinesail-install.sh https://raw.githubusercontent.com/mmyysnd/CineSail/main/deploy/install.sh && sudo bash cinesail-install.sh --update
```

若新版本需要改变数据库结构，启动前会自动生成名称含 `pre-migrate` 的备份。回退前先停服，按[备份与恢复](#备份与恢复)中的步骤恢复升级前的数据库，再用旧版本启动。

## 备份与恢复

**最稳妥的完整备份：**停止容器或服务，把整个数据目录（含隐藏文件）复制到另一块磁盘，再启动。`cinesail.db` 保存账户、收藏与进度；还要保留 `plugins/` 和 `metadata/`，`cache/` 可以不拷。另存 Compose 文件及 `.env`；安装脚本用户请把整个 `/etc/cinesail/` 和数据目录成对保存，保留属主和权限。影片原件不在这份备份里。

若在全新机器上**重新安装**后迁入旧片库，用下面的命令恢复旧数据库，再在停服时复制 `plugins/` 和 `metadata/`，保证 `cinesail` 用户有权访问。不要用旧副本覆盖新安装的 `/etc/cinesail/managed-data` 或数据目录里的 `.cinesail-install-id`，安装脚本靠它们识别属于这个站点的数据。

自动备份**只含数据库**，在数据目录的 `backups/` 下；同一块盘坏掉会一起丢，请定期异盘保存。后台「设置 → 备份与维护」可以在线备份，终端也可以：Docker 用 `docker exec cinesail cinesail backup`，安装脚本方式用 `sudo -u cinesail cinesail backup --data /var/lib/cinesail`。

要恢复数据库，请先确认要用的备份，将下面的 `YOUR-BACKUP.db` 换成实际文件名。若曾更改数据目录，安装脚本命令中的路径也要替换。恢复期间不能运行服务；影帆会把被替换的数据库保留为 `cinesail.db.replaced-…`。

**Docker（包括 Compose）：**短暂启动一个使用**同一镜像和挂载**的维护容器；原容器使用了 `--user` 时，给 `docker run` 加上同一个 `--user`。

```bash
docker stop cinesail && \
docker run --rm --volumes-from cinesail "$(docker inspect --format '{{.Image}}' cinesail)" restore /data/backups/YOUR-BACKUP.db && \
docker start cinesail
```

**安装脚本：**

```bash
sudo systemctl stop cinesail && \
sudo -u cinesail cinesail restore /var/lib/cinesail/backups/YOUR-BACKUP.db --data /var/lib/cinesail && \
sudo systemctl start cinesail
```

## 使用 HTTPS 与域名

可信内网用 IP 加端口即可。公开给别人前，建议通过 HTTPS。让域名指向服务器，只公开代理的 80/443 端口，让 7245 仅本机或代理可达。以下是 Caddy 与影帆在同一台主机上的 `Caddyfile`，把 `video.example.com` 换成你的域名：

```caddyfile
video.example.com {
    reverse_proxy 127.0.0.1:7245 {
        flush_interval -1
    }
}
```

Caddy 会申请证书并传递访问者的 IP 和协议。若使用 Nginx，请用 [Nginx 配置示例](deploy/nginx.conf.example)，将域名和证书路径换成自己的。示例假设代理直接接收用户请求，并关闭了视频流的缓冲。

只支持域名根路径，不支持 `/cinesail/`。在后台「设置 → 网络」确认看到实际客户端 IP 和 `https`；如代理不在本机，只添加实际代理的地址为受信任代理。

## 常见问题

- **忘记管理员密码？** Docker 用 `docker exec -it cinesail cinesail reset-password admin`，安装脚本用 `sudo -u cinesail cinesail reset-password admin --data /var/lib/cinesail`。把 `admin` 和数据目录换成你实际使用的值；按提示输入两遍新密码，旧登录会失效。
- **怎样启用硬件转码？** 用 Intel/AMD 核显时，将 `/dev/dri` 映射到容器；非 root 容器用户还要加入宿主机 `render` 组对应的组号。NVIDIA 需要宿主机驱动、NVIDIA Container Toolkit 和 `--gpus all`（Compose 2.30 及以上可用 `gpus: all`）。[Compose 示例](deploy/docker-compose.yml)中有这两种设备的配置。到后台「播放设置 → 转码」看检测结果；没有可用硬件时回退到软件。
- **扫描后没有影片？** 确认所填的是正确目录和分类形态、进程有读权限、文件不为空。剧集用 `S01E01` 这样的集号；有 `.nomedia` 的目录会被跳过。到后台的媒体分类里立即扫描，查看提示。
- **远端视频播放不了？** 确认 `.strm` 的地址没有过期，返回的确是视频。在浏览器直连时，来源须允许浏览器访问；HTTPS 页面不能依赖被浏览器拦截的 HTTP 片源。如需由服务器转发，到用户的播放设置检查「远端媒体代理转发」，并确认服务器本身能访问该片源。
- **文件更新没有及时出现？** 对 NFS、SMB 或网盘挂载，在分类里打开每天定时扫描。若 Linux 提示文件监听数量不足，在宿主机运行 `sysctl fs.inotify.max_user_watches` 查看上限。若当前值低于 `524288` 且确需调高，可在 `/etc/sysctl.d/99-cinesail.conf` 写入 `fs.inotify.max_user_watches=524288`，再运行 `sudo sysctl -p /etc/sysctl.d/99-cinesail.conf`；不要调低已有上限。
- **端口被占或其他设备打不开？** 修改上面的宿主机端口（安装脚本见 `--port`），用新端口访问。确认只在可信网络或所需 IP 范围放行该端口；不要为排错关闭整个防火墙。

## 插件

影帆不预装插件。可信插件可以补充元数据、海报、字幕、解析片源或扩展播放器；需要时在后台自行上传、配置并启用。见[插件开发规范与接口协议](docs/plugin-spec.md)。

## 文档与许可证

[快速部署](#快速部署) · [媒体文件命名](#媒体文件命名) · [备份与恢复](#备份与恢复) · [更新记录](CHANGELOG.md)

CineSail 使用 [MIT 许可证](LICENSE)。随镜像提供的 FFmpeg 等第三方软件遵循各自的许可证。
