//go:build windows && amd64

// SPDX-License-Identifier: AGPL-3.0-only
package app

import (
	"testing"

	"hppet/internal/core"
	"hppet/internal/remote"
)

func TestRemoteFilesMenuAndOption(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	tt.Resize(1120, 760)
	tt.Frame()
	a.CorePath.Set("")
	a.Elevated.Set(true)
	a.Running.Set(true)
	a.Tab.Set(remoteTab)
	a.remote.deviceTab.Set(networkDevices)
	id := "p1001"
	a.Status.Set(core.EngineStatus{Running: true, ProfileID: &id})
	a.Peers.Set([]core.PeerInfo{
		{ID: "1", Hostname: "本机", IPv4: "10.126.126.1", Cost: "local"},
		{ID: "2", Hostname: "archlinux", IPv4: "10.126.126.2", Cost: "p2p", LatMs: "12"},
		{ID: "3", Hostname: "androidphone", IPv4: "10.126.126.3", Cost: "p2p", LatMs: "20"},
	})
	linuxKey := "p1001|archlinux|10.126.126.2"
	androidKey := "p1001|androidphone|10.126.126.3"
	a.remote.devices.Set(map[string]remote.DevicePrefs{
		linuxKey:   {Platform: "linux"},
		androidKey: {Platform: "android"},
	})
	a.remote.availability.Set(map[string]string{"10.126.126.2": "可连接", "10.126.126.3": "可连接"})
	tt.Frame()
	tt.Frame()
	if err := tt.Click("设备操作 archlinux"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("传输文件") || !tt.HasText("修改设备密码") {
		t.Fatalf("Linux 设备菜单缺少传输文件: %v", tt.Texts())
	}
	tt.Click("设备操作 archlinux")
	tt.Frame()
	if err := tt.Click("设备操作 androidphone"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if tt.HasText("传输文件") {
		t.Fatalf("Android 设备不应显示传输文件: %v", tt.Texts())
	}
	tt.Click("设备操作 androidphone")
	tt.Frame()
	if err := tt.Click("本机访问"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("允许文件传输") || !a.Store.Settings.RemoteFiles {
		t.Fatalf("文件传输开关缺失或默认未开启: %v", tt.Texts())
	}
	if err := tt.Click("允许文件传输"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if a.Store.Settings.RemoteFiles || core.LoadStore(a.Store.Dir).Settings.RemoteFiles {
		t.Fatal("关闭允许文件传输后未保存")
	}
	if err := tt.Click("允许文件传输"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if !a.Store.Settings.RemoteFiles || !core.LoadStore(a.Store.Dir).Settings.RemoteFiles {
		t.Fatal("重新允许文件传输后未保存")
	}
}

func TestDefaultRemoteFilesEnabled(t *testing.T) {
	if !core.DefaultSettings().RemoteFiles {
		t.Fatal("默认应允许文件传输")
	}
}
