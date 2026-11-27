//go:build !linux && !darwin && !windows

package tasks

import (
	"io/fs"
	"time"
)

func accessTime(info fs.FileInfo) time.Time { return info.ModTime() }
