# 09 · 部署与交付

## 1. 交付物

| 交付物 | 位置 | 说明 |
|---|---|---|
| 源码仓库 | `https://github.com/mmyysnd/CineSail` | 主分支 `main` |
| Docker 镜像 | `ghcr.io/mmyysnd/cinesail` | 支持 `linux/amd64` 与 `linux/arm64`；与仓库关联并显示在仓库主页的 Packages 里 |
| 可执行程序包 | GitHub Releases | `cinesail-<版本>-linux-amd64.tar.gz`、`cinesail-<版本>-linux-arm64.tar.gz`、`SHA256SUMS` |
| Compose 文件 | `deploy/docker-compose.yml` | 可直接下载使用 |
| 安装脚本 | `deploy/install.sh` | 不使用 Docker 的 Linux 安装方式 |
| 用户文档 | `README.md`（中文）、`README.en.md`（英文） | 介绍、部署、更新、备份 |
| 技术文档 | `docs/` | 本套文档与插件开发规范 |

镜像标签：`0.3.1`（完整版本）、`0.3`（次版本最新）、`latest`（最新正式版）。补发旧版不把已有滚动标签倒退。预发布版本（如 `0.4.0-rc.1`）只打完整版本标签，不更新 `latest`。首个正式版本发布前，仓库不会提供匿名镜像或发行包；请从本地源码按 [README](../README.md) 构建并安装，不要提前公开仓库来做测试。

## 2. 默认约定

| 项目 | 值 |
|---|---|
| 端口 | `7245`（HTTP） |
| 数据目录 | Docker：容器内 `/data`；安装脚本：`/var/lib/cinesail` |
| 媒体目录 | 由主人决定，Docker 下建议以只读方式挂载到容器内 `/media/...` |
| 访问地址 | `http://<服务器 IP>:7245`，首次访问自动进入初始化 |
| 后台地址 | `http://<服务器 IP>:7245/console` |
| HTTPS | 不内置。需要时在前面放 Nginx / Caddy，见第 6 节 |

网站不要求域名、不要求 HTTPS、不要求反向代理，纯 IP 加端口即可完成初始化并正常使用。

## 3. Docker

### 3.1 镜像构成

`Dockerfile` 放在仓库根目录，三段构建：

1. **前端**：`node:26-trixie-slim`（固定在 `$BUILDPLATFORM` 上运行，只构建一次）→ `npm ci` → `npm run build`，产物写入 `internal/webui/dist/`。
2. **后端**：`golang:1.27`（与 `go.mod` 一致，同样固定在 `$BUILDPLATFORM`，用 `GOOS` / `GOARCH` 交叉编译，避免模拟器带来的慢速构建）→ `CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X …版本信息"`。
3. **运行**：`debian:trixie-slim` → 安装 `ca-certificates`、`tzdata`、**jellyfin-ffmpeg**（见下）→ 复制程序到 `/usr/local/bin/cinesail`。

运行镜像的设置：

```dockerfile
ENV CINESAIL_DATA=/data CINESAIL_PORT=7245
EXPOSE 7245
VOLUME /data
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 CMD ["cinesail", "health"]
ENTRYPOINT ["cinesail"]
CMD ["serve"]
LABEL org.opencontainers.image.source="https://github.com/mmyysnd/CineSail" \
      org.opencontainers.image.title="CineSail" \
      org.opencontainers.image.description="Lightweight self-hosted video streaming site" \
      org.opencontainers.image.licenses="MIT"
```

- `org.opencontainers.image.source` 标签是镜像与 GitHub 仓库**自动关联**的依据，不可省略。
- 健康检查用程序自带的 `cinesail health` 子命令（请求本机的 `/api/health`），镜像里不需要安装 curl。
- 不使用 shell 入口脚本；信号直接送达主程序，保证有序退出。
- **FFmpeg**：已核对并安装 [Jellyfin 官方 v8.1.3-2](https://github.com/jellyfin/jellyfin-ffmpeg/releases/tag/v8.1.3-2)。下载 `jellyfin-ffmpeg8_8.1.3-2-trixie_amd64.deb` 或 `jellyfin-ffmpeg8_8.1.3-2-trixie_arm64.deb`，先与 `Dockerfile` 对应架构固定的 SHA-256 比对，再让 APT 安装本地包及其依赖。安装位置 `/usr/lib/jellyfin-ffmpeg/`，报告 `8.1.3-Jellyfin`；固定版本和摘要必须一起更新。运行镜像保留该包的版权文件。
- 镜像体积目标 ≤ 200 MB（压缩后）。
- 影帆的 MIT 与实际链接的 Go 模块、前端包和拼音数据的版权文件随程序内嵌在 `/licenses/` 下，也随程序包的 `licenses/` 和运行镜像的 `/usr/share/doc/cinesail/licenses/` 分发。第三方代码及 Jellyfin FFmpeg 不因影帆选择 MIT 而改用 MIT。
- `.dockerignore` 只纳入实际构建所需源码、Go 模块文件与许可证，不把本地依赖、构建产物、配置、密钥、媒体、数据目录或不公开的原型发给构建器。

**运行身份**：容器默认以 root 运行，保证"挂上媒体目录就能读、数据目录直接能写"，不需要处理权限问题。希望以普通用户运行时，在运行命令里加 `--user 1000:1000`（Compose 里是 `user: "1000:1000"`），并确保数据目录对该用户可写、媒体目录可读。README 说明这一点。

### 3.2 运行命令

README 中给出的标准命令：

```bash
export CINESAIL_MEDIA='/path/to/media'
docker run -d \
  --name cinesail \
  --restart unless-stopped \
  -p 7245:7245 \
  -v /opt/cinesail/data:/data \
  --mount "type=bind,source=$CINESAIL_MEDIA,target=/media,readonly" \
  -e TZ=Asia/Shanghai \
  "${CINESAIL_IMAGE:-ghcr.io/mmyysnd/cinesail:latest}"
```

说明要点（写进 README）：

- `/opt/cinesail/data` 保存全部设置、账户与进度，**务必保留**；换成自己想放的位置即可。
- `/path/to/media` 换成已有的影片文件夹；可增加只读挂载。路径写错时 `--mount` 会报错，而不是在宿主机创建一个新空目录。首次初始化之前不要向不受信任的网络开放端口；使用主机反向代理时建议绑定 `127.0.0.1:7245:7245`。
- 在后台添加媒体分类时，填写的是**容器内**的路径（如 `/media/电影`），不是宿主机路径。
- `.strm` 里写的本地路径同样必须是容器内能访问到的路径。
- 想换端口：只改冒号左边，如 `-p 8080:7245`。

### 3.3 Compose 文件

使用仓库中的 [Compose 文件](../deploy/docker-compose.yml)，在同目录的 `.env` 写 `CINESAIL_MEDIA`（必填，服务器上**已经存在**的媒体目录）。`CINESAIL_DATA_DIR` 默认 `./data`；`CINESAIL_BIND` 和 `CINESAIL_PORT` 只改宿主机监听地址与端口。时区 `TZ` 默认 `Asia/Shanghai`。公开发行版使用默认镜像并运行 `docker compose up -d`；本地构建时写 `CINESAIL_IMAGE=cinesail:local` 并运行 `docker compose up -d --pull never`。`--user`、设备与独立缓存的示例在 Compose 文件和 README 中。

### 3.4 硬件加速

| 硬件 | 做法 |
|---|---|
| Intel / AMD 核显（VAAPI、Quick Sync） | 映射 `/dev/dri`。以非 root 运行时还需把容器用户加入宿主机 `render` 组的组号（`group_add`） |
| NVIDIA（NVENC） | 宿主机安装 NVIDIA 驱动与 NVIDIA Container Toolkit；运行时加 `--gpus all`（支持的新版 Compose 可用 `gpus: all`）。镜像声明 `NVIDIA_DRIVER_CAPABILITIES=compute,video,utility`，包含视频编解码需要的驱动库 |
| 树莓派等 ARM 板 | 1.0 不做专门适配，使用软件编码；直接播放与重新封装不受影响 |

映射是否生效以后台"设置 → 转码"里的检测结果为准。未做映射时自动使用软件编码，不需要任何设置。

### 3.5 更新与回退

```bash
docker compose pull && docker compose up -d      # Compose
# 或
docker pull ghcr.io/mmyysnd/cinesail:latest
docker stop cinesail && docker rm cinesail
# 再执行一次 3.2 的 docker run 命令
```

数据在挂载的目录里，重建容器不会丢。新版本启动时自动备份并升级数据库。回退见 `08-operations.md` 8.3。

## 4. 源码安装（不使用 Docker）

### 4.1 用法

```bash
curl -fsSL https://raw.githubusercontent.com/mmyysnd/CineSail/main/deploy/install.sh | sudo bash
```

带参数时：

```bash
curl -fsSL https://raw.githubusercontent.com/mmyysnd/CineSail/main/deploy/install.sh | sudo bash -s -- --port 8080
```

| 参数 | 作用 |
|---|---|
| （无） | 安装最新正式版；已安装时等同于 `--update` |
| `--update` | 升级到最新版（或 `--version` 指定的版本），保留数据与配置 |
| `--uninstall` | 停止并移除服务与程序；**默认保留数据目录**，加 `--purge` 才删除数据 |
| `--version <版本>` | 安装指定版本 |
| `--port <端口>` | 指定端口（写入配置文件） |
| `--data <目录>` | 首次安装指定专用空数据目录（默认 `/var/lib/cinesail`），用绝对路径，如 `/srv/cinesail-data`，其父目录须由 root 管理 |
| `--from-source` | 不下载成品，在本机从源码构建（需要能安装 Go 与 Node.js，耗时较长） |
| `--no-ffmpeg` | 不安装 FFmpeg，使用系统已有的 |
| `--package-dir <目录>` | 配合 `--version`，读取**可信来源**打包的同名压缩包与 `SHA256SUMS`，无需向 GitHub 下载程序；不与 `--from-source` 混用。若机器完全离线，预装 FFmpeg 并加 `--no-ffmpeg` |

### 4.2 脚本行为

脚本用 POSIX 兼容的 bash 编写，开头 `set -euo pipefail`，每一步打印清楚的中英文提示，失败时说明原因并干净地退出。可重复执行。

1. 检查：必须是 root；系统为 Linux 且使用 systemd；架构为 `x86_64` 或 `aarch64`。不满足时说明原因并退出。
2. 识别发行版（读取 `/etc/os-release`）。
3. **获取程序**：
   - 默认：从 GitHub Releases 下载对应架构的程序包与 `SHA256SUMS`，**校验通过**后解压；
   - `--from-source`：取得对应标签源码，根据 `go.mod` 与 `web/package.json` 复用兼容的工具，缺少时临时下载并校验官方 Go、Node.js；以非特权身份执行 `scripts/build.sh`，不覆盖宿主机开发工具。
4. **安装 FFmpeg**：
   - Debian 12 / 13、Ubuntu 22.04 / 24.04：安装同一官方 `v8.1.3-2` 发行页对应 `bookworm`、`trixie`、`jammy`、`noble` 和架构的 `jellyfin-ffmpeg8` 包，并校验固定摘要；
   - 其他发行版：下载 jellyfin-ffmpeg 的免安装版（portable）解压到 `/opt/cinesail/ffmpeg/`；
   - 以上都失败：尝试用系统包管理器安装 `ffmpeg`；仍失败则给出警告并继续（网站可以启动，直接播放可用）。
5. 创建系统用户 `cinesail`（无登录权限），加入 `video`、`render` 组（存在时）。
6. 安装文件：

   | 路径 | 内容 |
   |---|---|
   | `/opt/cinesail/cinesail` | 程序 |
   | `/usr/local/bin/cinesail` | 指向程序的符号链接，便于使用子命令 |
   | `/etc/cinesail/cinesail.env` | 配置（端口、数据目录等环境变量）；升级时不覆盖 |
   | `/var/lib/cinesail/` | 数据目录，属主 `cinesail` |
   | `/etc/systemd/system/cinesail.service` | 服务单元 |

7. 启用并启动服务；等待 `/api/health` 就绪（最多 30 秒）。
8. 打印结果：访问地址（列出本机的局域网 IP）、后台地址、数据目录、常用命令（查看状态、看日志、重启、升级、卸载）。提醒：**媒体文件夹需要让 `cinesail` 用户可读**，并给出一条示例命令。

升级时：下载并校验新程序 → 停止服务 → 临时保存旧数据库及 SQLite 伴随文件 → 替换程序 → 启动并核实就绪的是本服务。启动失败会恢复旧程序、单元和升级前数据；不会让旧程序直接打开已迁移的库。数据库快照、回滚与清理均使用与程序相同的服务锁、维护锁，遇到其他进程占用不强行写入。请等升级结束再做改密或备份。卸载默认保留数据与配置；`--purge` 只接受本安装记录管理的数据目录，拒绝危险路径及其中的挂载点，不卸系统共用的 FFmpeg。

### 4.3 systemd 单元

```ini
[Unit]
Description=CineSail
After=network-online.target
Wants=network-online.target

[Service]
User=cinesail
Group=cinesail
Environment=PATH=/opt/cinesail/ffmpeg:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
EnvironmentFile=/etc/cinesail/cinesail.env
ExecStart=/opt/cinesail/cinesail serve
Restart=on-failure
RestartSec=3
TimeoutStopSec=15
LimitNOFILE=65536
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=full
ProtectHome=read-only
UMask=0077

[Install]
WantedBy=multi-user.target
```

`ProtectHome=read-only` 允许读取放在用户主目录下的媒体。日志由 journald 收集：`journalctl -u cinesail -f`。

### 4.4 手动构建（开发者）

```bash
git clone https://github.com/mmyysnd/CineSail && cd CineSail
scripts/build.sh            # 产物：dist/cinesail
./dist/cinesail serve
```

`scripts/build.sh`：构建前端 → 编译后端（内嵌前端）。支持 `GOOS` / `GOARCH` 交叉编译。

## 5. 系统调优提示

写进 README 的"常见问题"：

- **文件监听数量不足**（后台提示"无法监听文件变更"）：

  ```bash
  echo "fs.inotify.max_user_watches=524288" | sudo tee /etc/sysctl.d/99-cinesail.conf && sudo sysctl --system
  ```

- **网络挂载的媒体**（NFS、SMB、网盘挂载）：文件变化通常不会通知到网站，请在该分类里开启"每天定时扫描"。
- **防火墙**：放行所用端口（如 `sudo ufw allow 7245/tcp`）。

## 6. 反向代理

网站自身只提供 HTTP。需要域名与 HTTPS 时，在前面放一个反向代理。要点：

1. 把真实 IP 与协议传给网站（`X-Forwarded-For`、`X-Forwarded-Proto`）。
2. 关闭对响应的缓冲，放宽超时——视频流是长连接、大响应。
3. 代理与网站不在同一台机器（或不在 Docker 默认网段）时，把代理的地址加到后台"设置 → 网络 → 受信任的反向代理"。
4. 必须部署在域名或子域名的根路径，不支持子路径。

**Nginx**

```nginx
server {
    listen 443 ssl;
    server_name video.example.com;

    ssl_certificate     /path/to/fullchain.pem;
    ssl_certificate_key /path/to/privkey.pem;

    client_max_body_size 32m;

    location / {
        proxy_pass http://127.0.0.1:7245;
        proxy_http_version 1.1;
        proxy_set_header Host              $http_host;
        proxy_set_header X-Real-IP         $remote_addr;
        proxy_set_header X-Forwarded-For   $remote_addr;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-Host  $http_host;

        proxy_buffering         off;
        proxy_request_buffering off;
        proxy_read_timeout      3600s;
        proxy_send_timeout      3600s;
    }
}

server {
    listen 80;
    server_name video.example.com;
    return 301 https://$host$request_uri;
}
```

**Caddy**

```caddy
video.example.com {
    reverse_proxy 127.0.0.1:7245 {
        flush_interval -1
    }
}
```

Caddy 自动申请证书，并默认传递所需的请求头。Nginx 示例假设它直接面对客户端：覆写转发地址，不采信客户端自带的地址；保留请求主机名中的非标准端口，避免 HTTPS 登录时浏览器来源不匹配。若还有上游代理，先单独配准可信的上游地址。

配置完成后，到后台"设置 → 网络"查看"当前连接识别为"的 IP 与协议：应显示自己的公网 IP 与 `https`。

## 7. 持续集成与发布

### 7.1 `ci.yml`（推送到 `main` 与拉取请求时）

1. 后端：`go vet`、`staticcheck`、`go test ./...`（需要 FFmpeg 的测试在安装了 FFmpeg 的环境里运行）。
2. 前端：`npm ci`、类型检查、lint、单元测试、构建。
3. 构建检查：`scripts/build.sh` 成功；`linux/amd64` 与 `linux/arm64` 交叉编译成功；`go build` 在 Windows 与 macOS 上通过（保证跨平台可编译）。
4. 文案检查：中英文语言包键一致。
5. Docker 镜像按两个目标架构试构建并启动、检查健康与 FFmpeg（不推送）。普通检查只读；发布流程复用同一套检查。

### 7.2 `release.yml`（推送 `v*` 标签时）

1. 运行 7.1 的全部检查。
2. 构建两个架构的程序包与 `SHA256SUMS`。
3. 用 Buildx 构建多架构镜像并推送到 `ghcr.io/mmyysnd/cinesail`（使用仓库自带的 `GITHUB_TOKEN`，工作流权限 `packages: write`、`contents: write`），打 1 节所述的标签。
4. 创建 GitHub Release：标题为版本号，正文取自 `CHANGELOG.md` 对应小节，附上程序包与校验文件。

### 7.3 首次发布需要主人手动做的事

仓库和镜像是否公开由主人决定；以下是首次正式发布获批后的设置步骤：

1. 把仓库 `mmyysnd/CineSail` 改为公开（仓库已在阶段 0 建立，当时设为私有）：仓库 Settings → General → 最下方 Danger Zone → Change visibility。
2. 确认仓库允许 GitHub Actions。默认工作流权限可保持只读：只有 `release.yml` 的发布任务显式请求 `contents: write` 和 `packages: write`，不需要给所有任务提高权限。
3. 第一次发布镜像后：个人主页 → Packages → `cinesail` → Package settings → 把可见性改为 **Public**（GHCR 的镜像默认是私有的，不改的话别人拉取不了）；并确认它已关联到 CineSail 仓库。

实际操作时，先登录自己的 GitHub 账号，打开 [仓库](https://github.com/mmyysnd/CineSail)。第 1 步前确认要公开的源码和历史里没有密钥、私人媒体或 `ui-reference/`；对话框若要求输入仓库名，核对是 `mmyysnd/CineSail` 再确认。不需要创建或交给任何人个人令牌。按 7.4 推送标签后，到仓库 **Actions → Release** 看对应版本，绿色对勾后才做第 3 步。回到仓库首页的 **Packages** 应看到 `cinesail`；**Releases** 应有该版本、两个 `.tar.gz` 与 `SHA256SUMS`。最后在未登录 GitHub 的干净机器试拉公开镜像，并照 README 安装验证。若 Packages 有内容但匿名拉取被拒，先核对**镜像本身**的可见性，不要反复打标签。

### 7.4 发布流程

1. 确认 `main` 上候选提交的 CI 全绿、路线图里全部**发布前**验收项已通过，或剩余项已由主人明确接受并记录。阶段 13 本身含有发布后的验收，此时仍为「进行中」，不能为了打标签而提前写成完成。
2. 更新 `CHANGELOG.md`：把本次条目移入如 `## 0.1.0 - YYYY-MM-DD` 的版本小节，顶部保留「未发布」。缺少、重复或无正文的对应小节会阻止发布。
3. 核对 `README.md` 里的命令与版本说明。
4. **经主人明确同意后**：提交、打标签 `vX.Y.Z`、推送标签。
5. 等待 `release.yml` 完成；在未登录 GitHub 的干净机器上按 README 分别用 Docker 与安装脚本验证，核对 Packages、两个架构的发行包和校验文件。主人确认后才关闭阶段 13。

## 8. README 要求

`README.md` 面向使用者，中文为主文件，另有 `README.en.md`，两者互相链接。不写开发过程与内部设计。结构：

1. **标题与一句话介绍**；两三张界面截图（首页、播放器、后台；深浅主题各至少一张）。
2. **特点**：5–7 条，每条一句话。
3. **快速部署**
   - Docker（推荐）：`docker run` 命令与 Compose 文件，各参数的含义，以及"接下来打开 `http://服务器IP:7245` 完成初始化"。
   - 源码安装：一行安装命令与可选参数。
4. **开始使用**：初始化向导；怎样整理文件夹（电影、剧集、普通视频各一个最小示例）；`.strm` 的写法；后台在 `/console`。
5. **更新**：Docker 与安装脚本各自的命令。
6. **备份与恢复**：需要备份什么、自动备份在哪里、恢复步骤。
7. **使用 HTTPS 与域名**：反向代理的最小示例，链接到 `docs/09-deployment.md`。
8. **常见问题**：忘记管理员密码；硬件加速；片子没有被识别；远端视频播放不了；文件监听数量；端口冲突。
9. **插件**：一句话说明，链接到 `docs/plugin-spec.md`。
10. **文档**：链接到 `docs/`。
11. **许可证**。

要求：所有命令可以直接复制运行；示例里的路径、域名使用明显的占位写法并在紧邻处说明要替换成什么；与实现保持一致——凡是修改了端口、路径、命令、环境变量的改动，必须同时更新 README。

## 9. 仓库中的其他文件

| 文件 | 内容 |
|---|---|
| `LICENSE` | MIT 许可证全文（主人已确认，见 `00-overview.md` 第 6 节）；第三方组件保留原许可证 |
| `CHANGELOG.md` | 按版本记录面向使用者的变化，分"新增 / 改进 / 修复"；最上方保留"未发布"小节 |
| `.gitignore` | 构建产物、`node_modules`、`data/`、`dist/`、`internal/webui/dist/*`（保留占位文件）、`testdata/media/`、编辑器文件 |
| `.dockerignore` | 见 3.1 |
| `.editorconfig` | UTF-8、LF、缩进约定 |
| `.gitattributes` | `* text=auto eol=lf`；`*.sh text eol=lf`（保证在 Windows 上开发时脚本的换行符正确） |

`ui-reference/` 不进入仓库（主人在阶段 0 确认，见 `00-overview.md` 第 6 节），已写入 `.gitignore` 与 `.dockerignore`。

`internal/webui/dist/.gitkeep` 是占位文件：它让没有构建过前端时 Go 代码也能编译。前端每次构建会清空该目录，`web/vite.config.ts` 里的一个小插件会在构建结束后把占位文件写回去。
