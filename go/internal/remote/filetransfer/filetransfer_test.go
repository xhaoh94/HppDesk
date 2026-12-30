// SPDX-License-Identifier: AGPL-3.0-only
package filetransfer

import (
	"bufio"
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestScanSelectionRecursive(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "资料")
	if err := os.MkdirAll(filepath.Join(dir, "子目录", "空目录"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "子目录", "a.txt"), []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "顶层.txt"), []byte("top"), 0644); err != nil {
		t.Fatal(err)
	}
	plan, err := ScanSelection([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Files) != 2 {
		t.Fatalf("files = %+v", plan.Files)
	}
	rels := map[string]bool{}
	for _, f := range plan.Files {
		rels[f.Rel] = true
		if f.Size <= 0 {
			t.Fatalf("bad size: %+v", f)
		}
	}
	if !rels["资料/顶层.txt"] || !rels["资料/子目录/a.txt"] {
		t.Fatalf("rels = %v", rels)
	}
	dirs := map[string]bool{}
	for _, d := range plan.Dirs {
		dirs[d.Rel] = true
	}
	for _, want := range []string{"资料", "资料/子目录", "资料/子目录/空目录"} {
		if !dirs[want] {
			t.Fatalf("missing dir %q in %v", want, dirs)
		}
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(dir, "link")
		if err := os.Symlink(filepath.Join(dir, "顶层.txt"), link); err != nil {
			t.Fatal(err)
		}
		plan, err = ScanSelection([]string{dir})
		if err != nil {
			t.Fatal(err)
		}
		if plan.SkippedLinks != 1 || len(plan.Files) != 2 {
			t.Fatalf("symlink not skipped: files=%d links=%d", len(plan.Files), plan.SkippedLinks)
		}
	}
}

func TestValidateRelAndJoinInside(t *testing.T) {
	base := t.TempDir()
	for _, rel := range []string{"", "../x", "a/../b", "/etc/passwd", `a\b`, "a//b", "x:y", ".", ".."} {
		if _, _, err := JoinInside(base, rel); err == nil {
			t.Fatalf("accepted invalid rel %q", rel)
		}
	}
	got, rel, err := JoinInside(base, "子目录/a.txt")
	if err != nil || rel != "子目录/a.txt" || !strings.HasPrefix(got, base) {
		t.Fatalf("join = %q %q %v", got, rel, err)
	}
	if RemapRel("资料/a.txt", "资料", "资料 (1)") != "资料 (1)/a.txt" {
		t.Fatal("remap failed")
	}
	if !ValidComponent("报告 20261230.txt") || ValidComponent("bad/name") || ValidComponent("bad\tname") {
		t.Fatal("ValidComponent mismatch")
	}
}

func TestServeClientIntegration(t *testing.T) {
	root := t.TempDir()
	serverConn, clientConn := net.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, bufio.NewReader(serverConn), serverConn)
	}()
	c := NewClient(NewConn(bufio.NewReader(clientConn), clientConn))
	list, err := c.List(root)
	if err != nil || !list.OK || list.Path != filepath.Clean(root) {
		t.Fatalf("list = %+v err=%v", list, err)
	}
	if resp, err := c.NewDir(root, "中文 目录"); err != nil || !resp.OK {
		t.Fatalf("newdir = %+v err=%v", resp, err)
	}
	if resp, err := c.Mkdir(root, "层级/子目录"); err != nil || !resp.OK {
		t.Fatalf("mkdir = %+v err=%v", resp, err)
	}
	if st, err := os.Stat(filepath.Join(root, "层级", "子目录")); err != nil || !st.IsDir() {
		t.Fatalf("mkdir not created: %v", err)
	}
	local := filepath.Join(t.TempDir(), "local.bin")
	data := bytes.Repeat([]byte{0, 1, 2, 3, 250}, 20000) // ~100 KB, crosses chunks
	if err := os.WriteFile(local, data, 0644); err != nil {
		t.Fatal(err)
	}
	var progressed int64
	resp, err := c.UploadFile(root, "中文 目录/报告.bin", "ask", local, int64(len(data)), 1700000000, func(done, total int64) {
		progressed = done
	}, nil)
	if err != nil || !resp.OK || progressed != int64(len(data)) {
		t.Fatalf("upload = %+v err=%v progressed=%d", resp, err, progressed)
	}
	got, err := os.ReadFile(filepath.Join(root, "中文 目录", "报告.bin"))
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("uploaded content mismatch: %v", err)
	}
	// Ask conflict, then skip, then rename, then overwrite.
	conflict, err := c.UploadFile(root, "中文 目录/报告.bin", "ask", local, int64(len(data)), 0, nil, nil)
	if err != nil || !conflict.Conflict {
		t.Fatalf("expected conflict, got %+v err=%v", conflict, err)
	}
	skip, err := c.UploadFile(root, "中文 目录/报告.bin", "skip", local, int64(len(data)), 0, nil, nil)
	if err != nil || !skip.OK || !skip.Skipped {
		t.Fatalf("skip = %+v err=%v", skip, err)
	}
	rename, err := c.UploadFile(root, "中文 目录/报告.bin", "rename", local, int64(len(data)), 0, nil, nil)
	if err != nil || !rename.OK || rename.FinalName == "报告.bin" {
		t.Fatalf("rename = %+v err=%v", rename, err)
	}
	if _, err := os.Stat(filepath.Join(root, "中文 目录", rename.FinalName)); err != nil {
		t.Fatal(err)
	}
	data2 := []byte("new-content")
	local2 := filepath.Join(t.TempDir(), "new.txt")
	if err := os.WriteFile(local2, data2, 0644); err != nil {
		t.Fatal(err)
	}
	over, err := c.UploadFile(root, "中文 目录/报告.bin", "overwrite", local2, int64(len(data2)), 0, nil, nil)
	if err != nil || !over.OK {
		t.Fatalf("overwrite = %+v err=%v", over, err)
	}
	got, _ = os.ReadFile(filepath.Join(root, "中文 目录", "报告.bin"))
	if !bytes.Equal(got, data2) {
		t.Fatalf("overwrite content = %q", got)
	}
	// Cancel after first progress callback.
	cancelFile := filepath.Join(t.TempDir(), "cancel.bin")
	if err := os.WriteFile(cancelFile, bytes.Repeat([]byte{7}, ChunkSize*3), 0644); err != nil {
		t.Fatal(err)
	}
	canceledFlag := false
	cancelResp, err := c.UploadFile(root, "取消.bin", "ask", cancelFile, ChunkSize*3, 0, func(done, total int64) {
		if done > 0 {
			canceledFlag = true
		}
	}, func() bool { return canceledFlag })
	if err != nil || !cancelResp.Canceled {
		t.Fatalf("cancel = %+v err=%v", cancelResp, err)
	}
	if _, err := os.Stat(filepath.Join(root, "取消.bin")); !os.IsNotExist(err) {
		t.Fatalf("canceled file exists: %v", err)
	}
	_ = clientConn.Close()
	select {
	case err := <-done:
		if err != nil && !errorsIsEOF(err) {
			t.Fatalf("serve returned %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not stop")
	}
}

func errorsIsEOF(err error) bool {
	return err == nil || strings.Contains(err.Error(), "EOF") || strings.Contains(err.Error(), "closed")
}

func TestScanRemote(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "远程资料")
	if err := os.MkdirAll(filepath.Join(dir, "子目录", "空目录"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "子目录", "a.txt"), []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "顶层.txt"), []byte("top"), 0644); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(dir, "顶层.txt"), filepath.Join(dir, "链接")); err != nil {
			t.Fatal(err)
		}
	}
	m, err := ScanRemote(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.Dir != filepath.Clean(root) || m.Base != "远程资料" || !m.IsDir {
		t.Fatalf("manifest = %+v", m)
	}
	if len(m.Files) != 2 {
		t.Fatalf("files = %+v", m.Files)
	}
	rels := map[string]bool{}
	for _, f := range m.Files {
		rels[f.Rel] = true
	}
	if !rels["远程资料/顶层.txt"] || !rels["远程资料/子目录/a.txt"] {
		t.Fatalf("rels = %v", rels)
	}
	dirs := map[string]bool{}
	for _, d := range m.Dirs {
		dirs[d] = true
	}
	for _, want := range []string{"远程资料", "远程资料/子目录", "远程资料/子目录/空目录"} {
		if !dirs[want] {
			t.Fatalf("missing dir %q in %v", want, dirs)
		}
	}
	if runtime.GOOS != "windows" && m.SkippedLinks != 1 {
		t.Fatalf("skipped links = %d", m.SkippedLinks)
	}
	single, err := ScanRemote(filepath.Join(dir, "顶层.txt"))
	if err != nil || single.IsDir || single.Base != "顶层.txt" || single.Dir != filepath.Clean(dir) || len(single.Files) != 1 {
		t.Fatalf("single = %+v err=%v", single, err)
	}
	if _, err = ScanRemote("relative/path"); err == nil {
		t.Fatal("accepted relative path")
	}
	if runtime.GOOS != "windows" {
		if _, err = ScanRemote(filepath.Join(dir, "链接")); err == nil {
			t.Fatal("accepted symlink root")
		}
	}
}

func TestDownloadClientIntegration(t *testing.T) {
	root := t.TempDir()
	serverConn, clientConn := net.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, bufio.NewReader(serverConn), serverConn)
	}()
	c := NewClient(NewConn(bufio.NewReader(clientConn), clientConn))

	data := make([]byte, DownloadChunkSize+12345)
	for i := range data {
		data[i] = byte(i*17 + 3)
	}
	remoteRel := filepath.Join("远程目录", "远程 数据.bin")
	if err := os.MkdirAll(filepath.Join(root, "远程目录", "子目录", "空目录"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, remoteRel), data, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "远程目录", "子目录", "b.txt"), []byte("nested"), 0644); err != nil {
		t.Fatal(err)
	}
	scanResp, err := c.Scan(filepath.Join(root, "远程目录"))
	if err != nil || !scanResp.OK || scanResp.Manifest == nil || scanResp.Manifest.Base != "远程目录" || len(scanResp.Manifest.Files) != 2 || len(scanResp.Manifest.Dirs) != 3 {
		t.Fatalf("scan folder = %+v err=%v", scanResp, err)
	}
	dest := t.TempDir()
	var progressed int64
	var modTime int64 = 1700000123
	resp, err := c.DownloadFile(root, "远程目录/远程 数据.bin", int64(len(data)), modTime, dest, "下载测试/远程 数据.bin", "ask", func(done, total int64) {
		progressed = done
	}, nil)
	if err != nil || !resp.OK || progressed != int64(len(data)) {
		t.Fatalf("download = %+v err=%v progressed=%d", resp, err, progressed)
	}
	localPath := filepath.Join(dest, "下载测试", "远程 数据.bin")
	got, err := os.ReadFile(localPath)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("downloaded content mismatch: %v", err)
	}

	// Local conflicts: ask, skip, rename, overwrite.
	args := func(conflict string) (Response, error) {
		return c.DownloadFile(root, "远程目录/远程 数据.bin", int64(len(data)), modTime, dest, "下载测试/远程 数据.bin", conflict, nil, nil)
	}
	if r, err := args("ask"); err != nil || !r.Conflict || r.ExistingDir {
		t.Fatalf("expected conflict, got %+v err=%v", r, err)
	}
	if r, err := args("skip"); err != nil || !r.OK || !r.Skipped {
		t.Fatalf("skip = %+v err=%v", r, err)
	}
	renamed, err := args("rename")
	if err != nil || !renamed.OK || renamed.FinalName == "远程 数据.bin" {
		t.Fatalf("rename = %+v err=%v", renamed, err)
	}
	if _, err := os.Stat(filepath.Join(dest, "下载测试", renamed.FinalName)); err != nil {
		t.Fatal(err)
	}
	// Overwrite with different remote content.
	newData := []byte("updated remote content")
	if err := os.WriteFile(filepath.Join(root, remoteRel), newData, 0644); err != nil {
		t.Fatal(err)
	}
	if r, err := c.DownloadFile(root, "远程目录/远程 数据.bin", int64(len(newData)), 0, dest, "下载测试/远程 数据.bin", "overwrite", nil, nil); err != nil || !r.OK {
		t.Fatalf("overwrite = %+v err=%v", r, err)
	}
	got, _ = os.ReadFile(localPath)
	if !bytes.Equal(got, newData) {
		t.Fatalf("overwrite content = %q", got)
	}
	// Conflict with a local directory.
	if err := os.Mkdir(filepath.Join(dest, "adir"), 0755); err != nil {
		t.Fatal(err)
	}
	if r, err := c.DownloadFile(root, "远程目录/子目录/b.txt", 6, 0, dest, "adir", "ask", nil, nil); err != nil || !r.Conflict || !r.ExistingDir {
		t.Fatalf("dir conflict = %+v err=%v", r, err)
	}
	if _, err := c.DownloadFile(root, "远程目录/子目录/b.txt", 6, 0, dest, "adir", "overwrite", nil, nil); err == nil {
		t.Fatal("overwrote a directory with a file")
	}
	if r, err := c.DownloadFile(root, "远程目录/子目录/b.txt", 6, 0, dest, "adir", "rename", nil, nil); err != nil || !r.OK {
		t.Fatalf("rename over dir = %+v err=%v", r, err)
	}
	// Remote path errors keep the session usable.
	if _, err := c.DownloadFile(root, "../escape", 1, 0, dest, "x", "ask", nil, nil); err == nil {
		t.Fatal("accepted traversal download")
	}
	if r, err := c.List(root); err != nil || !r.OK {
		t.Fatalf("list after error = %+v err=%v", r, err)
	}
	// File changed between scan and begin.
	if _, err := c.DownloadFile(root, "远程目录/远程 数据.bin", 999999, 0, dest, "changed.bin", "ask", nil, nil); err == nil {
		t.Fatal("accepted changed file size")
	}
	// Cancel after first chunk, then verify session still works and temp is removed.
	big := make([]byte, DownloadChunkSize*2+100)
	if err := os.WriteFile(filepath.Join(root, "big.bin"), big, 0644); err != nil {
		t.Fatal(err)
	}
	canceledFlag := false
	cancelResp, err := c.DownloadFile(root, "big.bin", int64(len(big)), 0, dest, "big.bin", "ask", func(done, total int64) {
		if done > 0 {
			canceledFlag = true
		}
	}, func() bool { return canceledFlag })
	if err != nil || !cancelResp.Canceled {
		t.Fatalf("cancel download = %+v err=%v", cancelResp, err)
	}
	if _, err := os.Stat(filepath.Join(dest, "big.bin")); !os.IsNotExist(err) {
		t.Fatalf("canceled download exists: %v", err)
	}
	entries, _ := os.ReadDir(dest)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".hppet-part-") {
			t.Fatalf("temp file left: %s", e.Name())
		}
	}
	resp, err = c.DownloadFile(root, "big.bin", int64(len(big)), 0, dest, "big-after-cancel.bin", "ask", nil, nil)
	if err != nil || !resp.OK {
		t.Fatalf("download after cancel = %+v err=%v", resp, err)
	}
	if err := os.WriteFile(filepath.Join(root, "empty.bin"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	emptyResp, err := c.DownloadFile(root, "empty.bin", 0, 0, dest, "empty.bin", "ask", nil, nil)
	if err != nil || !emptyResp.OK {
		t.Fatalf("empty download = %+v err=%v", emptyResp, err)
	}
	if st, err := os.Stat(filepath.Join(dest, "empty.bin")); err != nil || st.Size() != 0 {
		t.Fatalf("empty file = %+v err=%v", st, err)
	}
	_ = clientConn.Close()
	select {
	case err := <-done:
		if err != nil && !errorsIsEOF(err) {
			t.Fatalf("serve returned %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not stop")
	}
}
