//go:build windows

package platform

import (
	"testing"
	"unsafe"
)

// TestShellExecuteInfoLayout 校验 SHELLEXECUTEINFOW 的字段偏移与 Win32 定义一致。
// Shellapi.h 中 cbSize 和 fMask 都是 32 位字段，随后才是按 8 字节对齐的指针字段。
func TestShellExecuteInfoLayout(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("SHELLEXECUTEINFOW layout test covers 64-bit Windows")
	}
	checks := []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"size", unsafe.Offsetof((shellExecuteInfo{}).size), 0},
		{"mask", unsafe.Offsetof((shellExecuteInfo{}).mask), 4},
		{"window", unsafe.Offsetof((shellExecuteInfo{}).window), 8},
		{"verb", unsafe.Offsetof((shellExecuteInfo{}).verb), 16},
		{"file", unsafe.Offsetof((shellExecuteInfo{}).file), 24},
		{"parameters", unsafe.Offsetof((shellExecuteInfo{}).parameters), 32},
		{"directory", unsafe.Offsetof((shellExecuteInfo{}).directory), 40},
		{"show", unsafe.Offsetof((shellExecuteInfo{}).show), 48},
		{"instance", unsafe.Offsetof((shellExecuteInfo{}).instance), 56},
		{"idList", unsafe.Offsetof((shellExecuteInfo{}).idList), 64},
		{"class", unsafe.Offsetof((shellExecuteInfo{}).class), 72},
		{"classKey", unsafe.Offsetof((shellExecuteInfo{}).classKey), 80},
		{"hotKey", unsafe.Offsetof((shellExecuteInfo{}).hotKey), 88},
		{"icon", unsafe.Offsetof((shellExecuteInfo{}).icon), 96},
		{"process", unsafe.Offsetof((shellExecuteInfo{}).process), 104},
		{"sizeof", unsafe.Sizeof(shellExecuteInfo{}), 112},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s offset = %d, want %d", c.name, c.got, c.want)
		}
	}
}
