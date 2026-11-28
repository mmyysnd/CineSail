# CineSail 技术文档

这里是 CineSail·影帆 的全部技术文档。开发阶段它们是**开发规范**（先于代码存在，约束实现）；实现完成后它们就是**技术文档**（与代码保持一致，随项目一起维护）。

## 阅读顺序

| 顺序 | 文档 | 回答什么问题 |
|---|---|---|
| 1 | [00-overview.md](00-overview.md) | 做什么、不做什么、为什么这样取舍 |
| 2 | [01-architecture.md](01-architecture.md) | 用什么技术、代码怎么组织、有哪些工程约定 |
| 3 | [02-frontend-design.md](02-frontend-design.md) | 界面长什么样、交互什么手感 |
| 4 | [03-frontend-engineering.md](03-frontend-engineering.md) | 前端怎么搭、每个页面有哪些状态 |
| 5 | [04-data-model.md](04-data-model.md) | 数据怎么存 |
| 6 | [05-api.md](05-api.md) | 前后端怎么对话 |
| 7 | [06-media-library.md](06-media-library.md) | 媒体文件怎么被认出来 |
| 8 | [07-playback.md](07-playback.md) | 视频怎么播、什么时候转码 |
| 9 | [08-operations.md](08-operations.md) | 账户安全、资源控制、自动维护 |
| 10 | [09-deployment.md](09-deployment.md) | 怎么构建、发布、部署 |
| 11 | [10-testing.md](10-testing.md) | 怎么验证做对了 |
| — | [阶段 10 实测](stage10-performance.md) · [故障演练](stage10-recovery.md) | 万级片库、起播与九路并发的真实测量，故障表逐行验收 |
| — | [阶段 12 部署实测](stage12-deployment.md) | 两种部署方式、两个架构、HTTPS、升级和回退的实测，以及尚待公开首发的检查 |
| — | [阶段 13 首发验收](stage13-acceptance.md) | 当前候选的实测、未满足的发布条件和主人如何复验 |
| — | [plugin-spec.md](plugin-spec.md) | 《CineSail 插件开发规范与接口协议》（面向插件作者，可独立阅读） |
| — | [roadmap.md](roadmap.md) | 分阶段实施计划与进度 |

## 维护约定

- **文档与实现必须一致。** 改了行为就改文档，在同一次提交里完成。
- 规范中的"必须 / 不得"是硬性要求；"建议 / 默认"可以在说明理由后调整，并把调整写回文档。
- 文档里出现的数值（阈值、时长、默认值）以文档为准；需要改动时先改文档再改代码。
- 视觉数值以 `ui-reference/` 的 CSS 为准；`02-frontend-design.md` 与原型不一致时，以原型为准并修正文档。
- 面向使用者的说明（安装、更新、备份）写在仓库根目录的 `README.md`，不写在这里。
- 插件协议的任何变更必须遵守 `plugin-spec.md` 第 3 节的版本规则，并更新其变更记录。
