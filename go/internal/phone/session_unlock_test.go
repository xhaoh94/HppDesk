//go:build amd64 && (windows || (linux && !android && hppet_remote))

package phone

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"hppet/internal/remote"
)

// unlockPair 建立一对内存 TLS 连接，模拟已通过访问密码认证的被控端。
func unlockPair(t *testing.T) (*tls.Conn, *tls.Conn) {
	t.Helper()
	serverCfg, err := remote.TLSConfig(true)
	if err != nil {
		t.Fatal(err)
	}
	clientCfg, err := remote.TLSConfig(false)
	if err != nil {
		t.Fatal(err)
	}
	a, b := net.Pipe()
	deadline := time.Now().Add(10 * time.Second)
	_ = a.SetDeadline(deadline)
	_ = b.SetDeadline(deadline)
	client, server := tls.Client(a, clientCfg), tls.Server(b, serverCfg)
	done := make(chan error, 1)
	go func() { done <- server.Handshake() }()
	if err := client.Handshake(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// net.Pipe 的 TLS close_notify 可能等待对端读取，放到后台关闭以保持测试速度。
	t.Cleanup(func() {
		go client.Close()
		go server.Close()
	})
	return client, server
}

// runUnlock 在模拟被控端读取一条 unlock 请求并返回指定回复。
func runUnlock(t *testing.T, server *tls.Conn, reply string) <-chan remote.Message {
	t.Helper()
	requests := make(chan remote.Message, 1)
	reader := remote.NewReader(server)
	go func() {
		msg, err := reader.Next()
		if err != nil {
			requests <- remote.Message{}
			return
		}
		requests <- msg
		_ = json.NewEncoder(server).Encode(remote.Message{Type: reply})
	}()
	return requests
}

func TestUnlockDesktopSavesPassword(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AppData", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	key := "p1|书房|10.0.0.2"
	info := remote.LoginInfo{Account: `PC\user`, Platform: "windows", Locked: true, Binding: [32]byte{7}}
	client, server := unlockPair(t)
	requests := runUnlock(t, server, "unlocked")
	sess := &Session{DeviceKey: key}
	sess.Unlock = func(context.Context, remote.LoginInfo) ([]byte, bool, bool) {
		return []byte("pw123456"), true, true
	}
	if err := sess.unlockDesktop(t.Context(), client, remote.NewReader(client), info); err != nil {
		t.Fatal(err)
	}
	if got := <-requests; got.Type != "unlock" || string(got.SystemPassword) != "pw123456" {
		t.Fatalf("解锁请求错误: %+v", got)
	}
	if saved := info.SystemPassword(key); string(saved) != "pw123456" {
		t.Fatalf("记住的系统密码未保存: %q", saved)
	}
}

func TestUnlockDesktopClearsStalePassword(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AppData", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	key := "p1|书房|10.0.0.2"
	info := remote.LoginInfo{Account: `PC\user`, Platform: "windows", Locked: true, Binding: [32]byte{7}}
	if err := info.SaveSystemPassword(key, []byte("old-password")); err != nil {
		t.Fatal(err)
	}
	client, server := unlockPair(t)
	requests := runUnlock(t, server, "unlock-failed")
	sess := &Session{DeviceKey: key}
	sess.Unlock = func(context.Context, remote.LoginInfo) ([]byte, bool, bool) {
		return []byte("old-password"), false, true
	}
	if err := sess.unlockDesktop(t.Context(), client, remote.NewReader(client), info); err == nil {
		t.Fatal("解锁失败应返回错误")
	}
	<-requests
	if remote.HasSystemPassword(key) {
		t.Fatal("失效的已保存系统密码应被删除")
	}
}

func TestUnlockDesktopLimited(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AppData", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	key := "p1|书房|10.0.0.2"
	info := remote.LoginInfo{Account: `PC\user`, Platform: "windows", Locked: true, Binding: [32]byte{7}}
	client, server := unlockPair(t)
	requests := runUnlock(t, server, "limited")
	sess := &Session{}
	sess.Unlock = func(context.Context, remote.LoginInfo) ([]byte, bool, bool) {
		return []byte("pw123456"), true, true
	}
	err := sess.unlockDesktop(t.Context(), client, remote.NewReader(client), info)
	if err == nil || !strings.Contains(err.Error(), "尝试过多") {
		t.Fatalf("限流提示错误: %v", err)
	}
	<-requests
	if remote.HasSystemPassword(key) {
		t.Fatal("限流时不应保存系统密码")
	}
}
