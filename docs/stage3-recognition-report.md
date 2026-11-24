# 阶段 3 · 演示片库识别清单

核对日期：2026-11-25。已实际运行 `tools/scanreport`，以下标题、年份、季集号、版本与关联文件均来自工具输出。

这套片库使用 FFmpeg 生成的彩色测试画面、时间码与提示音。电影、剧名只是测试命名规则用的名称，里面没有这些电影或剧集的实际内容。`.strm` 文件主要指向本机测试片段；远端地址用于检查识别规则，扫描不会连接它们。

本阶段完成的是识别与扫描，没有新增后台页面。首页展示这些内容在阶段 4 实现。

## 电影：7 部、9 个版本、2 个外挂字幕

文件夹：[testdata/library/movies](../testdata/library/movies/)。没有版本标注的文件，扫描入库后会按探测到的规格生成版本名；下表保留识别时的文件名或明确标注。

| 标题 | 年份 | 版本或片源 | 字幕 | 本地图片与资料 |
|---|---:|---|---|---|
| Avatar | 2009 | 1 个本地版本；文件直接位于电影根目录 | 无 | 无 |
| Inception | 2010 | `1080p`、`HDR` 两个版本，共用一个电影条目 | `1080p`：简体中文 SRT；`HDR`：英文 ASS，带“强制”标志，位于 `Subs` 子目录 | 共用 `poster.jpg`、`fanart.jpg`；读取 `movie.nfo` 的标题、年份、简介、8.8 分、类型与演职员 |
| Arrival | 2016 | 1 个本地版本；位于混放文件夹 `Mixed` | 无 | `Arrival (2016)-poster.jpg` |
| Dune | 2021 | 1 个本地版本；与 Arrival 同在 `Mixed`，各自成片 | 无 | 无 |
| Remote HLS | 2024 | 1 个远端 HLS 链接，类型为 `hls` | 无 | 无 |
| Segmented | 2020 | 第 1 段、第 2 段；识别为同一电影的两个版本 | 无 | 无 |
| 流浪地球 | 2019 | 1 个远端文件链接，类型为 `http` | 无 | 无 |

重点核对：Inception 只形成一个条目；两份字幕分别归到正确版本；Arrival 与 Dune 不合并；两段 Segmented 保留段号，当前不连续播放。

## 剧集：4 部、6 季、8 个分集条目

文件夹：[testdata/library/series](../testdata/library/series/)。剧集、季和分集分别入库，共 18 个层级条目；其中第 1–2 集是一个文件，不拆成两个分集条目。

| 剧名 | 季 | 识别出的分集 | 核对点 |
|---|---:|---|---|
| Anime | 1 | 第 2 集；第 1000 集 `unrecognized` | `[Group][Title][02][1080p]` 正确取集号 2；无法识别的文件按规则从 1000 编号，并记一条提示 |
| Breaking Bad | 1 | 第 1–2 集 `Two-part signal` | `S01E01E02` 为一个多集文件；NFO 提供标题与集号范围 |
| Breaking Bad | 2 | 第 3 集 | 季取自 `S02` 文件夹，集取自 `03.strm` |
| Chinese Show | 2 | 第 1 集 | `第二季/第一集.strm` 正确识别中文数字 |
| Three Body（2023） | 0 | 第 1 集 `Behind` | `Specials` 归为第 0 季，即特别篇 |
| Three Body（2023） | 1 | 第 1 集 `Countdown`；第 2 集 | 第一集 NFO 提供标题与简介；第二集没有独立标题，显示时使用“第 2 集” |

Three Body 的剧集资料来自 `tvshow.nfo`，状态为已完结；剧集海报与背景分别为 `poster.jpg`、`fanart.jpg`。第 1 季使用 `season01-poster.jpg`，季名从 `season.nfo` 读取为 `First season`；特别篇继承剧集海报。

`Countdown` 关联简体中文 ASS 字幕和同名 `-thumb.jpg` 缩略图。其他没有本地缩略图的分集，由扫描阶段对本地测试片源生成截图，写到数据目录；远端片源不截图。

## 普通视频：5 个识别条目，扫描后 4 个可用

文件夹：[testdata/library/videos](../testdata/library/videos/)。普通视频保留文件名，只把下划线换成空格；一级子文件夹作为筛选标签。

| 标题 | 标签 | 片源与关联文件 | 扫描后的结果 |
|---|---|---|---|
| Broken target | 无 | 本地链接指向不存在的 `not-present.mkv` | 保留记录、标记失效，前台隐藏，并给出目标不可用提示 |
| Presentation | 无 | 本地测试片源 | 可用；没有本地图时生成缩略图 |
| Remote | 无 | 远端 `http` 链接 | 入库，不在扫描时联网探测或截图 |
| 夕阳 | Trips | 文件在 `Trips/Nested` 内；本地测试片源 | 可用；标签仍是一级文件夹 `Trips` |
| 海边 散步 | Trips | 本地测试片源；简体中文 SRT；`海边_散步-thumb.jpg` | 可用，正确关联字幕与本地缩略图 |

## 重新查看

在项目根目录的终端里运行：

```sh
go run ./tools/scanreport --kind movie --path testdata/library/movies
go run ./tools/scanreport --kind series --path testdata/library/series
go run ./tools/scanreport --kind video --path testdata/library/videos
```

工具只读媒体文件夹、输出清单，不写数据库。它展示识别结果；目标文件是否可用、实际规格与自动截图由正式扫描确认。演示目录未生成时，先运行 `bash scripts/gen-fixtures.sh --quick`。已有媒体素材会复用；不带 `--quick` 时还会补齐 4K、长片等完整测试素材。

核对以上三张表即可：电影是否合并正确，季集号与特别篇是否正确，字幕与图片是否归对位置。真实片库以后也可以用同一工具核对。
