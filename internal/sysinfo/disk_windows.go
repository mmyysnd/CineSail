package sysinfo

import "golang.org/x/sys/windows"

// DiskFree 返回 path 所在磁盘上当前账户还能使用的字节数。
func DiskFree(path string) (uint64, error) {
	volume, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var free uint64
	err = windows.GetDiskFreeSpaceEx(volume, &free, nil, nil)
	return free, err
}
