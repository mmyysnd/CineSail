CREATE TABLE settings (
  key        TEXT PRIMARY KEY,     -- 见第 3 节
  value      TEXT NOT NULL,        -- JSON
  updated_at INTEGER NOT NULL
);

-- Initialization is one-way, including accidental writes from later features.
CREATE TRIGGER setup_marker_update BEFORE UPDATE ON settings
WHEN OLD.key = 'setup.completed_at'
BEGIN SELECT RAISE(ABORT, 'setup completed marker is immutable'); END;
CREATE TRIGGER setup_marker_delete BEFORE DELETE ON settings
WHEN OLD.key = 'setup.completed_at'
BEGIN SELECT RAISE(ABORT, 'setup completed marker is immutable'); END;
CREATE TRIGGER setup_marker_replace BEFORE INSERT ON settings
WHEN NEW.key = 'setup.completed_at' AND EXISTS (SELECT 1 FROM settings WHERE key = 'setup.completed_at')
BEGIN SELECT RAISE(ABORT, 'setup completed marker is immutable'); END;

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
  is_uhd         INTEGER NOT NULL DEFAULT 0,   -- 任一版本达到 4K
  child_count    INTEGER NOT NULL DEFAULT 0,   -- 剧集=集数，季=集数
  season_count   INTEGER NOT NULL DEFAULT 0,   -- 剧集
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

CREATE TABLE media_files (
  id             INTEGER PRIMARY KEY,
  item_id        INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,  -- 电影 / 分集 / 普通视频
  path           TEXT NOT NULL UNIQUE,   -- 视频文件或 .strm 文件的绝对路径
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
  probed_at      INTEGER,                -- NULL = 尚未探测
  probe_error    TEXT,
  added_at       INTEGER NOT NULL,
  missing_since  INTEGER
);
CREATE INDEX idx_media_files_item ON media_files(item_id);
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

CREATE TABLE search_hits (              -- "大家在搜"
  item_id     INTEGER PRIMARY KEY REFERENCES items(id) ON DELETE CASCADE,
  hits        INTEGER NOT NULL DEFAULT 0,
  last_hit_at INTEGER NOT NULL
);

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
