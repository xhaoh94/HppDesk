//go:build !windows

package platform

// HandleCoreHelperMaintenance 仅在 Windows 上提供组网内核提权助手维护。
func HandleCoreHelperMaintenance(string) bool { return false }
