CREATE TABLE media_files_new (
  id             INTEGER PRIMARY KEY,
  item_id        INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,  -- 电影 / 分集 / 普通视频
  path           TEXT NOT NULL,          -- 视频文件或 .strm 文件的绝对路径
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

CREATE TABLE subtitles_new (                 -- 外挂字幕（内嵌字幕记录在 media_files.streams 里）
  id            INTEGER PRIMARY KEY,
  media_file_id INTEGER NOT NULL REFERENCES media_files_new(id) ON DELETE CASCADE,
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

INSERT INTO media_files_new SELECT * FROM media_files;
INSERT INTO subtitles_new SELECT * FROM subtitles;
DROP TABLE subtitles;
DROP TABLE media_files;
ALTER TABLE media_files_new RENAME TO media_files;
ALTER TABLE subtitles_new RENAME TO subtitles;
ALTER TABLE media_files ADD COLUMN mtime_ns INTEGER NOT NULL DEFAULT 0;
ALTER TABLE media_files ADD COLUMN target_size INTEGER NOT NULL DEFAULT 0;
ALTER TABLE media_files ADD COLUMN target_mtime_ns INTEGER NOT NULL DEFAULT 0;
ALTER TABLE items ADD COLUMN scan_signature TEXT NOT NULL DEFAULT '';
ALTER TABLE items ADD COLUMN art_signature TEXT NOT NULL DEFAULT '';
ALTER TABLE items ADD COLUMN thumb_attempt TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX idx_media_files_identity ON media_files(item_id,path);
CREATE INDEX idx_media_files_path ON media_files(path);
CREATE INDEX idx_media_files_item ON media_files(item_id);
CREATE INDEX idx_media_files_fp ON media_files(fingerprint);
CREATE TABLE scan_inventory (
 library_id INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
 root TEXT NOT NULL,
 path TEXT NOT NULL,
 size INTEGER NOT NULL,
 mtime_ns INTEGER NOT NULL,
 fingerprint TEXT NOT NULL DEFAULT '',
 data BLOB,
 PRIMARY KEY(library_id,root,path)
) WITHOUT ROWID;
