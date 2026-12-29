package app

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

func diskAvailable(dir string) (uint64, bool) {
	// 不为悬停访问 UNC 或映射的远程共享。
	vol := filepath.VolumeName(dir)
	if len(vol) != 2 || !filepath.IsAbs(dir) {
		return 0, false
	}
	root, err := windows.UTF16PtrFromString(vol + "\\")
	if err != nil || windows.GetDriveType(root) != windows.DRIVE_FIXED {
		return 0, false
	}
	path, err := windows.UTF16PtrFromString(dir)
	var n uint64
	if err != nil || windows.GetDiskFreeSpaceEx(path, &n, nil, nil) != nil {
		return 0, false
	}
	return n, true
}
