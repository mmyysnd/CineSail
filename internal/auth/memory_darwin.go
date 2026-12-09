//go:build darwin

package auth

import (
	"encoding/binary"
	"syscall"
)

func detectLowMemory() bool {
	// macOS 的 amd64 与 arm64 都是小端；Sysctl 可能去掉末尾一个 NUL。
	value, err := syscall.Sysctl("hw.memsize")
	if err != nil || len(value) < 7 || len(value) > 8 {
		return false
	}
	var bytes [8]byte
	copy(bytes[:], value)
	total := binary.LittleEndian.Uint64(bytes[:])
	return total > 0 && total <= 1024*1024*1024
}
