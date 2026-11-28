ALTER TABLE search_hits RENAME TO search_hits_legacy;

CREATE TABLE search_hits (
  item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE,
  hit_at  INTEGER NOT NULL,
  hits    INTEGER NOT NULL CHECK(hits > 0),
  PRIMARY KEY (item_id, hit_at)
) WITHOUT ROWID;
CREATE INDEX idx_search_hits_time ON search_hits(hit_at);

INSERT INTO search_hits(item_id, hit_at, hits)
  SELECT item_id, last_hit_at, 1 FROM search_hits_legacy
  WHERE hits > 0 AND last_hit_at BETWEEN unixepoch('now', '-30 days') AND unixepoch();
DROP TABLE search_hits_legacy;
