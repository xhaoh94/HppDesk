//go:build windows && !amd64

package core

// startPlatformKernel 在非 amd64 Windows 上不使用提权助手。
func (e *Engine) startPlatformKernel(*Profile, []string, bool) (bool, error) {
	return false, nil
}
