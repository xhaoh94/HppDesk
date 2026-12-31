//go:build windows && amd64

// SPDX-License-Identifier: AGPL-3.0-only

package remote

import (
	"bufio"
	"encoding/json"
	"net"
	"testing"
	"time"
)

func TestStartStreamProtocol(t *testing.T) {
	client, server := net.Pipe()
	defer server.Close()
	events := make(chan Event, 8)
	first := Command{Op: "host", Privileged: true, CredentialRecord: []byte(`{"ID":"x"}`)}
	type readResult struct {
		line []byte
		err  error
	}
	readCh := make(chan readResult, 1)
	go func() {
		line, err := bufio.NewReader(server).ReadBytes('\n')
		readCh <- readResult{line, err}
	}()
	w, err := startStream(client, first, func(ev Event) { events <- ev })
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	res := <-readCh
	if res.err != nil {
		t.Fatal(res.err)
	}
	var got Command
	if err = json.Unmarshal(res.line, &got); err != nil || got.Op != "host" || !got.Privileged || string(got.CredentialRecord) != string(first.CredentialRecord) {
		t.Fatalf("first command = %+v err=%v", got, err)
	}
	if _, err = server.Write([]byte("{\"State\":\"listening\"}\n")); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-events:
		if ev.State != "listening" {
			t.Fatalf("event = %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("event timeout")
	}
	server.Close()
	select {
	case ev := <-events:
		if ev.State != "exit" {
			t.Fatalf("exit event = %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("exit timeout")
	}
}
