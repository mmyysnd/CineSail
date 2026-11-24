//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package db

import (
	"golang.org/x/sys/unix"
	"os"
)

func lockFile(file *os.File, exclusive bool) error {
	mode := unix.LOCK_SH
	if exclusive {
		mode = unix.LOCK_EX
	}
	return unix.Flock(int(file.Fd()), mode|unix.LOCK_NB)
}
