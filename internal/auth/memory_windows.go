//go:build windows

package auth

import (
	"sync"
	"syscall"
	"unsafe"
)

var memoryOnce sync.Once
var memoryIsLow bool

func lowMemory() bool {
	memoryOnce.Do(func() {
		var kilobytes uint64
		proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetPhysicallyInstalledSystemMemory")
		if err := proc.Find(); err != nil {
			return
		}
		ok, _, _ := proc.Call(uintptr(unsafe.Pointer(&kilobytes)))
		memoryIsLow = ok != 0 && kilobytes > 0 && kilobytes <= 1024*1024
	})
	return memoryIsLow
}
