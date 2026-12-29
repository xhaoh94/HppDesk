//go:build !windows && (!linux || android)

package remote

import "errors"

// PowerSupported 表示被控端是否支持远程重启与关机。
func PowerSupported() bool { return false }

// PowerAction 在不支持的平台上返回错误。
func PowerAction(string) error { return errors.New("此平台不支持远程电源操作") }
