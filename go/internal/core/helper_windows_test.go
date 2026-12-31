//go:build windows && amd64

package core

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func embeddedSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestCoreHelperFrameRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	if err := writeCoreFrame(&buf, coreFrameLog, []byte("hello 内核")); err != nil {
		t.Fatal(err)
	}
	if err := writeCoreFrame(&buf, coreFrameStop, nil); err != nil {
		t.Fatal(err)
	}
	kind, payload, err := readCoreFrame(&buf)
	if err != nil || kind != coreFrameLog || string(payload) != "hello 内核" {
		t.Fatalf("第一帧 = %c %q %v", kind, payload, err)
	}
	kind, payload, err = readCoreFrame(&buf)
	if err != nil || kind != coreFrameStop || len(payload) != 0 {
		t.Fatalf("第二帧 = %c %q %v", kind, payload, err)
	}
}

func TestServeCoreHelperRelay(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	launch := func(_ coreHelperRequest, _ []string) (*exec.Cmd, error) {
		cmd := exec.Command("cmd.exe", "/c", "echo helper-log-1 & echo helper-log-2 1>&2")
		prepareCommand(cmd)
		return cmd, nil
	}
	done := make(chan error, 1)
	go func() {
		done <- serveCoreHelper(server, server, coreHelperRequest{}, nil, launch)
		_ = server.Close()
	}()

	reader := bufio.NewReader(client)
	var logs []string
	started, exited := false, false
	for {
		kind, payload, err := readCoreFrame(reader)
		if err != nil {
			if err == io.EOF {
				break
			}
			t.Fatal(err)
		}
		switch kind {
		case coreFrameStarted:
			var info coreHelperStarted
			if err := json.Unmarshal(payload, &info); err != nil || info.PID <= 0 {
				t.Fatalf("启动帧无效: %q %v", payload, err)
			}
			started = true
		case coreFrameLog:
			logs = append(logs, string(payload))
		case coreFrameExit:
			exited = true
		}
		if exited {
			break
		}
	}
	if !started || !exited {
		t.Fatalf("缺少帧: started=%v exited=%v logs=%v", started, exited, logs)
	}
	joined := strings.Join(logs, "\n")
	if !strings.Contains(joined, "helper-log-1") || !strings.Contains(joined, "helper-log-2") {
		t.Fatalf("日志未转发: %q", logs)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestServeCoreHelperStop(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	launch := func(_ coreHelperRequest, _ []string) (*exec.Cmd, error) {
		cmd := exec.Command("cmd.exe", "/c", "ping -n 30 127.0.0.1 >nul")
		prepareCommand(cmd)
		return cmd, nil
	}
	done := make(chan error, 1)
	go func() {
		done <- serveCoreHelper(server, server, coreHelperRequest{}, nil, launch)
	}()
	reader := bufio.NewReader(client)
	kind, _, err := readCoreFrame(reader)
	if err != nil || kind != coreFrameStarted {
		t.Fatalf("启动帧 = %c %v", kind, err)
	}
	if err = writeCoreFrame(client, coreFrameStop, nil); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(4 * time.Second)
	for {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			return
		case <-deadline:
			t.Fatal("停止内核超时")
		default:
		}
		if _, _, err = readCoreFrame(reader); err != nil {
			// serve 会先发送退出帧再关闭连接；读到 EOF 表示已正常结束。
			if err == io.EOF {
				select {
				case err = <-done:
					if err != nil {
						t.Fatal(err)
					}
					return
				case <-deadline:
					t.Fatal("等待助手退出超时")
				}
			}
			t.Fatal(err)
		}
	}
}

func TestCoreHelperPipeConcurrentReadWrite(t *testing.T) {
	path := fmt.Sprintf(`\\.\pipe\hppdesk-core-test-%d-%d`, os.Getpid(), time.Now().UnixNano())
	server, err := createCoreHelperPipe(path)
	if err != nil {
		t.Fatal(err)
	}
	accepted := make(chan error, 1)
	go func() { accepted <- acceptCoreHelperPipe(server, 2*time.Second) }()
	client, err := connectCoreHelperPipe(path)
	if err != nil {
		_ = windows.CloseHandle(server)
		t.Fatal(err)
	}
	if err = <-accepted; err != nil {
		_ = windows.CloseHandle(server)
		_ = windows.CloseHandle(client)
		t.Fatal(err)
	}
	serverFile := os.NewFile(uintptr(server), path)
	clientFile := os.NewFile(uintptr(client), path)
	defer serverFile.Close()
	defer clientFile.Close()

	serverRead := make(chan result, 1)
	clientRead := make(chan result, 1)
	readOne := func(file *os.File, out chan<- result) {
		kind, payload, err := readCoreFrame(bufio.NewReader(file))
		out <- result{kind: kind, payload: payload, err: err}
	}
	go readOne(serverFile, serverRead)
	go readOne(clientFile, clientRead)
	time.Sleep(50 * time.Millisecond)

	serverWrite := make(chan error, 1)
	clientWrite := make(chan error, 1)
	go func() { serverWrite <- writeCoreFrame(serverFile, coreFrameStop, nil) }()
	go func() { clientWrite <- writeCoreFrame(clientFile, coreFrameLog, []byte("still alive")) }()
	for name, ch := range map[string]chan error{"主程序": serverWrite, "助手": clientWrite} {
		select {
		case err := <-ch:
			if err != nil {
				t.Fatalf("%s写入失败：%v", name, err)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s写入被并发挂起读取阻塞", name)
		}
	}
	if got := <-serverRead; got.err != nil || got.kind != coreFrameLog || string(got.payload) != "still alive" {
		t.Fatalf("主程序读取 = %c %q %v", got.kind, got.payload, got.err)
	}
	if got := <-clientRead; got.err != nil || got.kind != coreFrameStop || len(got.payload) != 0 {
		t.Fatalf("助手读取 = %c %q %v", got.kind, got.payload, got.err)
	}
}

type result struct {
	kind    byte
	payload []byte
	err     error
}

func TestExtractProtectedDesktopKernel(t *testing.T) {
	dir := t.TempDir()
	corePath, err := extractProtectedDesktopKernel(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(corePath, dir) {
		t.Fatalf("内核未释放到受保护目录: %q", corePath)
	}
	if !fileSHA256Matches(corePath, embeddedSHA256(embeddedDesktopCore)) {
		t.Fatal("释放的内核内容不匹配")
	}
	for _, name := range []string{"Packet.dll", "wintun.dll", "WinDivert64.sys", "easytier-cli.exe"} {
		if _, err := os.Stat(filepath.Join(filepath.Dir(corePath), name)); err != nil {
			t.Fatalf("缺少运行时文件 %s: %v", name, err)
		}
	}
	// 再次启动应重建目录并得到相同文件。
	if again, err := extractProtectedDesktopKernel(dir); err != nil || again != corePath {
		t.Fatalf("再次准备 = %q %v", again, err)
	}
}

func TestCoreHelperStartFailure(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	launch := func(_ coreHelperRequest, _ []string) (*exec.Cmd, error) {
		return exec.Command("definitely-not-a-real-hppdesk-core.exe"), nil
	}
	if err := serveCoreHelper(server, server, coreHelperRequest{}, nil, launch); err == nil {
		t.Fatal("启动不存在的内核应返回错误")
	}
	_ = server.Close()
}
