//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"image/png"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"hppet/internal/remote"
)

func TestScreenWindows(t *testing.T) {
	v := newViewer(remote.Command{Route: "直连", Target: remote.Peer{Name: "客厅电脑", IP: "192.168.1.11"}, Quality: remote.Presets[1]})
	v.present(picture{w: 4, h: 2, buf: []byte{199, 204, 215, 207, 217, 229, 224, 198, 144, 126, 150, 136}})
	v.perf.Set(remote.VideoStats{Width: 1618, Height: 960, RTT: .55, FPS: 60, Mbps: 1.5, Decoder: "D3D11"})
	v.screenRequests = make(chan remote.Message, 2)
	v.clipEnabled.Set(true)
	v.enabled.Set(true)
	list := &remote.DisplayList{CanExtend: true, Modes: []remote.ScreenMode{{1600, 900}, {1920, 1080}, {2560, 1440}}, Screens: []remote.Screen{
		{ID: 2, Name: "显示器 2", Width: 1920, Height: 1080, Primary: true},
		{ID: 7, Name: "显示器 7", Width: 2560, Height: 1440},
	}}
	v.displays.Set(list)
	tt := ui.NewTester(v.view, 1100, 650)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("切换工具栏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	snapshot := func(name string) {
		t.Helper()
		if path := os.Getenv("HPPET_SCREEN_SHOT"); path != "" {
			f, err := os.Create(path + name + ".png")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err = png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		}
	}
	snapshot("toolbar")
	if err := tt.Click("屏幕与窗口"); err != nil {
		t.Fatal(err)
	}
	snapshot("screens")
	if err := tt.Click("新窗口打开 屏幕 2"); err != nil {
		t.Fatal(err)
	}
	if len(v.screenRequests) != 1 {
		t.Fatal("副屏没有发出请求")
	}
	if msg := <-v.screenRequests; msg.Type != "screen-offer" || msg.ScreenID != 7 || msg.Extend {
		t.Fatal("副屏请求错误")
	}
	v.screenPending.Set(false)
	v.openScreens.Set(map[uint32]bool{7: true})
	tt.Frame()
	if !tt.HasText("切换窗口") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("新增虚拟桌面"); err != nil {
		t.Fatal(err)
	}
	if len(v.screenRequests) != 1 {
		t.Fatal("虚拟屏没有发出请求")
	}
	if msg := <-v.screenRequests; msg.Type != "screen-offer" || msg.ScreenID != 0 || !msg.Extend || msg.Width != 1920 || msg.Height != 1080 {
		t.Fatal("扩展请求错误", msg)
	}
	// 虚拟桌面行可单独设置分辨率并移除。
	v.screenPending.Set(false)
	v.openScreens.Set(map[uint32]bool{})
	v.displays.Set(&remote.DisplayList{CanExtend: true, Modes: []remote.ScreenMode{{1600, 900}, {1920, 1080}, {2560, 1440}}, Screens: []remote.Screen{
		{ID: 2, Name: "显示器 2", Width: 1920, Height: 1080, Primary: true},
		{ID: 8, Name: "虚拟桌面 1", Width: 1920, Height: 1080, Virtual: true, Managed: true, CanRemove: true},
	}})
	tt.Frame()
	if !tt.HasText("虚拟桌面 1") || !tt.HasText("分辨率") || !tt.HasText("移除") {
		t.Fatal("虚拟桌面操作入口未显示", tt.Texts())
	}
	if err := tt.Click("分辨率 虚拟桌面 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	snapshot("screen-resolution")
	if !tt.HasText("自适应") {
		t.Fatal("分辨率选择缺少自适应", tt.Texts())
	}
	if err := tt.Click("自适应"); err != nil {
		t.Fatal(err)
	}
	if len(v.screenRequests) != 1 {
		t.Fatal("自适应分辨率没有发出请求")
	}
	ctrl := controllerScreenMode()
	wantAdaptive := remote.AdaptiveScreenMode(v.displays.Peek().Modes, ctrl.Width, ctrl.Height)
	if msg := <-v.screenRequests; msg.Type != "virtual-resize" || msg.ScreenID != 8 || msg.Width != wantAdaptive.Width || msg.Height != wantAdaptive.Height {
		t.Fatal("自适应分辨率请求错误", msg, wantAdaptive)
	}
	v.screenPending.Set(false)
	v.virtualResize.Set(0)
	tt.Frame()
	if err := tt.Click("分辨率 虚拟桌面 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("2560 × 1440"); err != nil {
		t.Fatal(err)
	}
	if len(v.screenRequests) != 1 {
		t.Fatal("分辨率调整没有发出请求")
	}
	if msg := <-v.screenRequests; msg.Type != "virtual-resize" || msg.ScreenID != 8 || msg.Width != 2560 || msg.Height != 1440 {
		t.Fatal("分辨率调整请求错误", msg)
	}
	v.screenPending.Set(false)
	v.virtualResize.Set(0)
	tt.Frame()
	if err := tt.Click("移除 虚拟桌面 1"); err != nil {
		t.Fatal(err)
	}
	if msg := <-v.screenRequests; msg.Type != "virtual-remove" || msg.ScreenID != 8 {
		t.Fatal("移除虚拟桌面请求错误", msg)
	}
	v.enabled.Set(false)
	v.screenPending.Set(false)
	tt.Frame()
	if tt.HasText("新增虚拟桌面") {
		t.Fatal("仅观看时不能新增虚拟桌面")
	}
	v.menu.Set("")
	tt.Resize(760, 465)
	tt.Frame()
	if err := tt.Click("切换连接统计"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("直连") || !tt.HasText("帧率") {
		t.Fatal("展开性能面板后缺少完整统计")
	}
	if err := tt.Click("切换连接统计"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("直连") || tt.HasText("码率") || tt.HasText("帧率") || tt.HasText("延迟") || !tt.HasText("60 FPS") || !tt.HasText("<1 ms") {
		t.Fatal("折叠后应只显示帧率与延迟读数")
	}
	snapshot("compact")
}

func TestDisplayList(t *testing.T) {
	screen := remote.Screen{ID: 2, Name: "display", Width: 1920, Height: 1080, Primary: true}
	d := &remote.DisplayList{Screens: []remote.Screen{screen}}
	if !d.Valid() {
		t.Fatal("无效主屏")
	}
	d.Screens = append(d.Screens, screen)
	d.Screens[1].Primary = false
	if d.Valid() {
		t.Fatal("不允许重复 ID")
	}
	d.Screens[1].ID = 3
	if !d.Valid() {
		t.Fatal("无效副屏")
	}
}

func TestLocalDisplays(t *testing.T) {
	if os.Getenv("HPPET_TEST_OUTPUTS") != "1" {
		t.Skip("requires local desktop")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	screens := localScreens()
	t.Log("outputs", screens, "extend", canExtend())
	if len(screens) == 0 || !screens[0].Primary {
		t.Fatal("未检测到主屏幕")
	}
}

func TestMultipleVirtualExtensions(t *testing.T) {
	if os.Getenv("HPPET_TEST_EXTENSION") != "1" {
		t.Skip("requires opt-in to temporarily attach virtual outputs")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	before := localScreens()
	if len(before) == 0 || !canExtend() {
		t.Skip("没有可用的虚拟屏幕接口")
	}
	first, err := createExtension(1920, 1080)
	if err != nil {
		t.Fatal(err)
	}
	second, err := createExtension(2560, 1440)
	if err != nil {
		_ = first.remove()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := second.remove(); err != nil {
			t.Error(err)
		}
		if err := first.remove(); err != nil {
			t.Error(err)
		}
	})
	screens := localScreens()
	if !hasScreen(screens, first.screen.ID) || !hasScreen(screens, second.screen.ID) || len(screens) != len(before)+2 {
		t.Fatalf("未同时创建两个虚拟桌面: %+v", screens)
	}
	for _, s := range screens {
		if s.ID == second.screen.ID && (s.Width != 2560 || s.Height != 1440 || !s.Virtual) {
			t.Fatalf("第二个虚拟桌面分辨率错误: %+v", s)
		}
	}
	if second.resize == nil {
		t.Fatal("虚拟桌面不支持调整分辨率")
	}
	resized, err := second.resize(1600, 900)
	if err != nil || resized.Width != 1600 || resized.Height != 900 {
		t.Fatalf("调整第二个虚拟桌面分辨率失败: %+v %v", resized, err)
	}
	firstScreen := first.screen
	for _, s := range localScreens() {
		if s.ID == first.screen.ID && (s.Width != firstScreen.Width || s.Height != firstScreen.Height) {
			t.Fatalf("调整第二个虚拟桌面影响了第一个: %+v", s)
		}
	}
	if err := second.remove(); err != nil {
		t.Fatal(err)
	}
	if hasScreen(localScreens(), second.screen.ID) || !hasScreen(localScreens(), first.screen.ID) {
		t.Fatalf("倒序移除只应移除最后创建的桌面: %+v", localScreens())
	}
	if err := first.remove(); err != nil {
		t.Fatal(err)
	}
	if len(localScreens()) != len(before) {
		t.Fatalf("移除后未恢复原始屏幕: %+v", localScreens())
	}
}

func TestTemporaryDisplay(t *testing.T) {
	if os.Getenv("HPPET_TEST_EXTENSION") != "1" {
		t.Skip("requires opt-in to temporarily attach an output")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	before := localScreens()
	if len(before) == 0 || !canExtend() {
		t.Fatal("没有可用的虚拟屏幕接口")
	}
	ext, err := createExtension(remote.Presets[1].Width, remote.Presets[1].Height)
	if err != nil {
		t.Fatal(err)
	}
	cleanup := func() error { return ext.remove() }
	screen := ext.screen
	t.Cleanup(func() {
		if err := cleanup(); err != nil {
			t.Error(err)
		}
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
			if list := localScreens(); len(list) == len(before) && !hasScreen(list, screen.ID) && hasScreen(list, before[0].ID) {
				t.Log("restored", list)
				return
			}
			time.Sleep(80 * time.Millisecond)
		}
		t.Error("未恢复原始屏幕", localScreens())
	})
	current := localScreens()
	t.Log("extended", current)
	if hasScreen(before, screen.ID) || !hasScreen(current, screen.ID) || len(current) != len(before)+1 || current[0].ID != before[0].ID {
		t.Fatal("扩展屏与原屏幕未分开")
	}
}
