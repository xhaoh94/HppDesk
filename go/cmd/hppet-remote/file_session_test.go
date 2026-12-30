//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"hppet/internal/remote"
	"hppet/internal/remote/filetransfer"
)

func TestHostAcceptsFilesWhileBusy(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	pw := []byte(rand.Text())
	sealed, err := remote.RegisterPassword(pw)
	if err != nil {
		t.Fatal(err)
	}
	record, err := remote.LoadPassword(sealed)
	if err != nil {
		t.Fatal(err)
	}
	serverTLS, err := remote.TLSConfig(true)
	if err != nil {
		t.Fatal(err)
	}
	clientTLS, err := remote.TLSConfig(false)
	if err != nil {
		t.Fatal(err)
	}
	const ip = "127.0.0.1"
	ln, err := net.Listen("tcp4", ip+":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	h := &host{
		files: true, password: record, local: ip,
		peers: map[string]remote.Peer{ip: {ID: "test", IP: ip, Name: "test"}},
	}
	// A screen-control session is busy; file transfer must still be accepted.
	h.busy.Store(true)
	reqs := make(chan request)
	acceptDone := make(chan error, 1)
	go func() { acceptDone <- h.accept(ctx, ln, serverTLS, reqs) }()

	dialer := tls.Dialer{Config: clientTLS}
	raw, err := dialer.DialContext(ctx, "tcp4", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	conn := raw.(*tls.Conn)
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(12 * time.Second))
	reader := remote.NewReader(conn)
	if _, err = remote.LoginFiles(conn, reader, pw); err != nil {
		t.Fatalf("file login while busy: %v", err)
	}
	if err = put(conn, remote.Message{Type: "files"}); err != nil {
		t.Fatal(err)
	}
	ready, err := reader.Next()
	if err != nil || ready.Type != "files-ready" {
		t.Fatalf("files-ready = %+v err=%v", ready, err)
	}
	conn.SetDeadline(time.Now().Add(12 * time.Second))
	client := filetransfer.NewClient(filetransfer.NewConn(bufio.NewReader(reader.Reader), conn))

	root := t.TempDir()
	list, err := client.List(root)
	if err != nil || !list.OK || list.Path != filepath.Clean(root) {
		t.Fatalf("list = %+v err=%v", list, err)
	}
	local := filepath.Join(t.TempDir(), "本机 测试.txt")
	if err := os.WriteFile(local, []byte("host file transfer test 中文\n"), 0644); err != nil {
		t.Fatal(err)
	}
	resp, err := client.UploadFile(root, "子目录/测试.txt", "ask", local, int64(len("host file transfer test 中文\n")), 0, nil, nil)
	if err != nil || !resp.OK {
		t.Fatalf("upload = %+v err=%v", resp, err)
	}
	got, err := os.ReadFile(filepath.Join(root, "子目录", "测试.txt"))
	if err != nil || string(got) != "host file transfer test 中文\n" {
		t.Fatalf("content = %q err=%v", got, err)
	}
	// Download the same file back through the host file service.
	scan, err := client.Scan(filepath.Join(root, "子目录", "测试.txt"))
	if err != nil || scan.Manifest == nil || len(scan.Manifest.Files) != 1 {
		t.Fatalf("scan = %+v err=%v", scan, err)
	}
	mf := scan.Manifest.Files[0]
	dest := t.TempDir()
	gotResp, err := client.DownloadFile(scan.Manifest.Dir, mf.Rel, mf.Size, mf.ModTime, dest, "下载.txt", "ask", nil, nil)
	if err != nil || !gotResp.OK {
		t.Fatalf("download = %+v err=%v", gotResp, err)
	}
	got, err = os.ReadFile(filepath.Join(dest, "下载.txt"))
	if err != nil || string(got) != "host file transfer test 中文\n" {
		t.Fatalf("downloaded content = %q err=%v", got, err)
	}
	conn.Close()
	ln.Close()
	select {
	case <-acceptDone:
	case <-time.After(3 * time.Second):
		t.Fatal("accept did not stop")
	}
}

func TestHostDeniesFilesWhenDisabled(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	pw := []byte(rand.Text())
	sealed, err := remote.RegisterPassword(pw)
	if err != nil {
		t.Fatal(err)
	}
	record, err := remote.LoadPassword(sealed)
	if err != nil {
		t.Fatal(err)
	}
	serverTLS, err := remote.TLSConfig(true)
	if err != nil {
		t.Fatal(err)
	}
	clientTLS, err := remote.TLSConfig(false)
	if err != nil {
		t.Fatal(err)
	}
	const ip = "127.0.0.1"
	ln, err := net.Listen("tcp4", ip+":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	h := &host{files: false, password: record, local: ip,
		peers: map[string]remote.Peer{ip: {ID: "test", IP: ip, Name: "test"}}}
	reqs := make(chan request)
	go func() { _ = h.accept(ctx, ln, serverTLS, reqs) }()
	dialer := tls.Dialer{Config: clientTLS}
	raw, err := dialer.DialContext(ctx, "tcp4", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	conn := raw.(*tls.Conn)
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(12 * time.Second))
	reader := remote.NewReader(conn)
	if _, err = remote.LoginFiles(conn, reader, pw); err != nil {
		t.Fatal(err)
	}
	if err = put(conn, remote.Message{Type: "files"}); err != nil {
		t.Fatal(err)
	}
	reply, err := reader.Next()
	if err != nil || reply.Type != "files-denied" {
		t.Fatalf("reply = %+v err=%v", reply, err)
	}
}
