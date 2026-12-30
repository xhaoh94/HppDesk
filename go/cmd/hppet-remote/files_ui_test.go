//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
)

func TestFilesViewerLayout(t *testing.T) {
	v := newFileViewer(remote.Command{Target: remote.Peer{Name: "archlinux", IP: "192.168.1.20"}, Route: "直连"})
	tt := ui.NewTester(v.view, 1120, 720)
	defer tt.Close()
	tt.Frame()
	for _, text := range []string{"hppdesk", "传输文件", "archlinux", "显示密码", "验证并连接", "关闭连接窗口"} {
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
	for _, text := range []string{"本机", "远程电脑", "上级目录", "刷新本机目录", "新建远程文件夹", "传输到右侧目录", "清空选择", "docs", "报告 数据.bin", "子目录", "旧文件.txt", "传输 2 个文件 · 上传中", "625.0 KB / 1.2 MB", "500.0 KB/s"} {
		if !tt.HasText(text) {
			t.Fatalf("文件窗口缺少 %q: %v", text, tt.Texts())
		}
	}
	if btn, ok := tt.Find("传输到右侧目录"); !ok || btn.X < 0 || btn.X+btn.W > 1120 || btn.Y+btn.H > 720 {
		t.Fatalf("传输按钮超出窗口: %+v %v", btn, ok)
	}

	v.conflict.Set(&ftConflict{
		Kind: "file", Name: "资料/报告.txt", Detail: "远程目录已存在同名文件",
		Remember: ui.NewSignal(false), Choice: make(chan string, 1),
	})
	tt.Frame()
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
}
