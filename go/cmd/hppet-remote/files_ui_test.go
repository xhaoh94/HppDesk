//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
)

func saveFileShot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := filepath.Join("..", "..", ".ui-shots")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestFilesViewerLayout(t *testing.T) {
	v := newFileViewer(remote.Command{Target: remote.Peer{Name: "archlinux", IP: "192.168.1.20"}, Route: "直连"})
	tt := ui.NewTester(v.view, 1120, 720)
	defer tt.Close()
	tt.Frame()
	saveFileShot(t, tt, "remote-files-login")
	for _, text := range []string{"HppDesk", "传输文件", "archlinux", "显示密码", "验证并连接", "关闭连接窗口"} {
		if !tt.HasText(text) {
			t.Fatalf("登录页缺少 %q: %v", text, tt.Texts())
		}
	}

	v.connected.Set(true)
	v.platform.Set("linux")
	v.localPath.Set("/home/user")
	v.localParent.Set("/home")
	v.localEntries.Set([]ftEntry{
		{Name: "docs", Path: "/home/user/docs", Dir: true},
		{Name: "报告 数据.bin", Path: "/home/user/报告 数据.bin", Size: 300000, ModTime: 1700000000},
	})
	v.selected.Set(map[string]bool{"/home/user/docs": true})
	v.summary.Set("已选 1 项，共 2 个文件 / 1.2 MB")
	v.remoteSelected.Set(map[string]bool{"/home/user/下载/子目录": true})
	v.remoteSummary.Set("已选 1 项，共 2 个文件 / 1.5 MB")
	v.remotePath.Set("/home/user/下载")
	v.remoteParent.Set("/home/user")
	v.remoteEntries.Set([]ftEntry{
		{Name: "子目录", Path: "/home/user/下载/子目录", Dir: true},
		{Name: "旧文件.txt", Path: "/home/user/下载/旧文件.txt", Size: 128},
	})
	v.tasks.Set([]ftTask{{
		Name: "传输 2 个文件", Status: "上传中", Detail: "1/2  报告 数据.bin",
		Done: 640000, Total: 1280000, Speed: 512000, FilesTotal: 2,
	}})
	v.toast.Set("")
	tt.Frame()
	saveFileShot(t, tt, "remote-files")
	for _, text := range []string{"本机", "远程电脑", "上级目录", "刷新本机目录", "新建远程文件夹", "传输到右侧目录", "下载到左侧目录", "清空本机选择", "清空远程选择", "docs", "报告 数据.bin", "子目录", "旧文件.txt", "选择远程 子目录", "选择远程 旧文件.txt", "传输 2 个文件 · 上传中", "625.0 KB / 1.2 MB", "500.0 KB/s", "本机：已选 1 项，共 2 个文件 / 1.2 MB", "远程：已选 1 项，共 2 个文件 / 1.5 MB"} {
		if !tt.HasText(text) {
			t.Fatalf("文件窗口缺少 %q: %v", text, tt.Texts())
		}
	}
	for _, label := range []string{"传输到右侧目录", "下载到左侧目录"} {
		if btn, ok := tt.Find(label); !ok || btn.X < 0 || btn.X+btn.W > 1120 || btn.Y+btn.H > 720 {
			t.Fatalf("按钮 %q 超出窗口: %+v %v", label, btn, ok)
		}
	}
	if tt.HasText("关闭") {
		t.Fatalf("顶部不应保留关闭文字按钮: %v", tt.Texts())
	}

	v.conflict.Set(&ftConflict{
		Kind: "file", Name: "资料/报告.txt", Detail: "远程目录已存在同名文件",
		Remember: ui.NewSignal(false), Choice: make(chan string, 1),
	})
	tt.Frame()
	saveFileShot(t, tt, "remote-files-conflict")
	for _, text := range []string{"远程存在同名文件", "覆盖", "跳过", "自动重命名", "对其余文件使用相同处理方式"} {
		if !tt.HasText(text) {
			t.Fatalf("文件冲突弹窗缺少 %q: %v", text, tt.Texts())
		}
	}
	if err := tt.Click("跳过"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if v.conflict.Peek() != nil {
		t.Fatal("选择冲突处理后弹窗未关闭")
	}

	v.conflict.Set(&ftConflict{
		Kind: "folder", Name: "资料", Detail: "远程目录已存在同名文件夹", ExistingDir: true,
		Choice: make(chan string, 1),
	})
	tt.Frame()
	for _, text := range []string{"远程存在同名文件夹", "合并目录", "重命名", "跳过"} {
		if !tt.HasText(text) {
			t.Fatalf("文件夹冲突弹窗缺少 %q: %v", text, tt.Texts())
		}
	}
	v.conflict.Set(&ftConflict{
		Kind: "folder", Name: "资料", Detail: "本机目录已存在同名文件夹，可合并目录、重命名后下载或跳过", ExistingDir: true, AtLocal: true,
		Choice: make(chan string, 1),
	})
	tt.Frame()
	for _, text := range []string{"本机存在同名文件夹", "合并目录", "重命名", "跳过"} {
		if !tt.HasText(text) {
			t.Fatalf("本机下载冲突弹窗缺少 %q: %v", text, tt.Texts())
		}
	}

	// 最小窗口宽度下，双向操作栏仍应完整可用。
	v2 := newFileViewer(remote.Command{Target: remote.Peer{Name: "archlinux", IP: "192.168.1.20"}, Route: "直连"})
	v2.connected.Set(true)
	v2.localPath.Set("/home/user")
	v2.remotePath.Set("/home/user/下载")
	v2.localEntries.Set([]ftEntry{{Name: "a.txt", Path: "/home/user/a.txt", Size: 10}})
	v2.remoteEntries.Set([]ftEntry{{Name: "b.txt", Path: "/home/user/下载/b.txt", Size: 20}})
	v2.selected.Set(map[string]bool{"/home/user/a.txt": true})
	v2.remoteSelected.Set(map[string]bool{"/home/user/下载/b.txt": true})
	v2.summary.Set("已选 1 项，共 1 个文件 / 10 B")
	v2.remoteSummary.Set("已选 1 项，共 1 个文件 / 20 B")
	tt2 := ui.NewTester(v2.view, 900, 600)
	defer tt2.Close()
	tt2.Frame()
	for _, label := range []string{"清空本机选择", "清空远程选择", "传输到右侧目录", "下载到左侧目录"} {
		btn, ok := tt2.Find(label)
		if !ok || btn.X < 0 || btn.Y < 0 || btn.X+btn.W > 900 || btn.Y+btn.H > 600 {
			t.Fatalf("最小宽度下按钮 %q 超出窗口: %+v %v", label, btn, ok)
		}
	}
}
