//go:build windows

// SPDX-License-Identifier: AGPL-3.0-only

package remotesvc

import (
	"fmt"
	"io"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestReadLineRawPreservesRemainder(t *testing.T) {
	var r, w windows.Handle
	if err := windows.CreatePipe(&r, &w, nil, 4096); err != nil {
		t.Fatal(err)
	}
	rf := os.NewFile(uintptr(r), "test-pipe")
	defer rf.Close()
	defer windows.CloseHandle(w)
	if err := writeAllHandle(w, []byte("\r\n{\"op\":\"host\"}\r\n{\"op\":\"route\"}\n")); err != nil {
		t.Fatal(err)
	}
	first, rest, err := readLineRaw(rf, 1<<20)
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
	r, w := io.Pipe()
	defer w.Close()
	defer r.Close()
	if _, _, err := readFirstLine(r, 30*time.Millisecond); err == nil {
		t.Fatal("expected timeout")
	}
}

func TestServicePipeConcurrentReadWrite(t *testing.T) {
	name := fmt.Sprintf(`\\.\pipe\hppdesk-remotesvc-test-%d-%d`, os.Getpid(), time.Now().UnixNano())
	ptr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		t.Fatal(err)
	}
	server, err := windows.CreateNamedPipe(ptr,
		windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED,
		windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT, 1, 4096, 4096, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	clientCh := make(chan struct {
		h   windows.Handle
		err error
	}, 1)
	go func() {
		for range 100 {
			h, err := windows.CreateFile(ptr, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil,
				windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
			if err == nil {
				clientCh <- struct {
					h   windows.Handle
					err error
				}{h, nil}
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		clientCh <- struct {
			h   windows.Handle
			err error
		}{0, windows.ERROR_FILE_NOT_FOUND}
	}()
	if err := connectNamedPipe(server); err != nil {
		_ = windows.CloseHandle(server)
		t.Fatal(err)
	}
	cj := <-clientCh
	if cj.err != nil {
		_ = windows.CloseHandle(server)
		t.Fatal(cj.err)
	}
	serverFile := os.NewFile(uintptr(server), name)
	clientFile := os.NewFile(uintptr(cj.h), name)
	defer serverFile.Close()
	defer clientFile.Close()
	serverBuf := make([]byte, 4)
	clientBuf := make([]byte, 4)
	serverRead := make(chan error, 1)
	clientRead := make(chan error, 1)
	go func() { _, err := io.ReadFull(serverFile, serverBuf); serverRead <- err }()
	go func() { _, err := io.ReadFull(clientFile, clientBuf); clientRead <- err }()
	time.Sleep(50 * time.Millisecond)
	serverWrite := make(chan error, 1)
	clientWrite := make(chan error, 1)
	go func() { _, err := serverFile.Write([]byte("ping")); serverWrite <- err }()
	go func() { _, err := clientFile.Write([]byte("pong")); clientWrite <- err }()
	for name, ch := range map[string]chan error{"服务端": serverWrite, "客户端": clientWrite} {
		select {
		case err := <-ch:
			if err != nil {
				t.Fatalf("%s写入失败：%v", name, err)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s写入被并发挂起读取阻塞", name)
		}
	}
	if err := <-serverRead; err != nil || string(serverBuf) != "pong" {
		t.Fatalf("服务端读取 = %q %v", serverBuf, err)
	}
	if err := <-clientRead; err != nil || string(clientBuf) != "ping" {
		t.Fatalf("客户端读取 = %q %v", clientBuf, err)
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
