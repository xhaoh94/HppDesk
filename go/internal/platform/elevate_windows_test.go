//go:build windows

package platform

import (
	"testing"
	"unsafe"
)

// TestShellExecuteInfoLayout 校验 SHELLEXECUTEINFOW 的字段偏移与 Win32 定义一致。
// fMask 是 ULONG_PTR，x64 下必须 8 字节对齐，否则后续字段全部错位。
func TestShellExecuteInfoLayout(t *testing.T) {
	ptr := unsafe.Sizeof(uintptr(0))
	checks := []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"size", unsafe.Offsetof((shellExecuteInfo{}).size), 0},
		{"mask", unsafe.Offsetof((shellExecuteInfo{}).mask), ptr},
		{"window", unsafe.Offsetof((shellExecuteInfo{}).window), 2 * ptr},
		{"verb", unsafe.Offsetof((shellExecuteInfo{}).verb), 3 * ptr},
		{"file", unsafe.Offsetof((shellExecuteInfo{}).file), 4 * ptr},
		{"parameters", unsafe.Offsetof((shellExecuteInfo{}).parameters), 5 * ptr},
		{"directory", unsafe.Offsetof((shellExecuteInfo{}).directory), 6 * ptr},
		{"show", unsafe.Offsetof((shellExecuteInfo{}).show), 7 * ptr},
		{"instance", unsafe.Offsetof((shellExecuteInfo{}).instance), 8 * ptr},
		{"idList", unsafe.Offsetof((shellExecuteInfo{}).idList), 9 * ptr},
		{"class", unsafe.Offsetof((shellExecuteInfo{}).class), 10 * ptr},
		{"classKey", unsafe.Offsetof((shellExecuteInfo{}).classKey), 11 * ptr},
		{"hotKey", unsafe.Offsetof((shellExecuteInfo{}).hotKey), 12 * ptr},
		{"icon", unsafe.Offsetof((shellExecuteInfo{}).icon), 13 * ptr},
		{"process", unsafe.Offsetof((shellExecuteInfo{}).process), 14 * ptr},
		{"sizeof", unsafe.Sizeof(shellExecuteInfo{}), 15 * ptr},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s offset = %d, want %d", c.name, c.got, c.want)
		}
	}
}
