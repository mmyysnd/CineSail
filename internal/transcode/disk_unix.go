//go:build !windows

package transcode

import (
	"golang.org/x/sys/unix"
	"os"
)

func pendingFile(error) bool { return false }

func openSegment(path string) (*os.File, error) { return os.Open(path) }

func diskFree(path string) (uint64, error) {
	var stat unix.Statfs_t
	err := unix.Statfs(path, &stat)
	return uint64(stat.Bavail) * uint64(stat.Bsize), err
}
