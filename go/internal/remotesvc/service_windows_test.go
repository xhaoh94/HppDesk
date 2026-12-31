//go:build windows

// SPDX-License-Identifier: AGPL-3.0-only

package remotesvc

import (
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestReadLineRawPreservesRemainder(t *testing.T) {
	var r, w windows.Handle
	if err := windows.CreatePipe(&r, &w, nil, 4096); err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(r)
	defer windows.CloseHandle(w)
	if err := writeAllHandle(w, []byte("\r\n{\"op\":\"host\"}\r\n{\"op\":\"route\"}\n")); err != nil {
		t.Fatal(err)
	}
	first, rest, err := readLineRaw(r, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if first != `{"op":"host"}` || string(rest) != "{\"op\":\"route\"}\n" {
		t.Fatalf("first=%q rest=%q", first, rest)
	}
}

func TestServicePipeSDDL(t *testing.T) {
	sd, err := windows.SecurityDescriptorFromString(servicePipeSDDL)
	if err != nil {
		t.Fatal(err)
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil || !owner.IsWellKnown(windows.WinLocalSystemSid) {
		t.Fatalf("pipe owner = %v, err = %v", owner, err)
	}
}

func TestReadFirstLineTimeout(t *testing.T) {
	var r, w windows.Handle
	if err := windows.CreatePipe(&r, &w, nil, 4096); err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(w)
	closer := &handleCloser{h: r}
	defer closer.Close()
	if _, _, err := readFirstLine(r, 30*time.Millisecond); err == nil {
		t.Fatal("expected timeout")
	}
}

func TestHandleCloserCancelPendingRead(t *testing.T) {
	var r, w windows.Handle
	if err := windows.CreatePipe(&r, &w, nil, 4096); err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(w)
	closer := &handleCloser{h: r}
	readDone := make(chan error, 1)
	go func() { readDone <- copyHandle(w, r) }()
	time.Sleep(50 * time.Millisecond)
	closed := make(chan struct{})
	go func() {
		closer.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("CloseHandle 被阻塞的同步读取卡住")
	}
	select {
	case <-readDone:
	case <-time.After(2 * time.Second):
		t.Fatal("关闭句柄后同步读取仍未取消")
	}
}
