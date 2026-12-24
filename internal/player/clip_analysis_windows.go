package player

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

// 路径可能在映射的网盘上，不能仅靠拒绝 UNC 来判断。
func localClipDrive(path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	drive := filepath.VolumeName(abs)
	if len(drive) != 2 || drive[1] != ':' {
		return false
	}
	root, err := windows.UTF16PtrFromString(drive + `\`)
	if err != nil {
		return false
	}
	switch windows.GetDriveType(root) {
	case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE, windows.DRIVE_CDROM, windows.DRIVE_RAMDISK:
		return true
	default:
		return false
	}
}
