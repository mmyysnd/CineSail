//go:build windows

package sysinfo

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32                 = windows.NewLazySystemDLL("kernel32.dll")
	procGetSystemTimes       = kernel32.NewProc("GetSystemTimes")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
)

// memoryStatusEx 对应 Win32 的 MEMORYSTATUSEX。
type memoryStatusEx struct {
	length               uint32
	memoryLoad           uint32
	totalPhys            uint64
	availPhys            uint64
	totalPageFile        uint64
	availPageFile        uint64
	totalVirtual         uint64
	availVirtual         uint64
	availExtendedVirtual uint64
}

func readCounters() counters {
	var c counters
	readCPU(&c)
	readMemory(&c)
	readNetwork(&c)
	return c
}

func filetime(t windows.Filetime) uint64 {
	return uint64(t.HighDateTime)<<32 | uint64(t.LowDateTime)
}

// readCPU 用 GetSystemTimes：内核时间里包含空闲时间。
func readCPU(c *counters) {
	if procGetSystemTimes.Find() != nil {
		return
	}
	var idle, kernel, user windows.Filetime
	ok, _, _ := procGetSystemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
	if ok == 0 {
		return
	}
	total := filetime(kernel) + filetime(user)
	if spare := filetime(idle); spare <= total {
		c.cpuBusy, c.cpuTotal, c.hasCPU = total-spare, total, true
	}
}

func readMemory(c *counters) {
	if procGlobalMemoryStatusEx.Find() != nil {
		return
	}
	status := memoryStatusEx{}
	status.length = uint32(unsafe.Sizeof(status))
	ok, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&status)))
	if ok == 0 || status.totalPhys == 0 || status.availPhys > status.totalPhys {
		return
	}
	c.memoryTotal, c.memoryUsed, c.hasMemory = status.totalPhys, status.totalPhys-status.availPhys, true
}

// connectorPresent 是 MIB_IF_ROW2 里 InterfaceAndOperStatusFlags 的一位：这是一块带接口的实体网卡。
const connectorPresent = 1 << 2

// readNetwork 把各实体网卡累计发出的字节数加起来。虚拟网卡与过滤驱动各有一行重复的计数，不算在内。
func readNetwork(c *counters) {
	var table *windows.MibIfTable2
	if err := windows.GetIfTable2Ex(windows.MibIfTableNormal, &table); err != nil || table == nil {
		return
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	rows := unsafe.Slice(&table.Table[0], table.NumEntries)
	var sent uint64
	for i := range rows {
		row := &rows[i]
		if row.Type == windows.IF_TYPE_SOFTWARE_LOOPBACK || row.InterfaceAndOperStatusFlags&connectorPresent == 0 {
			continue
		}
		sent += row.OutOctets
	}
	c.sent, c.hasNetwork = sent, true
}
