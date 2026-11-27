# 阶段 10 · 故障验收与恢复演练

2026-11-28。仅在一次性数据目录、生成的影片和隔离的 Linux 容器上制造故障，没有卸载真实磁盘，没有改动媒体原件。

## 直接试一次

在项目根目录运行 `bash scripts/verify-stage10.sh`（PowerShell：`& "C:\Program Files\Git\bin\bash.exe" scripts/verify-stage10.sh`）。打开终端给出的地址，用它显示的管理员账户登录，在「恢复演练」播放《归航》。**只把终端指定的测试副本中的 `online` 改名为 `offline`**。等页面提示读不到影片，再改回 `online`，留在播放页，不点重试。空间与媒体恢复检查最长间隔约 30 秒。按 Ctrl+C 结束。不要改真实媒体的位置。

浏览器实测：没有安装 FFmpeg 的测试容器，数据盘与缓存盘分别只剩 176 MiB、64 MiB。概览顶部同时出现三条准确的提示；直接播放仍能出画面。播放中移走合成片所在目录，看到 `source_missing` 和「重试 / 返回详情」；接回后**没有点击任何按钮**，播放时间继续推进。释放测试数据盘空间后，概览只剩两条仍然有效的提示，最近活动里能看到这次失败。

## 故障表逐项核对

以下测试名可在仓库根目录用 `go test ./... -run 测试名 -count=1` 单独重跑。涉及真实 FFmpeg 的项目需要在 PATH 中有 `ffmpeg`、`ffprobe`，完整检查与合成素材的生成方法见 `10-testing.md`。

| `08-operations.md` 第 7 节 | 验证与结果 |
|---|---|
| 找不到 FFmpeg | 上述浏览器演练；`TestStartOutcomes` 验证需要处理才返回 `ffmpeg_missing`；`TestMissingToolsAndUnfinishedProbeRecovery` 验证跳过探测/缩略图，装好后可补做。 |
| 版本低于 6.1 | `TestFFmpegMinimumIsAdvisory` 覆盖 5.x、6.0、6.1 和未知版本；这个判定只用于「关于」的升级提醒，不参与播放决策。没有在用户机器安装旧版。 |
| 转码进程异常退出 | `TestHardwareFailureRestartsJobInSoftware` 故意让硬件编码失败，真实 FFmpeg 回软件后出分段；`TestSoftwareFailureDoesNotEndOtherPlayback` 让软件编码也失败，这一路报 `transcode_failed`，另一路仍能出片。`TestTailRedactsAddressesAndBoundsMemory` 验证只留最后 64 KiB 并隐去敏感地址。`TestPartialFragmentWaitsForMuxerConfirmation` 验证半写的分段不能发送。 |
| 硬件加速不可用 | `TestHardwareSelectionAndCircuitBreaker` 覆盖没有可用硬件、软件回退与连续失败保护；九路实测中明确使用了软件编码。 |
| 本地媒体未挂载 | 浏览器完成断开和恢复；`TestEmptyRootProtectsRecordsAndNonEmptyRootMarksMissingThenRestores`、`TestUnavailableMountWithLocalSTRMPreservesMedia` 验证不清除记录；`TestMissingSourceAndReadOnlyRecovery` 验证直接文件及本地 `.strm` 的只读恢复。 |
| 远端地址失效 | `TestStartRemote`、`TestProxyOnlyForwardsTheSessionTarget` 使用本地测试上游，返回 `source_unreachable`；不会改成访问客户端指定的地址。 |
| 文件监听用尽/不可用 | `TestPausedScanStopsAndWatchWarningRecovers` 注入监听不可用，确认仍能手动扫描、告警不重复、恢复后清除。Linux 调高 `fs.inotify.max_user_watches` 的命令见 `09-deployment.md`；未修改真实机器的限额。 |
| 数据库繁忙 | `TestBlockedDatabaseReturnsRetryableBusy` 占住唯一写连接，验证 503 与原因；`TestExternalWriterLockIsBusy` 覆盖独立写锁，`TestWriteQueueTimesOutWithoutTruncatingTransactions` 验证已执行的事务不会被误杀。客户端单测确认只重试一次、不会重复备份。 |
| 数据库损坏 | `TestCorruptionRecommendsVerifiedBackupAndNeverStartsOver`、`TestInterruptedRestoreCannotReopenSetup` 验证损坏、空文件及遗留恢复文件都不会打开初始化；不覆盖原件，给出可用备份与命令。 |
| 数据库比程序新 | `TestCorruptionAndFutureSchemaAreRejected`：拒绝运行，不执行迁移。 |
| 迁移失败 | `TestMigrationFailureRollsBackAndKeepsBackup`：回滚、保留 `pre-migrate`；历史 v1、v2、v3 升级与原记录保留也有测试。 |
| 磁盘写满 | 用两块有限容量的内存盘在真实概览核对提示，不填主人的盘。`TestDataPressurePausesAndResumesScans`、`TestLowDiskBackupResumesOnceWithoutBusyPollingOrDuplicateActivity` 与 `TestDiskPressureAndPaths` 验证分别暂停、恢复、告警与直接播放不受影响。 |
| 端口占用 | `TestStartupFailureIsActionable`：显示冲突端口与更改参数，未开始扫描或转码。 |
| 数据目录不可写 | Linux 无特权用户对只读挂载运行，退出码 1，日志列出实际目录、需要读写权限和只读文件系统原因。`TestStartupFailureIsActionable` 另覆盖无效目录。 |
| 插件超时或异常 | 属于阶段 11。阶段 10 没有插件宿主，未运行、未计入通过。 |
| 插件包损坏或不兼容 | 同属阶段 11 的安装与升级验收；没有提前开放上传接口。 |
| 程序被强制终止 | `TestCrashRestartBackupRestore` 真正终止并重启独立服务，已提交的数据保留，孤立转码目录清除，扫描恢复到空闲；长版观察到停机期间新增影片入库、第 5 分钟补跑维护。 |
| 正常 SIGTERM | 无特权 Linux 容器实际验证停止再启动；`TestCloseFlushesPendingPosition`、`TestRunningProcessStopsAndClosesHandles` 与 `TestShutdownDeadlineIncludesDeferredCleanup` 核对末次进度、进程句柄以及包含清理在内的 10 秒总时限。 |

## 再做备份恢复演练

`go test -count=1 -run TestCrashRestartBackupRestore ./cmd/cinesail` 会建独立临时站点、用命令行在线备份、改动数据并模拟强制终止，验证不允许在线恢复；停服恢复后再次启动并确认旧设置回来了。要真正等到启动补扫和过期任务补跑，用 Git Bash 运行：

```bash
CINESAIL_RECOVERY_DRILL=1 go test -v -count=1 -timeout 8m -run TestCrashRestartBackupRestore ./cmd/cinesail
```

Windows 本机的完整演练用时 301.77 秒。实际站点恢复仍需**先停服**；演练不会触碰现有站点。24 小时循环保留给阶段 13 的最终程序。
