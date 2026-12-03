-- 管理员的播放设置从这一版起生效（此前保存着但不起作用，管理员一律按"全部允许、不限制"处理）。
-- 升级时把现有管理员的六项播放设置写成这份"全部允许、不限制"，升级前后他们能做的事不变；
-- 保存着的可见分类原样保留（对管理员不起作用，改回普通用户时沿用）。
UPDATE users
SET policy = json_set(
  CASE
    WHEN NOT json_valid(policy) THEN '{"libraries":"all"}'
    WHEN json_type(policy) <> 'object' THEN '{"libraries":"all"}'
    ELSE policy
  END,
  '$.remux', json('true'),
  '$.audioTranscode', json('true'),
  '$.videoTranscode', json('true'),
  '$.proxy', json('true'),
  '$.maxBitrateKbps', 0,
  '$.maxStreams', 0
)
WHERE role = 'admin';
