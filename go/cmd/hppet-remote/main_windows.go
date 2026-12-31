//go:build windows && amd64 && cgo

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"errors"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"hppet/internal/remote"
)

func prepareMedia(remote.Command) error { return loadMedia() }
func prepareCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}
func (m *media) interval() time.Duration {
	if m.codec != remote.H264 && !m.native {
		return 3 * time.Millisecond
	}
	return 0
}
func (m *media) pump() error { return m.pumpExtra("nv12") }

func requestClipboard(_ context.Context, ev remote.Event, _ chan<- remote.Command) { notify(ev) }

func checkWorker(first remote.Command) error {
	if windowsSystemWorker() {
		if first.Op == "host" && first.Privileged {
			return nil
		}
		return errors.New("高权限远程组件只允许启动被控端会话")
	}
	return remote.CheckWorkerToken(windows.GetCurrentProcessToken())
}
