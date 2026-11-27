//go:build !linux && !windows

package sysinfo

// 其他系统上暂不读取系统状态：概览里对应的指标显示为空。
func readCounters() counters { return counters{} }
