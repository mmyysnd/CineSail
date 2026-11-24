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

镜像标签：`0.3.1`（完整版本）、`0.3`（次版本最新）、`latest`（最新正式版）。预发布版本（如 `0.4.0-rc.1`）只打完整版本标签，不更新 `latest`。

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

1. **前端**：`node:<当前 LTS>-slim`（固定在 `$BUILDPLATFORM` 上运行，只构建一次）→ `npm ci` → `npm run build`，产物写入 `internal/webui/dist/`。
2. **后端**：`golang:<与 go.mod 一致>`（同样固定在 `$BUILDPLATFORM`，用 `GOOS` / `GOARCH` 交叉编译，避免模拟器带来的慢速构建）→ `CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X …版本信息"`。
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
      org.opencontainers.image.licenses="<许可证>"
```

- `org.opencontainers.image.source` 标签是镜像与 GitHub 仓库**自动关联**的依据，不可省略。
- 健康检查用程序自带的 `cinesail health` 子命令（请求本机的 `/api/health`），镜像里不需要安装 curl。
- 不使用 shell 入口脚本；信号直接送达主程序，保证有序退出。
- **FFmpeg**：使用 jellyfin-ffmpeg（当前主版本 8）在 Debian trixie 上的 `amd64` / `arm64` 安装包，版本号用 `ARG` 固定在 Dockerfile 里，安装位置 `/usr/lib/jellyfin-ffmpeg/`。选择它的原因：自带常用硬件加速所需的库与色调映射滤镜，且被 Jellyfin 长期在同样的场景下验证。实现阶段 12 时以其发行页当时的包名与安装方式为准，并把最终写法记回本节。
- 镜像体积目标 ≤ 200 MB（压缩后）。
- `.dockerignore` 排除：`.git`、`.github`、`node_modules`、`web/dist`、`internal/webui/dist`、`dist`、`bin`、`data`、`cache`、`testdata/media`、`ui-reference`、`docs`、`*.md`。

**运行身份**：容器默认以 root 运行，保证"挂上媒体目录就能读、数据目录直接能写"，不需要处理权限问题。希望以普通用户运行时，在运行命令里加 `--user 1000:1000`（Compose 里是 `user: "1000:1000"`），并确保数据目录对该用户可写、媒体目录可读。README 说明这一点。

### 3.2 运行命令

README 中给出的标准命令：

```bash
docker run -d \
  --name cinesail \
  --restart unless-stopped \
  -p 7245:7245 \
  -v /opt/cinesail/data:/data \
  -v /path/to/media:/media:ro \
  -e TZ=Asia/Shanghai \
  ghcr.io/mmyysnd/cinesail:latest
```

说明要点（写进 README）：

- `/opt/cinesail/data` 保存全部设置、账户与进度，**务必保留**；换成自己想放的位置即可。
- `/path/to/media` 换成存放影片的文件夹；可以写多行 `-v` 挂载多个文件夹。`:ro` 表示只读，网站本来也不会修改媒体文件。
- 在后台添加媒体分类时，填写的是**容器内**的路径（如 `/media/电影`），不是宿主机路径。
- `.strm` 里写的本地路径同样必须是容器内能访问到的路径。
- 想换端口：只改冒号左边，如 `-p 8080:7245`。

### 3.3 Compose 文件

`deploy/docker-compose.yml`：

```yaml
services:
  cinesail:
    image: ghcr.io/mmyysnd/cinesail:latest
    container_name: cinesail
    restart: unless-stopped
    ports:
      - "7245:7245"
    environment:
      TZ: Asia/Shanghai
    volumes:
      - ./data:/data
      - /path/to/media:/media:ro
    # 硬件加速（Intel / AMD 核显）：取消下面两行的注释
    # devices:
    #   - /dev/dri:/dev/dri
    # 转码缓存放到其他磁盘：取消下面的注释，并在 volumes 里挂载对应目录
    # environment:
    #   CINESAIL_CACHE: /cache
```

启动：`docker compose up -d`。

### 3.4 硬件加速

| 硬件 | 做法 |
|---|---|
| Intel / AMD 核显（VAAPI、Quick Sync） | 映射 `/dev/dri`。以非 root 运行时还需把容器用户加入宿主机 `render` 组的组号（`group_add`） |
| NVIDIA（NVENC） | 宿主机安装 NVIDIA 驱动与 NVIDIA Container Toolkit；运行时加 `--gpus all`（Compose 里用 `deploy.resources.reservations.devices`） |
| 树莓派等 ARM 板 | 1.0 不做专门适配，使用软件编码；直接播放与重新封装不受影响 |

映射是否生效以后台"设置 → 转码"里的检测结果为准。未做映射时自动使用软件编码，不需要任何设置。

### 3.5 更新与回退

```bash
docker compose pull && docker compose up -d      # Compose
# 或
docker pull ghcr.io/mmyysnd/cinesail:latest
docker rm -f cinesail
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
| `--data <目录>` | 指定数据目录（默认 `/var/lib/cinesail`） |
| `--from-source` | 不下载成品，在本机从源码构建（需要能安装 Go 与 Node.js，耗时较长） |
| `--no-ffmpeg` | 不安装 FFmpeg，使用系统已有的 |

### 4.2 脚本行为

脚本用 POSIX 兼容的 bash 编写，开头 `set -euo pipefail`，每一步打印清楚的中英文提示，失败时说明原因并干净地退出。可重复执行。

1. 检查：必须是 root；系统为 Linux 且使用 systemd；架构为 `x86_64` 或 `aarch64`。不满足时说明原因并退出。
2. 识别发行版（读取 `/etc/os-release`）。
3. **安装 FFmpeg**：
   - Debian 12 / 13、Ubuntu 22.04 / 24.04：安装对应的 jellyfin-ffmpeg 软件包；
   - 其他发行版：下载 jellyfin-ffmpeg 的免安装版（portable）解压到 `/opt/cinesail/ffmpeg/`；
   - 以上都失败：尝试用系统包管理器安装 `ffmpeg`；仍失败则给出警告并继续（网站可以启动，直接播放可用）。
4. **获取程序**：
   - 默认：从 GitHub Releases 下载对应架构的程序包与 `SHA256SUMS`，**校验通过**后解压；
   - `--from-source`：安装 Go 与 Node.js（版本以 `go.mod` 与 `web/package.json` 为准）→ 拉取对应标签的源码 → 运行 `scripts/build.sh`。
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

升级时：下载并校验新程序 → 停止服务 → 替换程序 → 启动 → 健康检查失败则自动换回旧程序并提示。

### 4.3 systemd 单元

```ini
[Unit]
Description=CineSail
After=network-online.target
Wants=network-online.target

[Service]
User=cinesail
Group=cinesail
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
    http2 on;
    server_name video.example.com;

    ssl_certificate     /path/to/fullchain.pem;
    ssl_certificate_key /path/to/privkey.pem;

    client_max_body_size 32m;

    location / {
        proxy_pass http://127.0.0.1:7245;
        proxy_http_version 1.1;
        proxy_set_header Host              $host;
        proxy_set_header X-Real-IP         $remote_addr;
        proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-Host  $host;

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

Caddy 自动申请证书，并默认传递所需的请求头。

配置完成后，到后台"设置 → 网络"查看"当前连接识别为"的 IP 与协议：应显示自己的公网 IP 与 `https`。

## 7. 持续集成与发布

### 7.1 `ci.yml`（推送到 `main` 与拉取请求时）

1. 后端：`go vet`、`staticcheck`、`go test ./...`（需要 FFmpeg 的测试在安装了 FFmpeg 的环境里运行）。
2. 前端：`npm ci`、类型检查、lint、单元测试、构建。
3. 构建检查：`scripts/build.sh` 成功；`linux/amd64` 与 `linux/arm64` 交叉编译成功；`go build` 在 Windows 与 macOS 上通过（保证跨平台可编译）。
4. 文案检查：中英文语言包键一致。
5. Docker 镜像试构建（不推送）。

### 7.2 `release.yml`（推送 `v*` 标签时）

1. 运行 7.1 的全部检查。
2. 构建两个架构的程序包与 `SHA256SUMS`。
3. 用 Buildx 构建多架构镜像并推送到 `ghcr.io/mmyysnd/cinesail`（使用仓库自带的 `GITHUB_TOKEN`，工作流权限 `packages: write`、`contents: write`），打 1 节所述的标签。
4. 创建 GitHub Release：标题为版本号，正文取自 `CHANGELOG.md` 对应小节，附上程序包与校验文件。

### 7.3 首次发布需要主人手动做的事

这些操作在 GitHub 网页上进行，由 AI 给出逐步指引、主人点击完成：

1. 把仓库 `mmyysnd/CineSail` 改为公开（仓库已在阶段 0 建立，当时设为私有）：仓库 Settings → General → 最下方 Danger Zone → Change visibility。
2. 仓库 Settings → Actions → General → Workflow permissions 选择 "Read and write permissions"。
3. 第一次发布镜像后：个人主页 → Packages → `cinesail` → Package settings → 把可见性改为 **Public**（GHCR 的镜像默认是私有的，不改的话别人拉取不了）；并确认它已关联到 CineSail 仓库。

### 7.4 发布流程

1. 确认 `main` 上 CI 全绿，`docs/roadmap.md` 中对应阶段已完成。
2. 更新 `CHANGELOG.md`：把"未发布"小节改为版本号与日期。
3. 核对 `README.md` 里的命令与版本说明。
4. **经主人明确同意后**：提交、打标签 `vX.Y.Z`、推送标签。
5. 等待 `release.yml` 完成；在一台干净的机器上按 README 分别用 Docker 与安装脚本验证一次。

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
| `LICENSE` | 由主人确认的许可证全文（见 `00-overview.md` 第 6 节） |
| `CHANGELOG.md` | 按版本记录面向使用者的变化，分"新增 / 改进 / 修复"；最上方保留"未发布"小节 |
| `.gitignore` | 构建产物、`node_modules`、`data/`、`dist/`、`internal/webui/dist/*`（保留占位文件）、`testdata/media/`、编辑器文件 |
| `.dockerignore` | 见 3.1 |
| `.editorconfig` | UTF-8、LF、缩进约定 |
| `.gitattributes` | `* text=auto eol=lf`；`*.sh text eol=lf`（保证在 Windows 上开发时脚本的换行符正确） |

`ui-reference/` 不进入仓库（主人在阶段 0 确认，见 `00-overview.md` 第 6 节），已写入 `.gitignore` 与 `.dockerignore`。

`internal/webui/dist/.gitkeep` 是占位文件：它让没有构建过前端时 Go 代码也能编译。前端每次构建会清空该目录，`web/vite.config.ts` 里的一个小插件会在构建结束后把占位文件写回去。
