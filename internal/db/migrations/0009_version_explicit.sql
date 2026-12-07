-- 记录该文件的版本名是否来自文件名里的明确版本标注（或分段标记、插件识别），
-- 用于详情页区分"单文件打了版本标签（展示版本卡片）"和"单文件未打标签（展示简洁的媒体信息）"。
-- 升级前已入库的记录默认为 0，下次扫描后按新规则自动补齐。
ALTER TABLE media_files ADD COLUMN version_explicit INTEGER NOT NULL DEFAULT 0;
