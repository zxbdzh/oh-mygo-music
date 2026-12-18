//go:build !windows && !darwin

package app

import "errors"

// systemHEIF 在非 Windows/macOS 平台没有系统解码器可用，交给 ffmpeg。
func systemHEIF(path string) ([]byte, error) {
	return nil, errors.New("no system HEIF decoder")
}
