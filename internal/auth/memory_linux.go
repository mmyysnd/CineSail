//go:build linux

package auth

import (
	"os"
	"strconv"
	"strings"
)

func detectLowMemory() bool {
	var low bool
	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[0] == "MemTotal:" {
				amount, _ := strconv.ParseUint(fields[1], 10, 64)
				low = amount > 0 && amount <= 1024*1024
				break
			}
		}
	}
	// Docker 的可用内存可能比宿主机少，采用更保守的容器上限。
	for _, path := range []string{"/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"} {
		if data, err := os.ReadFile(path); err == nil {
			amount, _ := strconv.ParseUint(strings.TrimSpace(string(data)), 10, 64)
			if amount > 0 && amount <= 1024*1024*1024 {
				low = true
			}
		}
	}
	return low
}
