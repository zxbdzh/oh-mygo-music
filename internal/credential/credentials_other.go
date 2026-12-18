//go:build !windows && !darwin

package credential

type platform struct{}

// 其他非 Windows/macOS 系统明确失败，不静默将秘密降级到明文文件。
func (platform) Get(string) (string, bool, error) { return "", false, ErrUnsupported }
func (platform) Set(string, string) error         { return ErrUnsupported }
func (platform) Remove(string) error              { return ErrUnsupported }
