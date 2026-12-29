//go:build !(amd64 && (windows || (linux && !android))) && !android

package remote

import "errors"

// SaveSystemPassword 在不支持本机凭据加密的平台返回错误。
func (i LoginInfo) SaveSystemPassword(string, []byte) error {
	return errors.New("此平台不支持保存系统密码")
}

// SystemPassword 在不支持的平台总是没有已保存的系统密码。
func (i LoginInfo) SystemPassword(string) []byte { return nil }

// HasSystemPassword 在不支持的平台总是返回假。
func HasSystemPassword(string) bool { return false }

// ForgetSystemPassword 在不支持的平台返回错误。
func ForgetSystemPassword(string) error { return errors.New("此平台不支持保存系统密码") }

// UpdateSystemPassword 在不支持的平台返回错误。
func UpdateSystemPassword(string, []byte) error {
	return errors.New("此平台不支持保存系统密码")
}

// SetSystemPassword 在不支持的平台返回错误。
func SetSystemPassword(string, []byte) error {
	return errors.New("此平台不支持保存系统密码")
}
