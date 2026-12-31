//go:build windows

// SPDX-License-Identifier: AGPL-3.0-only

package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRemoteServiceComponentsMatch(t *testing.T) {
	srcDir := t.TempDir()
	programData := t.TempDir()
	t.Setenv("ProgramData", programData)
	target, err := remoteServiceBinaryPath()
	if err != nil {
		t.Fatal(err)
	}
	write := func(path, content string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(srcDir, remoteServiceExeName), "remote-v1")
	write(filepath.Join(srcDir, remoteServiceMediaName), "media-v1")
	write(target, "remote-v1")
	write(filepath.Join(filepath.Dir(target), remoteServiceMediaName), "media-v1")
	if !remoteServiceComponentsMatch(srcDir) {
		t.Fatal("相同组件应视为最新")
	}
	write(target, "remote-v2")
	if remoteServiceComponentsMatch(srcDir) {
		t.Fatal("服务程序变化后应触发重新安装")
	}
	write(target, "remote-v1")
	if err := os.Remove(filepath.Join(filepath.Dir(target), remoteServiceMediaName)); err != nil {
		t.Fatal(err)
	}
	if remoteServiceComponentsMatch(srcDir) {
		t.Fatal("缺少媒体组件时不应视为最新")
	}
}

func TestRemoteServiceBinaryPath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ProgramData", dir)
	got, err := remoteServiceBinaryPath()
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(dir, "hppdesk", "hppet-remote.exe") {
		t.Fatalf("service path = %q", got)
	}
}
