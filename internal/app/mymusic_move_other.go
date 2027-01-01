//go:build !windows && !linux && !darwin

package app

import "os"

// 其他平台缺少统一的排他重命名接口，保留原有的不覆盖保护。
func mmMoveNew(from, to string) error {
	if err := os.Link(from, to); err != nil {
		return err
	}
	return os.Remove(from)
}
