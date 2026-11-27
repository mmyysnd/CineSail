//go:build linux

package sysinfo

import (
	"os"
	"strconv"
	"strings"
)

func readCounters() counters {
	var c counters
	readCPU(&c)
	readMemory(&c)
	readNetwork(&c)
	return c
}

// readCPU 读 /proc/stat 的第一行：各项累计的处理器时间。
func readCPU(c *counters) {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return
	}
	line, _, _ := strings.Cut(string(data), "\n")
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return
	}
	var total, idle uint64
	for i, field := range fields[1:] {
		// 只算到 steal：后面的 guest 时间已经包含在 user 里。
		if i >= 8 {
			break
		}
		value, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			return
		}
		total += value
		// 第 4、5 项是空闲与等待磁盘。
		if i == 3 || i == 4 {
			idle += value
		}
	}
	c.cpuBusy, c.cpuTotal, c.hasCPU = total-idle, total, true
}

// readMemory 读 /proc/meminfo；容器设了内存上限时，以容器的上限与用量为准。
func readMemory(c *counters) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return
	}
	values := map[string]uint64{}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			if value, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
				values[strings.TrimSuffix(fields[0], ":")] = value * 1024
			}
		}
	}
	total, available := values["MemTotal"], values["MemAvailable"]
	if total == 0 || available > total {
		return
	}
	c.memoryTotal, c.memoryUsed, c.hasMemory = total, total-available, true
	for _, group := range [][2]string{
		{"/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory.current"},
		{"/sys/fs/cgroup/memory/memory.limit_in_bytes", "/sys/fs/cgroup/memory/memory.usage_in_bytes"},
	} {
		limit, ok := readNumber(group[0])
		if !ok || limit == 0 || limit >= total {
			continue
		}
		if used, ok := readNumber(group[1]); ok {
			c.memoryTotal, c.memoryUsed = limit, min(used, limit)
			return
		}
	}
}

func readNumber(path string) (uint64, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	value, err := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
	return value, err == nil
}

// readNetwork 读 /proc/net/dev 里各网卡累计发出的字节数。
// 有实体网卡时只算实体网卡（网桥、虚拟网卡上的流量最终也从实体网卡出去，再算一遍就重复了）；
// 容器里没有实体网卡，这时算除回环以外的全部。
func readNetwork(c *counters) {
	data, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return
	}
	var physical, all uint64
	var hasPhysical, found bool
	for _, line := range strings.Split(string(data), "\n") {
		name, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		fields := strings.Fields(rest)
		if name == "lo" || len(fields) < 9 {
			continue
		}
		sent, err := strconv.ParseUint(fields[8], 10, 64)
		if err != nil {
			continue
		}
		found = true
		all += sent
		if _, err := os.Stat("/sys/class/net/" + name + "/device"); err == nil {
			hasPhysical = true
			physical += sent
		}
	}
	if !found {
		return
	}
	c.sent, c.hasNetwork = all, true
	if hasPhysical {
		c.sent = physical
	}
}
