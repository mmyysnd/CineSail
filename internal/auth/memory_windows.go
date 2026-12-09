//go:build windows

package auth

import (
	"syscall"
	"unsafe"
)

func detectLowMemory() bool {
	var kilobytes uint64
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetPhysicallyInstalledSystemMemory")
	if err := proc.Find(); err != nil {
		return false
	}
	ok, _, _ := proc.Call(uintptr(unsafe.Pointer(&kilobytes)))
	return ok != 0 && kilobytes > 0 && kilobytes <= 1024*1024
}
