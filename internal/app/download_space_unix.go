//go:build linux || darwin

package app

import "golang.org/x/sys/unix"

func diskAvailable(dir string) (uint64, bool) {
	var fs unix.Statfs_t
	if dir == "" || unix.Statfs(dir, &fs) != nil {
		return 0, false
	}
	return uint64(fs.Bavail) * uint64(fs.Bsize), true
}
