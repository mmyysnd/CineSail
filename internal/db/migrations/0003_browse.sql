-- 阶段 4：前台浏览。
-- 类型在条目里的先后顺序：排在第一个的是主要类型，卡片上只显示它。
ALTER TABLE item_genres ADD COLUMN position INTEGER NOT NULL DEFAULT 0;
