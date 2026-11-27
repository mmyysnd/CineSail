//go:build !windows

package sysinfo

import "golang.org/x/sys/unix"

// DiskFree 返回 path 所在磁盘上当前账户还能使用的字节数。
func DiskFree(path string) (uint64, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(path, &stat); err != nil {
		return 0, err
	}
	return uint64(stat.Bavail) * uint64(stat.Bsize), nil
}
