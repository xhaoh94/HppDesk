//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
)

func TestFtPathCrumbsAndAncestors(t *testing.T) {
	unix := ftPathCrumbs("/home/hplplus/test")
	wantUnix := []ftCrumb{{Name: "/", Path: "/"}, {Name: "home", Path: "/home"}, {Name: "hplplus", Path: "/home/hplplus"}, {Name: "test", Path: "/home/hplplus/test"}}
	if len(unix) != len(wantUnix) {
		t.Fatalf("unix crumbs = %+v", unix)
	}
	for i := range wantUnix {
		if unix[i] != wantUnix[i] {
			t.Fatalf("unix crumb %d = %+v, want %+v", i, unix[i], wantUnix[i])
		}
	}
	win := ftPathCrumbs(`C:\Users\张三\Desktop`)
	wantWin := []ftCrumb{{Name: `C:\`, Path: `C:\`}, {Name: "Users", Path: `C:\Users`}, {Name: "张三", Path: `C:\Users\张三`}, {Name: "Desktop", Path: `C:\Users\张三\Desktop`}}
	if len(win) != len(wantWin) {
		t.Fatalf("windows crumbs = %+v", win)
	}
	for i := range wantWin {
		if win[i] != wantWin[i] {
			t.Fatalf("windows crumb %d = %+v, want %+v", i, win[i], wantWin[i])
		}
	}
	unc := ftPathCrumbs(`\\server\share\dir\file.txt`)
	if len(unc) != 3 || unc[0].Path != `\\server\share` || unc[2].Path != `\\server\share\dir\file.txt` {
		t.Fatalf("unc crumbs = %+v", unc)
	}
	anc := ftAncestors("/home/hplplus/test")
	if len(anc) != 3 || anc[0].Path != "/home/hplplus" || anc[1].Path != "/home" || anc[2].Path != "/" {
		t.Fatalf("unix ancestors = %+v", anc)
	}
	anc = ftAncestors(`C:\Users\test`)
	if len(anc) != 2 || anc[0].Path != `C:\Users` || anc[1].Path != `C:\` {
		t.Fatalf("windows ancestors = %+v", anc)
	}
	visible := ftVisibleCrumbs("/home/hplplus/hp-linux-src/go/internal")
	if len(visible) != 4 || !visible[1].Omit || visible[2].Path != "/home/hplplus/hp-linux-src/go" || visible[3].Path != "/home/hplplus/hp-linux-src/go/internal" {
		t.Fatalf("visible crumbs = %+v", visible)
	}
}

func TestFilesPathBarDropdown(t *testing.T) {
	v := newFileViewer(remote.Command{Target: remote.Peer{Name: "archlinux", IP: "10.144.0.89"}, Route: "直连"})
	v.connected.Set(true)
	v.localPath.Set(`C:\Users\xiaohao\Desktop\项目\资料`)
	v.localLocations.Set([]ftLocation{
		{Name: "主目录", Path: `C:\Users\xiaohao`},
		{Name: "下载", Path: `C:\Users\xiaohao\Downloads`},
	})
	v.localRecent.Set([]ftLocation{
		{Name: "资料", Path: `C:\Users\xiaohao\Desktop\项目\资料`},
		{Name: "项目", Path: `C:\Users\xiaohao\Desktop\项目`},
		{Name: "旧项目", Path: `C:\Users\xiaohao\Documents\旧项目`},
	})
	v.remotePath.Set("/home/hplplus/文档/项目")
	v.remoteLocations.Set([]ftLocation{
		{Name: "主目录", Path: "/home/hplplus"},
		{Name: "下载", Path: "/home/hplplus/Downloads"},
	})
	v.remoteRecent.Set([]ftLocation{
		{Name: "项目", Path: "/home/hplplus/文档/项目"},
		{Name: "文档", Path: "/home/hplplus/文档"},
		{Name: "旧目录", Path: "/home/hplplus/旧目录"},
	})
	tt := ui.NewTester(v.view, 1120, 720)
	defer tt.Close()
	tt.Frame()
	for _, text := range []string{`C:\`, "项目", "资料", "/", "文档", "选择本机目录", "选择远程目录"} {
		if !tt.HasText(text) {
			t.Fatalf("路径栏缺少 %q: %v", text, tt.Texts())
		}
	}
	if !tt.HasText("展开完整路径") {
		t.Fatal("长路径应折叠中间层级")
	}
	if err := tt.Click("选择本机目录"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	for _, text := range []string{"快速位置", "上级目录", "最近访问", "主目录", "下载", "旧项目", `C:\Users\xiaohao\Downloads`} {
		if !tt.HasText(text) {
			t.Fatalf("本机目录下拉缺少 %q: %v", text, tt.Texts())
		}
	}
	if btn, ok := tt.Find(`选择目录 C:\Users\xiaohao\Downloads`); !ok || btn.X < 0 || btn.X+btn.W > 1120 || btn.Y+btn.H > 720 {
		t.Fatalf("下拉选项超出窗口: %+v %v", btn, ok)
	}
	trigger, ok := tt.Find("选择本机目录")
	section, ok2 := tt.Find("快速位置")
	if !ok || !ok2 {
		t.Fatalf("找不到路径栏控件: trigger=%v section=%v", ok, ok2)
	}
	if section.X > trigger.X-200 {
		t.Fatalf("下拉菜单未与路径栏左对齐: trigger=%+v section=%+v", trigger, section)
	}
	if section.Y <= trigger.Y {
		t.Fatalf("下拉菜单应贴靠路径栏下方: trigger=%+v section=%+v", trigger, section)
	}
	if name := os.Getenv("HPPET_FT_PATH_SHOT"); name != "" {
		f, err := os.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if err = png.Encode(f, tt.Image()); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
		_ = f.Close()
	}
	v.localPathOpen.Set(false)
	tt.Frame()
	if tt.HasText("快速位置") {
		t.Fatal("关闭后本机目录下拉仍显示")
	}
	if err := tt.Click("选择远程目录"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	for _, text := range []string{"快速位置", "上级目录", "最近访问", "旧目录", "/home/hplplus/Downloads"} {
		if !tt.HasText(text) {
			t.Fatalf("远程目录下拉缺少 %q: %v", text, tt.Texts())
		}
	}
}
