//go:build !windows && (!linux || android)

package remote

import "errors"

// KeepAwakeSupported 表示被控端是否支持保持唤醒。
func KeepAwakeSupported() bool { return false }

// PreventSleep 在不支持的平台上返回错误。
func PreventSleep() (func(), error) { return nil, errors.New("此平台不支持保持唤醒") }
