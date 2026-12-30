//go:build windows && amd64

package app

import "testing"

func TestElevationWarningBanner(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	a.Elevated.Set(false)
	a.startupDone = false
	tt.Frame()
	if tt.HasText("当前没有管理员权限，创建虚拟网卡（TUN）会失败。") || tt.HasText("以管理员身份重启") {
		t.Fatal("Windows 普通权限界面不应显示提权重启提示", tt.Texts())
	}
	a.Elevated.Set(true)
	tt.Frame()
	if tt.HasText("当前没有管理员权限，创建虚拟网卡（TUN）会失败。") || tt.HasText("以管理员身份重启") {
		t.Fatal("Windows 界面不应显示提权重启提示", tt.Texts())
	}
}
