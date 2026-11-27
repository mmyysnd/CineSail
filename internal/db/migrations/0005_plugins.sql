-- 阶段 11：插件系统。
-- 插件为条目填补的资料单独保存一份：扫描按文件名与 NFO 重写条目后，再把这份资料填回空缺的字段。
ALTER TABLE items ADD COLUMN plugin_meta TEXT;

-- 向插件询问过的记录：没找到的 7 天内不再问，找到过的不重复问（完全重新扫描时清空）。
CREATE TABLE plugin_lookups (
  item_id   INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
  plugin_id TEXT NOT NULL,
  kind      TEXT NOT NULL,              -- metadata / artwork
  asked_at  INTEGER NOT NULL,
  found     INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (item_id, plugin_id, kind)
) WITHOUT ROWID;
