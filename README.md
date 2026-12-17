<div align="center">

<a href="https://github.com/mmyysnd/CineSail">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/logo-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/images/logo-light.svg">
    <img alt="CineSail · 影帆" src="docs/images/logo-light.svg" width="96" height="96">
  </picture>
</a>

<h1>CineSail · 影帆</h1>

<p><strong>轻量、克制、播放体验优先的自托管在线视频网站</strong></p>

<p>单个 Go 程序内嵌网页界面与 SQLite，以只读方式整理服务器上的电影、剧集与家庭视频。<br>打开手机、平板或电脑的浏览器即可观看，影片与观看记录始终留在你自己的服务器上。</p>

<p>
  <a href="https://github.com/mmyysnd/CineSail/releases"><img src="https://img.shields.io/github/v/release/mmyysnd/CineSail?style=flat-square&color=d4a259&labelColor=18181b" alt="Release"></a>
  <a href="https://github.com/mmyysnd/CineSail/pkgs/container/cinesail"><img src="https://img.shields.io/badge/ghcr.io-amd64%20%7C%20arm64-3b82f6?style=flat-square&logo=docker&logoColor=white&labelColor=18181b" alt="Docker Image"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/mmyysnd/CineSail?style=flat-square&color=52525b&labelColor=18181b" alt="License"></a>
</p>

<p>
  <strong>简体中文</strong> · <a href="README.en.md">English</a>
  &nbsp;&nbsp;|&nbsp;&nbsp;
  <a href="#快速部署">快速部署</a> ·
  <a href="#开始使用">开始使用</a> ·
  <a href="#https-与反向代理">HTTPS</a> ·
  <a href="#更新与备份">更新与备份</a> ·
  <a href="#插件扩展">插件</a> ·
  <a href="#常见问题">常见问题</a>
</p>

</div>

---

## 核心特性

<table>
  <tr>
    <td width="50%" valign="top">
      <strong>只读片库 · 本地优先</strong><br>
      直接读取媒体目录中已有的海报、NFO 与外挂字幕，从不重命名、移动或删除你的影片，也不强制联网刮削。
    </td>
    <td width="50%" valign="top">
      <strong>原画优先 · 按需转码</strong><br>
      浏览器能播就直接输出原画；仅在格式受限且账户允许时，依次降级为重新封装、仅音频转码或视频转码（支持硬件加速）。
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>多形态片库 · 清晰归档</strong><br>
      支持电影（多版本聚合）、剧集（按季与分集整理）与普通视频三类形态，同时支持 <code>.strm</code> 本地及远端直链片源。
    </td>
    <td width="50%" valign="top">
      <strong>多用户同步 · 权限隔离</strong><br>
      登录后跨设备同步续播进度、收藏与观看历史；可按用户细粒度控制可见分类与播放权限，访客观看独立开关。
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <strong>浏览器即客户端</strong><br>
      自适应桌面、平板与手机，支持简体中文、繁体中文（台湾）和英文，可随时切换语言和深浅外观，无需安装额外应用。
    </td>
    <td width="50%" valign="top">
      <strong>轻量化部署 · 自动维护</strong><br>
      单文件程序内嵌前端与 SQLite，内置自动缓存回收、每日数据库备份与故障保护；高级扩展交给沙箱插件按需加载。
    </td>
  </tr>
</table>

> [!NOTE]
> CineSail 不附带任何影片或片源，也不预装插件。部署后展示的完全是你自己的收藏。

### 播放操作

- 用鼠标单击画面播放或暂停，双击切换全屏。拖动进度条可预览时间，松开后跳转。
- 桌面和平板的播放设置悬浮在进度条上方，控制栏保持可见。打开侧边或底部抽屉时，顶栏和底栏会一起收起，网页字幕会移到抽屉旁边或上方。
- 在播放设置中，按 `Esc` 返回上一级，再按一次关闭菜单。用键盘关闭面板后，焦点回到打开它的按钮。
- 当前时间和总时长分列进度条两端，控制按钮在下方。手机和空间不足的小窗口会收起音量滑块，保留静音按钮。放不下的操作可在“更多操作”中找到。直播只显示直播标签，不能跳转。
- 音量和字幕时间偏移滑块沿用进度条的样式。可以拖动滑块，也可以聚焦后按左右键微调，音量每次调整 1%，字幕每次调整 0.5 秒。
- 在触屏上轻点画面显示或隐藏控制栏，长按临时切换到 2 倍速，松开恢复原速。
- 在支持屏幕方向锁定的手机浏览器上，点全屏会自动转为横屏，手机向左或向右转都能观看。退出全屏或离开播放页后，屏幕方向重新跟随系统设置。
- 点播时，双击画面左侧或右侧、按键盘左右键，或在进度条上用左右键，每次默认快退或快进 10 秒。在“播放设置”中可以把“快进/快退步长”改为 5 秒、10 秒、15 秒、30 秒、1 分钟或 5 分钟。浏览器会记住你的选择。
- 横屏或全屏时可锁定触控。横滑预览进度，左半屏上下滑动调画面亮度，右半屏调音量。直播无法跳转。部分设备需用实体音量键，系统视频全屏使用系统控件。

---

## 快速部署

正式支持 **Linux x86-64（amd64）与 ARM64**。推荐 **Docker Compose**；如服务器未安装 Docker，可使用 **Linux systemd 安装脚本**。以下方式**任选其一**即可，无需重复启动多个服务。

> [!IMPORTANT]
> **先保护初始化入口**：首个完成向导的人将成为管理员，完成后初始化入口会永久关闭。
> 请先在可信局域网内完成配置，不要提前开放公网端口或公开反向代理。若部署在公网服务器，请先将 Docker 端口绑定到 `127.0.0.1:7245:7245` 并通过 SSH 隧道完成初始化；使用安装脚本时请先通过云防火墙限制访问来源。

### 方式一：Docker Compose（推荐）

需要 Docker Engine（Linux 容器）与 Docker Compose v2。公开镜像托管于 [GitHub Packages](https://github.com/mmyysnd/CineSail/pkgs/container/cinesail)，默认拉取最新稳定版 `ghcr.io/mmyysnd/cinesail:latest`（如需锁定 [v0.3.1](https://github.com/mmyysnd/CineSail/releases/tag/v0.3.1)，使用 `ghcr.io/mmyysnd/cinesail:0.3.1`）。

1. 新建专用目录并下载 [docker-compose.yml](https://raw.githubusercontent.com/mmyysnd/CineSail/v0.3.1/deploy/docker-compose.yml)：

```bash
mkdir -p /opt/cinesail && cd /opt/cinesail
curl -fsSLO https://raw.githubusercontent.com/mmyysnd/CineSail/v0.3.1/deploy/docker-compose.yml
```

2. 在同一目录创建 `.env`，将 `/path/to/media` 替换为**服务器上已经存在**的影片目录绝对路径：

```dotenv
CINESAIL_MEDIA='/path/to/media'
CINESAIL_DATA_DIR=/opt/cinesail/data
```

<details>
<summary>常用可选 <code>.env</code> 参数</summary>

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `CINESAIL_BIND` | `0.0.0.0` | 仅限本机代理或 SSH 隧道访问时设为 `127.0.0.1` |
| `CINESAIL_PORT` | `7245` | 宿主机对外访问端口（如 `8080`） |
| `CINESAIL_IMAGE` | `ghcr.io/mmyysnd/cinesail:latest` | 固定版本时设为 `ghcr.io/mmyysnd/cinesail:0.3.1` |
| `TZ` | `Asia/Shanghai` | 服务器时区，决定定时扫描与备份的执行时间 |

</details>

3. 启动并检查运行状态：

```bash
docker compose up -d
docker exec cinesail cinesail health
```

启动后在浏览器打开 `http://服务器IP:7245`（本机可用 `http://localhost:7245`）完成初始化向导。

### 方式二：Docker Run

将 `/path/to/media` 替换为服务器上已存在的媒体目录绝对路径，在同一终端中执行：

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

| 参数 | 说明 |
| --- | --- |
| `/opt/cinesail/data:/data` | 存放账户、设置、片库索引与播放进度。**更新时务必保留**，切勿放在影片目录内。 |
| `target=/media,readonly` | 媒体目录以只读方式挂载。向导和后台中须填**容器内路径**（如 `/media/Movies`），`.strm` 中的本地路径同理；多目录可增加挂载至 `/media/movies`、`/media/series` 等。 |
| `-p 7245:7245` | 更换端口只改冒号左侧（如 `8080:7245`）；仅本机代理或 SSH 隧道访问时改为 `127.0.0.1:7245:7245`。 |
| `TZ=Asia/Shanghai` | 按服务器所在时区填写，确保定时扫描与自动备份按预期时间触发。 |

> [!TIP]
> `export` 变量仅对当前终端生效，新开终端重建容器时需重新指定媒体路径。容器默认以 `root` 运行以减少权限排查；如需以普通用户运行，在镜像名之前添加 `--user 1000:1000`（替换为实际 UID:GID），并提前创建数据目录，确保该用户可写数据目录、可读媒体文件并能进入上级目录。

### 方式三：Linux 系统服务（无需 Docker）

适用于带 `systemd` 的 Linux 服务器（如 Debian 13、Ubuntu 24.04），需要管理员权限，无需预装 Go 或 Node.js：

```bash
curl -fsSLo cinesail-install.sh https://raw.githubusercontent.com/mmyysnd/CineSail/main/deploy/install.sh && sudo bash cinesail-install.sh
```

脚本会按系统架构下载最新稳定版、校验 SHA-256、安装 FFmpeg、创建专用 `cinesail` 系统用户并注册开机自启服务，完成后自动打印访问地址。影片目录只需让 `cinesail` 用户可读并能进入目录，无需写权限。

| 安装参数 | 用途 |
| --- | --- |
| `--port 8080`、`--data /srv/cinesail-data` | 首次安装时自定义端口或专用空数据目录（默认 `7245` 与 `/var/lib/cinesail`）。自定义数据目录请放在 `/srv` 等由 `root` 管理的位置，避免主目录、临时目录或片库目录。 |
| `--version 版本号`、`--from-source` | 安装指定版本；或拉取对应标签源码在本机现场编译。 |
| `--no-ffmpeg` | 跳过 FFmpeg 安装，复用系统已有版本（无 FFmpeg 时仅支持直接播放）。 |
| `--update`、`--uninstall` | 更新保留配置与数据；卸载同样默认保留数据。**仅在确认彻底删除数据时才附加 `--purge`。** |

常用管理命令：配置位于 `/etc/cinesail/cinesail.env`，查看服务状态用 `systemctl status cinesail`，跟踪日志用 `journalctl -u cinesail -f`。

<details>
<summary><strong>可选：从源码自行构建</strong></summary>

- **通过安装脚本编译安装为服务**：下载上述 `cinesail-install.sh` 后运行：

```bash
sudo bash cinesail-install.sh --version 0.3.1 --from-source
```

- **自行构建本地 Docker 镜像**：进入 [v0.3.1 源码](https://github.com/mmyysnd/CineSail/tree/v0.3.1) 根目录执行：

```bash
docker build --build-arg VERSION=0.3.1 -t cinesail:local .
```

使用 Docker Run 时将镜像名替换为 `cinesail:local`；使用 Compose 时在 `.env` 中加入 `CINESAIL_IMAGE=cinesail:local`，随后执行 `docker compose up -d --pull never`。

</details>

---

## 开始使用

1. **完成初始化向导**：首次打开站点，选择语言与深浅外观，创建管理员账户并妥善保存密码（无任何默认账户）。
2. **添加媒体分类**：每个分类对应一种形态（电影、剧集、普通视频），可先在向导中添加首个分类或稍后再建。Docker 部署填写容器内路径（如 `/media/Movies`），systemd 部署填写服务器真实绝对路径。
3. **进入管理后台**：前台页面不提供任何后台入口。需要新增分类、管理用户、配置转码或安装插件时，直接在地址栏访问 `/console` 并使用管理员账户登录。

### 媒体目录与命名

电影推荐按「片名 (年份)」独立建文件夹；多版本放在同一文件夹内，通过片名后缀区分版本（如 `Harbour Lights (2025) - 4K.mkv`）。剧集每部剧单独一个文件夹，文件名用 `S01E01` 标识季和集。外挂字幕与视频同名，可在扩展名前加 `.zh` 等语言标签：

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

- **本地资料**：影片旁可直接放置 `poster.jpg`、`fanart.jpg` 与 Kodi 格式的 `movie.nfo` / `tvshow.nfo`，无需联网即可展示。
- **`.strm` 远端与链接片源**：可创建同名 UTF-8 纯文本 `.strm`（如 `Harbour Lights (2025).strm`），首行写入你有权访问且可直接播放的视频直链（如 `https://media.example.com/harbour.mp4`，非网页地址）或本机/容器内绝对路径。影帆仅读取 `.strm`，从不修改。

---

## HTTPS 与反向代理

局域网内通过 IP 加端口即可直接使用；面向公网开放前，建议在前端配置 HTTPS 反向代理，仅暴露代理的 `80` / `443` 端口，让 `7245` 仅对本机或代理可达。

**Caddy**（与 CineSail 同机部署时，将 `video.example.com` 替换为你的域名）：

```caddyfile
video.example.com {
    reverse_proxy 127.0.0.1:7245 {
        flush_interval -1
    }
}
```

**Nginx**：直接参考仓库内的 [deploy/nginx.conf.example](deploy/nginx.conf.example)，替换域名与证书路径即可（已关闭视频流缓冲并配置长连接超时）。

> [!NOTE]
> 仅支持部署在域名或子域名根路径（如 `https://video.example.com`），不支持 `/cinesail/` 子路径。配置完成后，请在后台 **设置 → 网络** 核对识别出的客户端 IP 与 `https` 协议；若反向代理部署在另一台主机，仅将该代理地址加入「受信任的反向代理」。

---

## 更新与备份

### 更新版本

更新前建议先做一次备份。**请勿删除数据目录**，也不要直接用旧版本程序打开已经完成结构升级的数据库。

| 部署方式 | 更新命令 / 步骤 |
| --- | --- |
| Docker Compose（公开镜像） | 在 Compose 目录执行 `docker compose pull && docker compose up -d` |
| Docker Run（公开镜像） | `docker pull ghcr.io/mmyysnd/cinesail:latest`，再 `docker stop cinesail && docker rm cinesail`，沿用原挂载重新执行 `docker run` |
| 本地自建镜像 | 用新版源码重新构建并更新 `VERSION`；Compose 执行 `docker compose up -d --pull never`，Docker Run 照上行重建容器 |
| Linux 安装脚本 | 运行下方命令升级到最新稳定版（源码编译需附加 `--from-source`；卸载用 `sudo bash cinesail-install.sh --uninstall`） |

```bash
curl -fsSLo cinesail-install.sh https://raw.githubusercontent.com/mmyysnd/CineSail/main/deploy/install.sh && sudo bash cinesail-install.sh --update
```

若锁定了具体镜像标签，请先修改为目标版本再拉取重建。涉及数据库结构变更时，新版本启动前会自动创建带 `pre-migrate` 字样的备份；回退版本前需先停服并按下方步骤恢复该备份。

### 备份与恢复

- **完整备份（推荐）**：停止容器或服务后，将整个数据目录（含隐藏文件）复制到另一块磁盘再重启。其中 `cinesail.db` 保存账户、收藏与进度，`plugins/` 与 `metadata/` 建议一并保留，`cache/` 可跳过。请同时留存 `docker-compose.yml` 与 `.env`（安装脚本方式请将 `/etc/cinesail/` 与数据目录成对备份并保留属主权限）。影片原件不在数据目录内。
- **在线数据库备份**：自动备份仅含数据库，位于数据目录的 `backups/` 下，请定期复制到异盘。可在后台 **设置 → 备份与维护** 手动触发，或在终端执行：
  - Docker：`docker exec cinesail cinesail backup`
  - 安装脚本：`sudo -u cinesail cinesail backup --data /var/lib/cinesail`
- **迁移到新机器提示**：在全新安装的系统上迁入旧数据时，先用下方命令恢复数据库，再于停服状态下复制 `plugins/` 与 `metadata/` 并确保 `cinesail` 用户可访问。请**不要**用旧文件覆盖新安装的 `/etc/cinesail/managed-data` 或数据目录中的 `.cinesail-install-id`。

恢复数据库期间必须停止服务；将下方 `YOUR-BACKUP.db` 替换为实际备份文件名（被替换的旧库会保留为 `cinesail.db.replaced-…`）：

**Docker（含 Compose）**（若原容器使用了 `--user`，请给维护容器附加相同的 `--user`）：

```bash
docker stop cinesail && \
docker run --rm --volumes-from cinesail "$(docker inspect --format '{{.Image}}' cinesail)" restore /data/backups/YOUR-BACKUP.db && \
docker start cinesail
```

**Linux 安装脚本**（如更改过数据目录，同步替换路径）：

```bash
sudo systemctl stop cinesail && \
sudo -u cinesail cinesail restore /var/lib/cinesail/backups/YOUR-BACKUP.db --data /var/lib/cinesail && \
sudo systemctl start cinesail
```

---

## 插件扩展

CineSail 默认**不预装任何插件**。你可以按需在管理后台 `/console` 上传、配置并启用可信插件，在不修改主程序的情况下扩展以下能力：

- **资料与外观**：文件识别修正、在线元数据刮削、海报与背景图获取（支持按电影 / 剧集分类单独选用插件并排序）
- **播放与字幕**：`.strm` 特殊链接解析、在线字幕搜索与下载、播放器自定义控件与交互
- **后台自动化**：插件自定义定时任务

服务端插件运行在受限沙箱中并受声明的网络白名单约束。如果你希望为 CineSail 编写插件，请阅读 [插件开发规范与接口协议](docs/plugin-spec.md)。

---

## 常见问题

<details>
<summary><strong>忘记管理员密码怎么办？</strong></summary>

服务运行时即可在终端重置密码，按提示输入两次新密码后旧登录会立即失效（将 `admin` 与数据目录替换为实际值）：

```bash
# Docker
docker exec -it cinesail cinesail reset-password admin

# Linux 安装脚本
sudo -u cinesail cinesail reset-password admin --data /var/lib/cinesail
```

</details>

<details>
<summary><strong>如何启用硬件转码（Intel / AMD / NVIDIA）？</strong></summary>

- **Intel / AMD 核显（VAAPI / Quick Sync）**：将 `/dev/dri` 映射进容器；若以非 `root` 用户运行容器，还需将容器用户加入宿主机 `render` 组对应的数字组号。
- **NVIDIA（NVENC）**：宿主机安装 NVIDIA 驱动与 NVIDIA Container Toolkit，运行时添加 `--gpus all`（Compose 2.30+ 使用 `gpus: all`）。

[deploy/docker-compose.yml](deploy/docker-compose.yml) 中已提供两种硬件的配置示例。配置完成后在后台 **播放设置 → 转码** 查看硬件检测结果；无可用硬件时会自动回退到软件编码。

</details>

<details>
<summary><strong>扫描完成后片库里没有显示影片？</strong></summary>

请依次检查：分类形态与目录路径是否匹配（Docker 环境必须填容器内路径）、进程对媒体目录及父目录是否拥有读取与进入权限、视频文件体积是否不为 0。剧集文件名请包含 `S01E01` 等季集标识；包含 `.nomedia` 或 `.ignore` 的文件夹会被自动跳过。可在后台对应分类执行「立即扫描」并查看扫描提示。

</details>

<details>
<summary><strong>远端 <code>.strm</code> 视频无法播放？</strong></summary>

请确认 `.strm` 内的链接未过期且返回的是可播放视频流而非网页。浏览器直连模式下，片源服务端须允许浏览器访问，且 HTTPS 站点无法加载被浏览器拦截的 HTTP 片源；如需由服务器中转，请检查该用户的「远端媒体代理转发」权限并确认服务器自身能连通该地址。

</details>

<details>
<summary><strong>新增影片没有自动出现，或提示文件监听数量不足？</strong></summary>

对于 NFS、SMB 或网盘挂载目录，系统通常不会触发文件系统变更事件，请在对应分类中开启**每天定时扫描**。若 Linux 宿主机提示文件监听数量不足，先通过 `sysctl fs.inotify.max_user_watches` 查看当前上限；仅当低于 `524288` 且确需调高时再配置（切勿调低已有更高上限）：

```bash
echo 'fs.inotify.max_user_watches=524288' | sudo tee /etc/sysctl.d/99-cinesail.conf
sudo sysctl -p /etc/sysctl.d/99-cinesail.conf
```

</details>

<details>
<summary><strong>端口冲突，或其他设备无法访问站点？</strong></summary>

请修改映射的宿主机端口（Compose 修改 `.env` 中的 `CINESAIL_PORT`，Docker Run 修改 `-p` 左侧端口，安装脚本传入 `--port`）后使用新端口访问。并在防火墙中仅对所需网段或 IP 放行该端口，不要为排查问题关闭整个防火墙。

</details>

---

<div align="center">

[更新记录](CHANGELOG.md) · [插件开发规范](docs/plugin-spec.md) · [Docker 镜像](https://github.com/mmyysnd/CineSail/pkgs/container/cinesail) · [MIT 许可证](LICENSE)

<sub>CineSail 采用 MIT 许可证开源；随镜像分发的 FFmpeg 等第三方软件遵循各自许可证。</sub>

</div>
