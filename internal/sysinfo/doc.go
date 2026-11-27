// Package sysinfo 负责 CPU、内存、上行速率与磁盘空间的读取。
//
// 采样只在有人查看后台概览时进行（见 Sampler），平时不占任何资源。
package sysinfo
