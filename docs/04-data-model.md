# 04 · 数据模型

## 1. 数据目录

```
<数据目录>/                      Docker 中为 /data
├─ cinesail.db                  SQLite 数据库（另有 -wal、-shm 两个伴随文件）
├─ cinesail.lock                服务与恢复使用的操作系统锁文件（崩溃后自动释放）
├─ cinesail.maintenance.lock    备份、密码重置与恢复之间的操作系统锁文件
├─ backups/                     自动与手动备份：cinesail-YYYYMMDD-HHMMSS.db
├─ plugins/<插件标识>/           已安装插件解包后的文件
├─ metadata/                    网站自己生成或由插件取得的资料（永久保存）
│  ├─ items/<条目id>/            poster.jpg、backdrop.jpg、thumb.jpg（自动截图或插件下载）
│  ├─ people/<人物id>.jpg
│  └─ subtitles/<文件id>/        插件下载的字幕
└─ cache/                       可随时删除、会自动重建（可用 CINESAIL_CACHE 指到别处）
   ├─ transcode/<会话id>/        HLS 分段
   ├─ images/                    缩放后的图片
   └─ subtitles/                 转换成 WebVTT 的字幕
```

规则：

- **媒体文件夹只读。** 任何生成物都写在数据目录里。
- `cache/` 里的东西全部可以丢弃；`metadata/` 与数据库需要备份才能完整恢复。
- 完整备份 = 数据库备份文件 + `plugins/` + `metadata/`。自动备份只备份数据库（配置、用户、进度、片库都在里面）；`metadata/` 丢失后可由重新扫描与插件重新取得。

## 2. 表结构

约定：主键 `id INTEGER PRIMARY KEY`；时间为 Unix 秒（`INTEGER`，UTC）；布尔为 `INTEGER` 0 / 1；JSON 存为 `TEXT`；外键全部 `ON DELETE CASCADE`，除非另有说明。

### 2.1 设置与迁移

```sql
CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL);

CREATE TABLE settings (
  key        TEXT PRIMARY KEY,     -- 见第 3 节
  value      TEXT NOT NULL,        -- JSON
  updated_at INTEGER NOT NULL
);
```

### 2.2 账户

```sql
CREATE TABLE users (
  id             INTEGER PRIMARY KEY,
  username       TEXT NOT NULL UNIQUE COLLATE NOCASE,   -- 3–32 位：字母、数字、. _ -
  display_name   TEXT NOT NULL,
  password_hash  TEXT NOT NULL,                         -- Argon2id，PHC 字符串格式
  role           TEXT NOT NULL CHECK (role IN ('admin','user')),
  disabled       INTEGER NOT NULL DEFAULT 0,
  must_change_pw INTEGER NOT NULL DEFAULT 0,            -- 使用临时密码登录后必须改密
  policy         TEXT NOT NULL,                         -- 播放设置（JSON，结构见下）
  created_at     INTEGER NOT NULL,
  last_active_at INTEGER
);

CREATE TABLE sessions (
  id           TEXT PRIMARY KEY,        -- 会话令牌的 SHA-256（十六进制）；令牌明文只存在于 Cookie
  user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  persistent   INTEGER NOT NULL,        -- 是否"保持登录"
  created_at   INTEGER NOT NULL,
  expires_at   INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL,
  ip           TEXT,
  user_agent   TEXT
);
CREATE INDEX idx_sessions_user ON sessions(user_id);
CREATE INDEX idx_sessions_expires ON sessions(expires_at);
```

**播放设置（Policy）** —— `users.policy` 与设置项 `guest.policy` 使用同一结构：

```jsonc
{
  "remux": true,            // 允许重新封装
  "audioTranscode": true,   // 允许音频转码（开启时 remux 必为 true）
  "videoTranscode": false,  // 允许视频转码（开启时前两项必为 true）
  "proxy": false,           // 允许远端媒体代理转发
  "maxBitrateKbps": 0,      // 码率上限，0 = 不限制；仅在 videoTranscode 为 true 时生效
  "maxStreams": 0,          // 同时播放设备数，0 = 不限制
  "libraries": "all"        // "all" 或分类 id 数组
}
```

默认值：管理员全部开启且不限制；新建普通用户 `remux`、`audioTranscode` 开启，`videoTranscode`、`proxy` 关闭；访客同普通用户默认值。自助注册的用户复制当时的访客设置。

阶段 9 补充：后台"新建用户"的抽屉先摆出来的就是这份默认值（码率与设备数不限制、全部分类可见）。管理员账户的 `policy` 不生效，但照原样保存，改回普通用户时沿用。`users.last_active_at` 在登录时和之后每次更新会话的 `last_seen_at` 时一起写（最多每 5 分钟一次）；后台用户列表的"最近活动"取它与该用户各会话 `last_seen_at` 里最晚的一个，所以登出、被重置密码、会话过期之后仍然看得到上次活动的时间。"当前在线"指这个时间在最近 10 分钟以内。

### 2.3 媒体分类

```sql
CREATE TABLE libraries (
  id           INTEGER PRIMARY KEY,
  name         TEXT NOT NULL,
  kind         TEXT NOT NULL CHECK (kind IN ('movie','series','video')),   -- 创建后不可更改
  position     INTEGER NOT NULL,                 -- 排序，即前台导航顺序
  watch        INTEGER NOT NULL DEFAULT 1,       -- 监听文件变更
  daily_scan   INTEGER NOT NULL DEFAULT 0,       -- 每天定时扫描
  local_meta   INTEGER NOT NULL DEFAULT 1,       -- 读取本地海报与 NFO
  scan_state   TEXT NOT NULL DEFAULT 'idle',     -- idle / queued / scanning
  last_scan_at INTEGER,
  last_scan    TEXT,                             -- JSON：{durationMs, added, updated, removed, warnings:[{code, path}]}
  created_at   INTEGER NOT NULL
);

CREATE TABLE library_folders (
  id         INTEGER PRIMARY KEY,
  library_id INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
  path       TEXT NOT NULL,                      -- 服务器上的绝对路径，已规范化
  UNIQUE (library_id, path)
);
```

### 2.4 条目

一张表容纳所有层级：电影、剧集、季、分集、普通视频。

```sql
CREATE TABLE items (
  id             INTEGER PRIMARY KEY,
  library_id     INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
  parent_id      INTEGER REFERENCES items(id) ON DELETE CASCADE,  -- 季→剧集，分集→季
  series_id      INTEGER REFERENCES items(id) ON DELETE CASCADE,  -- 季与分集直接指向剧集，便于查询
  type           TEXT NOT NULL CHECK (type IN ('movie','series','season','episode','video')),
  path           TEXT NOT NULL,          -- 身份路径：电影=文件夹或文件；剧集、季=文件夹；分集、视频=主文件
  title          TEXT NOT NULL,
  sort_title     TEXT NOT NULL,          -- 排序用：去冠词、小写；中文原样
  original_title TEXT,
  year           INTEGER,
  premiered      TEXT,                   -- YYYY-MM-DD
  overview       TEXT,
  tagline        TEXT,
  rating         REAL,                   -- 0–10
  content_rating TEXT,                   -- 分级，如 PG-13
  runtime_ms     INTEGER,                -- 时长：优先取默认版本的实际时长，否则取元数据
  season_number  INTEGER,                -- 季与分集
  episode_number INTEGER,                -- 分集
  episode_end    INTEGER,                -- 多集合一文件时的结束集号
  status         TEXT,                   -- 剧集状态：continuing / ended
  studios        TEXT,                   -- JSON 字符串数组
  countries      TEXT,                   -- JSON 字符串数组
  collection     TEXT,                   -- 所属系列名（NFO 的 set），1.0 仅保存
  external_ids   TEXT,                   -- JSON：{"imdb":"tt…","tmdb":"…","tvdb":"…"}
  poster         TEXT,                   -- 图片的绝对路径（媒体目录内或 metadata/ 内）；无则 NULL
  backdrop       TEXT,
  thumb          TEXT,                   -- 16:9 缩略图（分集、普通视频）
  logo           TEXT,                   -- 预留
  art_version    INTEGER NOT NULL DEFAULT 0,   -- 图片有变化时递增，用作缓存参数
  is_uhd         INTEGER NOT NULL DEFAULT 0,   -- 任一版本达到 4K；剧集与季：其下任一分集达到 4K
  child_count    INTEGER NOT NULL DEFAULT 0,   -- 剧集=集数，季=集数
  season_count   INTEGER NOT NULL DEFAULT 0,   -- 剧集：还有分集的正片季数，特别篇（第 0 季）不计
  meta_source    TEXT NOT NULL DEFAULT 'filename',   -- filename / nfo / plugin:<标识>
  meta_locked    INTEGER NOT NULL DEFAULT 0,   -- 预留：手动编辑后锁定，不被扫描覆盖
  added_at       INTEGER NOT NULL,       -- 入库时间 = 主文件修改时间（不晚于当前时间）；剧集取最新一集
  updated_at     INTEGER NOT NULL,
  missing_since  INTEGER                 -- 文件不可见的起始时间；非空时前台不展示
);
CREATE UNIQUE INDEX idx_items_identity ON items(library_id, type, path);
CREATE INDEX idx_items_parent ON items(parent_id, season_number, episode_number);
CREATE INDEX idx_items_series ON items(series_id);
CREATE INDEX idx_items_browse ON items(library_id, type, missing_since, added_at DESC);
CREATE INDEX idx_items_sort   ON items(library_id, type, sort_title);

CREATE TABLE genres (id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE COLLATE NOCASE);
CREATE TABLE item_genres (
  item_id  INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
  genre_id INTEGER NOT NULL REFERENCES genres(id) ON DELETE CASCADE,
  position INTEGER NOT NULL DEFAULT 0,   -- 在这个条目里的先后顺序，0 是主要类型（迁移 0003 加入）
  PRIMARY KEY (item_id, genre_id)
) WITHOUT ROWID;
CREATE INDEX idx_item_genres_genre ON item_genres(genre_id);

CREATE TABLE people (
  id    INTEGER PRIMARY KEY,
  name  TEXT NOT NULL UNIQUE,
  image TEXT                              -- 头像图片路径，可为空
);
CREATE TABLE credits (
  item_id   INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
  person_id INTEGER NOT NULL REFERENCES people(id) ON DELETE CASCADE,
  kind      TEXT NOT NULL CHECK (kind IN ('actor','director','writer')),
  role      TEXT,                         -- 饰演的角色
  position  INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (item_id, person_id, kind)
) WITHOUT ROWID;
CREATE INDEX idx_credits_person ON credits(person_id);
```

说明：

- 类型（genre）与人物只挂在电影、剧集、普通视频上，不挂在季与分集上。
- 类型按来源（NFO 等）里的先后顺序保存在 `item_genres.position`：排在第一个的是主要类型，卡片上只显示它，详情里全部按这个顺序列出。迁移 0003 之前入库的条目 `position` 都是 0，按名称排；重新扫描后得到正确的顺序。
- 普通视频分类里，条目的"类型"是它所在的一级子文件夹名（用于筛选），不是影片类型。
- 前台列表查询一律带 `missing_since IS NULL` 与"分类对当前访问者可见"两个条件；这两个条件只在 `internal/library` 的 `Viewer` 里生成一次（见 `01-architecture.md` 第 3 节「条目可见性的单一入口」）。
- `season_count`、`child_count`、剧集与季的 `is_uhd` 和剧集的 `added_at` 是由分集汇总出来的冗余字段，每次扫描结束时整分类重算一遍。

### 2.5 媒体文件（版本）与外挂字幕

```sql
CREATE TABLE media_files (
  id             INTEGER PRIMARY KEY,
  item_id        INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,  -- 电影 / 分集 / 普通视频
  path           TEXT NOT NULL,          -- 视频文件或 .strm 文件的绝对路径；同一条目内唯一
  size           INTEGER NOT NULL,
  mtime          INTEGER NOT NULL,
  fingerprint    TEXT NOT NULL,          -- 快速指纹：大小 + 首尾各 64 KB 的 SHA-1；.strm 为内容的 SHA-1
  is_strm        INTEGER NOT NULL DEFAULT 0,
  target         TEXT,                   -- .strm 的内容（本地路径或网络地址）
  target_kind    TEXT,                   -- local / http / hls / live；非 .strm 为 NULL
  version_label  TEXT,                   -- 版本名：文件名里的标注，或由分辨率等生成
  is_default     INTEGER NOT NULL DEFAULT 0,   -- 默认版本
  part_number    INTEGER,                -- 分段影片的段号（CD1…），1.0 仅保存
  container      TEXT,                   -- ffprobe 的格式名归一化：mkv / mp4 / mov / avi / ts / webm …
  duration_ms    INTEGER,
  bitrate        INTEGER,                -- 总码率，bit/s
  width          INTEGER,
  height         INTEGER,
  video_codec    TEXT,                   -- h264 / hevc / av1 / vp9 / mpeg4 / mpeg2video / vc1 …
  video_profile  TEXT,
  video_level    INTEGER,
  bit_depth      INTEGER,
  fps            REAL,
  hdr            TEXT NOT NULL DEFAULT '',   -- '' / hdr10 / hdr10plus / hlg / dv（杜比视界）；带兼容层时如 dv+hdr10
  audio_codec    TEXT,                   -- 默认音轨的编码
  audio_channels INTEGER,
  audio_atmos    INTEGER NOT NULL DEFAULT 0,
  streams        TEXT,                   -- JSON：全部视频、音频、字幕轨（结构见下）
  chapters       TEXT,                   -- JSON：[{startMs, title}]，1.0 仅保存
  keyframes      TEXT,                   -- 本地片源的关键帧缓存 {key,times}，指纹或目标文件变化即失效（迁移 0004）
  probed_at      INTEGER,                -- NULL = 尚未探测
  probe_error    TEXT,
  added_at       INTEGER NOT NULL,
  missing_since  INTEGER
);
CREATE INDEX idx_media_files_item ON media_files(item_id);
CREATE UNIQUE INDEX idx_media_files_identity ON media_files(item_id, path);
CREATE INDEX idx_media_files_path ON media_files(path);
CREATE INDEX idx_media_files_fp ON media_files(fingerprint);

CREATE TABLE subtitles (                 -- 外挂字幕（内嵌字幕记录在 media_files.streams 里）
  id            INTEGER PRIMARY KEY,
  media_file_id INTEGER NOT NULL REFERENCES media_files(id) ON DELETE CASCADE,
  path          TEXT NOT NULL,
  format        TEXT NOT NULL,           -- srt / ass / ssa / vtt
  language      TEXT,                    -- BCP 47：zh-Hans / zh-Hant / en …，未知为 NULL
  title         TEXT,
  is_default    INTEGER NOT NULL DEFAULT 0,
  is_forced     INTEGER NOT NULL DEFAULT 0,
  is_sdh        INTEGER NOT NULL DEFAULT 0,
  source        TEXT NOT NULL DEFAULT 'local',   -- local / plugin:<标识>
  UNIQUE (media_file_id, path)
);
```

`media_files.streams` 的结构：

```jsonc
[
  { "index": 0, "type": "video", "codec": "hevc", "profile": "Main 10", "width": 3840, "height": 2160,
    "bitDepth": 10, "fps": 23.976, "hdr": "dv+hdr10", "bitrate": 52000000, "default": true },
  { "index": 1, "type": "audio", "codec": "truehd", "channels": 8, "layout": "7.1", "atmos": true,
    "language": "en", "title": "Dolby TrueHD Atmos 7.1", "bitrate": 4500000, "default": true },
  { "index": 3, "type": "subtitle", "codec": "subrip", "text": true, "language": "zh-Hans",
    "title": "简体中文", "default": false, "forced": false, "sdh": false }
]
```

`index` 是 ffprobe 给出的轨道序号，在接口与播放请求中用来指代轨道。

阶段 3 的迁移保留原有文件、字幕 id 与用户数据，取消文件路径的全库唯一限制，使同一根文件夹加入多个分类时独立入库。内部 `scan_inventory` 表按分类、根路径、文件路径缓存大小、纳秒修改时间、指纹和已读的 NFO / STRM 内容；`media_files.mtime_ns` 用于防止同一秒内的改动被漏掉，公开时间字段仍为 Unix 秒。库存表只存扫描缓存，可由完全扫描重建。

### 2.6 用户数据

```sql
CREATE TABLE user_data (
  user_id        INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  item_id        INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
  position_ms    INTEGER NOT NULL DEFAULT 0,    -- 续播位置；看完后归零
  duration_ms    INTEGER NOT NULL DEFAULT 0,
  played         INTEGER NOT NULL DEFAULT 0,    -- 已看完
  play_count     INTEGER NOT NULL DEFAULT 0,
  last_played_at INTEGER,                       -- 非空即出现在观看历史里
  media_file_id  INTEGER,                       -- 上次使用的版本
  audio_index    INTEGER,                       -- 上次选择的音轨
  subtitle_ref   TEXT,                          -- 上次选择的字幕（"off"、"e:<轨道序号>"、"x:<外挂字幕id>"）
  favorite       INTEGER NOT NULL DEFAULT 0,
  favorited_at   INTEGER,
  PRIMARY KEY (user_id, item_id)
) WITHOUT ROWID;
CREATE INDEX idx_user_data_history ON user_data(user_id, last_played_at DESC);
CREATE INDEX idx_user_data_fav ON user_data(user_id, favorited_at DESC) WHERE favorite = 1;
```

- 进度与"已看"记录在电影、分集、普通视频上；收藏记录在电影、剧集、普通视频上。
- 剧集与季没有自己的"已看"记录：把它们标成已看或未看时逐一写到其下的分集上，读取时由分集汇总（全部看完才算已看）。
- 手动标记已看或未看不算一次播放：`play_count` 与 `last_played_at` 不变，`position_ms` 归零。
- 观看历史 = `last_played_at` 非空的记录，每个条目一条（保留最近一次）。从历史里移除一条（或清空）是把 `last_played_at` 置空、`position_ms` 归零，这一行本身保留：`played`、`play_count`、收藏都不动（`05-api.md` 第 7 节）。
- 进度规则见 `07-playback.md` 第 8 节。

### 2.7 搜索统计、活动、任务

```sql
CREATE TABLE search_hits (              -- 只按条目和秒汇总，不保存搜索词、账户或访问地址
  item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
  hit_at  INTEGER NOT NULL,
  hits    INTEGER NOT NULL CHECK(hits > 0),
  PRIMARY KEY (item_id, hit_at)
) WITHOUT ROWID;
CREATE INDEX idx_search_hits_time ON search_hits(hit_at);

CREATE TABLE activity (                 -- 后台"最近活动"，只保留最近 1000 条
  id      INTEGER PRIMARY KEY,
  ts      INTEGER NOT NULL,
  level   TEXT NOT NULL,                -- info / warn / error
  type    TEXT NOT NULL,                -- 如 scan.done、item.added、auth.login、plugin.enabled、task.failed
  params  TEXT,                         -- JSON，供前端代入多语言文案
  user_id INTEGER
);
CREATE INDEX idx_activity_ts ON activity(ts DESC);

CREATE TABLE task_state (
  name             TEXT PRIMARY KEY,    -- 见 08-operations.md 第 5 节
  last_started_at  INTEGER,
  last_finished_at INTEGER,
  last_status      TEXT,                -- ok / failed / skipped
  last_detail      TEXT,                -- JSON
  next_run_at      INTEGER
);
```

### 2.8 插件

```sql
CREATE TABLE plugins (
  id            TEXT PRIMARY KEY,        -- 插件标识，如 cinesail.tmdb
  version       TEXT NOT NULL,
  api_version   INTEGER NOT NULL,
  manifest      TEXT NOT NULL,           -- plugin.json 原文
  enabled       INTEGER NOT NULL DEFAULT 0,
  status        TEXT NOT NULL,           -- running / disabled / needs_setup / incompatible / error
  status_detail TEXT,
  config        TEXT NOT NULL DEFAULT '{}',   -- 用户填写的配置
  position      INTEGER NOT NULL,        -- 同一扩展点内的先后顺序
  installed_at  INTEGER NOT NULL,
  updated_at    INTEGER NOT NULL
);

CREATE TABLE plugin_storage (            -- 插件的键值存储与缓存
  plugin_id  TEXT NOT NULL REFERENCES plugins(id) ON DELETE CASCADE,
  key        TEXT NOT NULL,
  value      TEXT NOT NULL,
  expires_at INTEGER,                    -- NULL = 永久
  PRIMARY KEY (plugin_id, key)
) WITHOUT ROWID;

CREATE TABLE plugin_lookups (            -- 向插件询问过的记录（迁移 0005）
  item_id   INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
  plugin_id TEXT NOT NULL,
  kind      TEXT NOT NULL,               -- metadata / artwork
  asked_at  INTEGER NOT NULL,
  found     INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (item_id, plugin_id, kind)
) WITHOUT ROWID;
```

落实时定下的细节（阶段 11）：

- `plugin_storage` 里 `cs.storage` 的键带前缀 `s:`，`cs.cache` 的键带前缀 `c:`，两者互不相见；配额（总量 10 MB、单个值 256 KB、键不超过 128 个字符）按插件合计。
- `items` 另有一列 `plugin_meta`（迁移 0005）：插件为这个条目填补的资料单独存一份。扫描按文件名与 NFO 重写条目之后，再把这份资料填回仍然空着的字段。
- `plugin_lookups`：没找到的 7 天内不再问，找到过的不重复问。完全重新扫描、对单个条目 `cs.library.refresh`、插件保存了配置或升级之后，相应的记录会被清掉，下一轮重新询问；卸载插件时一并删除。
- 插件取回的图片在 `metadata/items/<条目 id>/plugin-<种类>.<扩展名>`，演职员头像在 `metadata/people/`，下载的字幕在 `metadata/subtitles/<文件 id>/`。媒体文件夹里不写任何东西。

### 2.9 只在内存里的状态

不落库，重启即清空：播放会话、转码进程、登录失败计数、搜索索引、解析结果缓存、系统状态采样、扫描进度。

## 3. 设置项

| 键 | 类型 | 默认值 | 说明 |
|---|---|---|---|
| `setup.completed_at` | 整数 | 无 | 初始化完成时间。一旦写入，初始化入口永久关闭 |
| `site.name` | 字符串 | `"CineSail"` | 站点名称（浏览器标题、标志旁不替换） |
| `site.language` | 字符串 | `"zh-CN"` | 默认语言 |
| `site.theme` | 字符串 | `"dark"` | 默认外观：`auto` / `dark` / `light` |
| `access.guest` | 布尔 | `false` | 访客观看（向导第 4 步设置） |
| `access.registration` | 布尔 | `false` | 开放注册 |
| `access.session_days` | 整数 | `30` | 登录有效期：`30` / `7` / `0`（关闭浏览器即失效） |
| `guest.policy` | Policy | 见 2.2 | 访客播放设置 |
| `transcode.hwaccel` | 字符串 | `"auto"` | `auto` / `vaapi` / `nvenc` / `qsv` / `videotoolbox` / `none` |
| `transcode.max_video` | 整数 | `0` | 同时视频转码上限，`0` = 自动 |
| `transcode.cache_limit_gb` | 整数 | `20` | 转码缓存上限 |
| `transcode.idle_release` | 布尔 | `true` | 空闲时释放转码进程 |
| `network.proxy_concurrency` | 整数 | `8` | 远端代理并发上限 |
| `network.trusted_proxies` | 字符串数组 | `["127.0.0.0/8","::1/128","172.16.0.0/12"]` | 受信任的反向代理（地址或网段） |
| `scan.daily_time` | 字符串 | `"03:00"` | 每日定时扫描的时间 |
| `backup.enabled` | 布尔 | `true` | 每天自动备份 |
| `backup.time` | 字符串 | `"04:00"` | 备份时间 |
| `backup.keep` | 整数 | `7` | 保留份数：`7` / `14` / `30` |
| `history.retention_days` | 整数 | `0` | 观看历史保留天数，`0` = 永久；可选 `90` / `180` / `365` |
| `update.last_check` | 对象 | 无 | 最近一次检查更新的结果：`{ current, latest, hasUpdate, url?, checkedAt }`（`latest` 为空表示还没有正式发行版）。只由"检查更新"写入，不能经设置接口修改 |

设置在代码里集中定义（键、类型、默认值、校验规则）；未写入数据库的键使用默认值。

阶段 2 补充：首次迁移一次建立以上全部 19 张表。`setup.completed_at` 在设置层禁止覆盖，在数据库里也用触发器拒绝更新、删除、替换，防止后续设置保存意外重开初始化。

整数设置的校验范围：视频转码并发 0–128、缓存上限 1–1048576 GB、代理并发 1–1024；Policy 码率上限 0–1048576000 kbps、同时播放数 0–1024，分类 id 必须为正整数并去重。转码依赖在用户与访客保存时使用同一个校验入口修正。时间只接受 `HH:mm`；受信任代理最多 100 项，每项必须是有效的地址或 CIDR。
