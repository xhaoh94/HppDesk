//go:build windows && amd64

package core

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"hppet/internal/platform"
)

const (
	coreFrameRequest byte = 'R'
	coreFrameStop    byte = 'X'
	coreFrameStarted byte = 'K'
	coreFrameError   byte = 'E'
	coreFrameLog     byte = 'L'
	coreFrameExit    byte = 'Q'

	coreHelperMaxFrame = 8 << 20
)

type coreHelperRequest struct {
	Profile     Profile `json:"profile"`
	EventStream bool    `json:"event_stream"`
}

type coreHelperStarted struct {
	PID int `json:"pid"`
}

type coreHelperResult struct {
	Error string `json:"error,omitempty"`
}

type coreHelperProcess struct {
	file    *os.File
	reader  *bufio.Reader
	pid     int
	writeMu sync.Mutex
	done    chan struct{}
	stopOne sync.Once
}

func writeFull(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

func writeCoreFrame(w io.Writer, kind byte, payload []byte) error {
	if len(payload) > coreHelperMaxFrame {
		return errors.New("内核助手消息过大")
	}
	var header [5]byte
	header[0] = kind
	binary.BigEndian.PutUint32(header[1:], uint32(len(payload)))
	if err := writeFull(w, header[:]); err != nil {
		return err
	}
	if len(payload) > 0 {
		return writeFull(w, payload)
	}
	return nil
}

func readCoreFrame(r io.Reader) (byte, []byte, error) {
	var header [5]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return 0, nil, err
	}
	size := binary.BigEndian.Uint32(header[1:])
	if size > coreHelperMaxFrame {
		return 0, nil, errors.New("内核助手消息过大")
	}
	payload := make([]byte, size)
	if size > 0 {
		if _, err := io.ReadFull(r, payload); err != nil {
			return 0, nil, err
		}
	}
	return header[0], payload, nil
}

func coreHelperPipePath() (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return `\\.\pipe\hppdesk-core-` + user.User.Sid.String(), nil
}

func createCoreHelperPipe(path string) (windows.Handle, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return 0, err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return 0, err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	// 任务启动或 UAC 确认可能需要一点时间；同名管道在上一次失败关闭后可能短暂处于释放中。
	for range 20 {
		// 必须使用重叠 I/O：管道同一句柄上会同时存在阻塞读取与停止帧写入，
		// 同步句柄的并发读写会互相卡死，导致退出应用时无响应。
		h, err := windows.CreateNamedPipe(ptr,
			windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED,
			windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS,
			1, 64*1024, 64*1024, 0, &sa)
		if err == nil {
			return h, nil
		}
		if !errors.Is(err, windows.ERROR_PIPE_BUSY) && !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return 0, err
		}
		time.Sleep(50 * time.Millisecond)
	}
	return 0, errors.New("无法创建组网内核通信管道")
}

func connectCoreHelperPipe(path string) (windows.Handle, error) {
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var last error
	for range 40 {
		h, err := windows.CreateFile(ptr,
			windows.GENERIC_READ|windows.GENERIC_WRITE,
			0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
		if err == nil {
			return h, nil
		}
		last = err
		if !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) && !errors.Is(err, windows.ERROR_PIPE_BUSY) {
			return 0, err
		}
		time.Sleep(50 * time.Millisecond)
	}
	return 0, last
}

var corePipeTimeout = errors.New("等待组网内核助手连接超时")

func acceptCoreHelperPipe(h windows.Handle, timeout time.Duration) error {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)
	overlapped := &windows.Overlapped{HEvent: event}
	err = windows.ConnectNamedPipe(h, overlapped)
	if err == nil || errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
		return nil
	}
	if !errors.Is(err, windows.ERROR_IO_PENDING) {
		return err
	}
	wait := uint32(windows.INFINITE)
	if timeout > 0 {
		ms := timeout / time.Millisecond
		if ms < 1 {
			ms = 1
		}
		wait = uint32(ms)
	}
	state, err := windows.WaitForSingleObject(event, wait)
	if err != nil {
		return err
	}
	if state == uint32(windows.WAIT_TIMEOUT) {
		_ = windows.CancelIoEx(h, overlapped)
		var n uint32
		_ = windows.GetOverlappedResult(h, overlapped, &n, true)
		return corePipeTimeout
	}
	var n uint32
	return windows.GetOverlappedResult(h, overlapped, &n, false)
}

func runCoreHelperTask() error {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(sys, "schtasks.exe"),
		"/Run", "/TN", platform.CoreHelperTaskName)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%w：%s", err, msg)
		}
		return err
	}
	return nil
}

func launchCoreHelperElevated() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exePtr, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	verb, _ := syscall.UTF16PtrFromString("runas")
	params, err := syscall.UTF16PtrFromString("--core-helper")
	if err != nil {
		return err
	}
	shell32 := windows.NewLazySystemDLL("shell32.dll")
	proc := shell32.NewProc("ShellExecuteW")
	ret, _, _ := proc.Call(0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(exePtr)),
		uintptr(unsafe.Pointer(params)),
		0, windows.SW_HIDE)
	if int(ret) <= 32 {
		return fmt.Errorf("启动组网内核需要管理员授权（UAC 已取消或失败，错误码 %d）", int(ret))
	}
	return nil
}

func readCoreFrameTimeout(r *bufio.Reader, timeout time.Duration) (byte, []byte, error) {
	type result struct {
		kind    byte
		payload []byte
		err     error
	}
	ch := make(chan result, 1)
	go func() {
		kind, payload, err := readCoreFrame(r)
		ch <- result{kind: kind, payload: payload, err: err}
	}()
	select {
	case res := <-ch:
		return res.kind, res.payload, res.err
	case <-time.After(timeout):
		return 0, nil, corePipeTimeout
	}
}

func startWindowsCoreHelper(p *Profile, eventStream bool) (*coreHelperProcess, error) {
	path, err := coreHelperPipePath()
	if err != nil {
		return nil, err
	}

	// 优先使用安装时注册的高权限助手任务（无需每次连接都弹 UAC）；
	// 未安装/任务不可用时再通过 UAC 启动安装目录中的当前程序。
	handle, err := createCoreHelperPipe(path)
	if err != nil {
		return nil, err
	}
	connected := false
	if err = runCoreHelperTask(); err == nil {
		err = acceptCoreHelperPipe(handle, 8*time.Second)
		if err == nil {
			connected = true
		} else {
			// 任务可能稍后才启动助手；关闭旧管道并换新名字实例，避免迟到连接串入下一次启动。
			windows.CloseHandle(handle)
			handle, err = createCoreHelperPipe(path)
			if err != nil {
				return nil, err
			}
		}
	}
	if !connected {
		if err = launchCoreHelperElevated(); err != nil {
			windows.CloseHandle(handle)
			return nil, err
		}
		if err = acceptCoreHelperPipe(handle, 15*time.Second); err != nil {
			windows.CloseHandle(handle)
			if errors.Is(err, corePipeTimeout) {
				return nil, errors.New("等待组网内核助手连接超时")
			}
			return nil, err
		}
	}

	file := os.NewFile(uintptr(handle), path)
	if file == nil {
		windows.CloseHandle(handle)
		return nil, errors.New("无法打开组网内核通信管道")
	}
	reader := bufio.NewReader(file)
	cleanup := func() {
		_ = file.Close()
	}

	request := coreHelperRequest{Profile: *p, EventStream: eventStream}
	payload, err := json.Marshal(request)
	if err != nil {
		cleanup()
		return nil, err
	}
	if err = writeCoreFrame(file, coreFrameRequest, payload); err != nil {
		cleanup()
		return nil, fmt.Errorf("发送组网内核请求失败：%w", err)
	}
	kind, data, err := readCoreFrameTimeout(reader, 30*time.Second)
	if err != nil {
		cleanup()
		if errors.Is(err, corePipeTimeout) {
			return nil, errors.New("组网内核助手响应超时")
		}
		return nil, fmt.Errorf("读取组网内核响应失败：%w", err)
	}
	switch kind {
	case coreFrameStarted:
		var started coreHelperStarted
		if err := json.Unmarshal(data, &started); err != nil || started.PID <= 0 {
			cleanup()
			return nil, errors.New("组网内核助手返回了无效的启动信息")
		}
		return &coreHelperProcess{file: file, reader: reader, pid: started.PID, done: make(chan struct{})}, nil
	case coreFrameError:
		message := strings.TrimSpace(string(data))
		cleanup()
		if message == "" {
			message = "组网内核助手启动内核失败"
		}
		return nil, errors.New(message)
	default:
		cleanup()
		return nil, errors.New("组网内核助手返回了未知响应")
	}
}

func (e *Engine) startPlatformKernel(p *Profile, _ []string, eventStream bool) (bool, error) {
	if p.NoTun {
		return false, nil
	}
	if windows.GetCurrentProcessToken().IsElevated() {
		// 开发版或用户主动以管理员启动时保持直接启动；正式版界面始终以普通权限运行。
		return false, nil
	}
	proc, err := startWindowsCoreHelper(p, eventStream)
	if err != nil {
		return true, err
	}

	e.mu.Lock()
	pid := uint32(proc.pid)
	now := uint64(time.Now().UnixMilli())
	id := p.ID
	e.control = proc
	e.cmd = nil
	e.job = nil
	e.pid = &pid
	e.startedAt = &now
	e.profileID = &id
	e.running = true
	onLog := e.onLog
	onExit := e.onExit
	onEvent := e.onEvent
	e.mu.Unlock()

	go e.waitPlatformKernel(proc, onLog, onExit, onEvent)
	return true, nil
}

func (e *Engine) waitPlatformKernel(proc *coreHelperProcess, onLog func(string), onExit func(error), onEvent func(KernelEvent)) {
	defer close(proc.done)
	defer proc.file.Close()
	var waitErr error
	for {
		kind, payload, err := readCoreFrame(proc.reader)
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, windows.ERROR_BROKEN_PIPE) {
				waitErr = nil
			} else {
				waitErr = err
			}
			break
		}
		switch kind {
		case coreFrameLog:
			line := strings.TrimRight(string(payload), "\r\n")
			if line != "" {
				e.handleLine(line, onLog, onEvent)
			}
		case coreFrameExit:
			var result coreHelperResult
			_ = json.Unmarshal(payload, &result)
			if result.Error != "" {
				waitErr = errors.New(result.Error)
			}
			goto done
		case coreFrameError:
			msg := strings.TrimSpace(string(payload))
			if msg == "" {
				msg = "组网内核异常退出"
			}
			waitErr = errors.New(msg)
			goto done
		}
	}
done:
	e.mu.Lock()
	exited := e.control == proc
	if exited {
		e.control = nil
		e.running = false
		e.pid = nil
	}
	e.mu.Unlock()
	if exited && onExit != nil {
		onExit(waitErr)
	}
}

func (p *coreHelperProcess) Stop() error {
	var stopErr error
	p.stopOne.Do(func() {
		p.writeMu.Lock()
		stopErr = writeCoreFrame(p.file, coreFrameStop, nil)
		p.writeMu.Unlock()
		if stopErr != nil {
			_ = p.file.Close()
		}
		select {
		case <-p.done:
		case <-time.After(3 * time.Second):
			_ = p.file.Close()
			select {
			case <-p.done:
			case <-time.After(time.Second):
			}
		}
	})
	return stopErr
}

func ensureProtectedDesktopKernel() (string, error) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return "", errors.New("组网内核助手需要管理员权限")
	}
	return prepareProtectedDesktopKernel()
}

func prepareProtectedDesktopKernel() (string, error) {
	base, err := platform.EnsureCoreHelperDataDir()
	if err != nil {
		return "", fmt.Errorf("准备组网内核目录失败：%w", err)
	}
	return extractProtectedDesktopKernel(base)
}

func extractProtectedDesktopKernel(base string) (string, error) {
	// 每次启动前重建内核目录，保证目录与文件权限来自受保护的父目录，
	// 且不复用可能被旧版本或预先创建目录篡改的文件。
	if err := os.RemoveAll(filepath.Join(base, "kernels")); err != nil {
		return "", fmt.Errorf("清理旧组网内核失败：%w", err)
	}
	dir := filepath.Join(base, "kernels", EmbeddedDesktopKernelVersion, "windows-x86_64")
	corePath := filepath.Join(dir, PlatformCoreName())
	for name, data := range map[string][]byte{
		PlatformCoreName(): embeddedDesktopCore,
		"Packet.dll":       embeddedDesktopPacketDLL,
		"wintun.dll":       embeddedDesktopWintunDLL,
		"WinDivert64.sys":  embeddedDesktopWinDivert,
		"easytier-cli.exe": embeddedDesktopCLI,
	} {
		if err := ensureEmbeddedFile(filepath.Join(dir, name), data, 0o755); err != nil {
			return "", err
		}
	}
	return corePath, nil
}

func launchProtectedCore(_ coreHelperRequest, args []string) (*exec.Cmd, error) {
	corePath, err := ensureProtectedDesktopKernel()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(corePath, args...)
	cmd.Dir = dirOf(corePath)
	prepareCommand(cmd)
	return cmd, nil
}

// RunWindowsCoreHelper 是 --core-helper 模式入口：以管理员身份启动内嵌内核，
// 通过当前用户专属管道把日志与退出状态转发给普通权限的主程序。
func RunWindowsCoreHelper() error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("组网内核助手需要管理员权限")
	}
	path, err := coreHelperPipePath()
	if err != nil {
		return err
	}
	handle, err := connectCoreHelperPipe(path)
	if err != nil {
		return fmt.Errorf("连接主程序内核管道失败：%w", err)
	}
	file := os.NewFile(uintptr(handle), path)
	if file == nil {
		windows.CloseHandle(handle)
		return errors.New("无法打开主程序内核管道")
	}
	defer file.Close()
	reader := bufio.NewReader(file)

	kind, payload, err := readCoreFrame(reader)
	if err != nil {
		return fmt.Errorf("读取主程序内核请求失败：%w", err)
	}
	if kind != coreFrameRequest {
		return errors.New("无效的主程序内核请求")
	}
	var req coreHelperRequest
	if err = json.Unmarshal(payload, &req); err != nil {
		_ = writeCoreFrame(file, coreFrameError, []byte("解析组网配置失败"))
		return err
	}
	args := BuildArgs(&req.Profile)
	if req.EventStream {
		args = append(args, "--event-stdout")
	}
	if err = serveCoreHelper(file, reader, req, args, launchProtectedCore); err != nil {
		// 如果尚未发送启动成功帧，向主程序补发错误信息，避免只能等待超时。
		_ = writeCoreFrame(file, coreFrameError, []byte(err.Error()))
		return err
	}
	return nil
}

type coreHelperLauncher func(req coreHelperRequest, args []string) (*exec.Cmd, error)

func serveCoreHelper(conn io.ReadWriteCloser, reader io.Reader, req coreHelperRequest, args []string, launch coreHelperLauncher) error {
	cmd, err := launch(req, args)
	if err != nil {
		return err
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd.Stdout = pw
	cmd.Stderr = pw

	var writeMu sync.Mutex
	send := func(kind byte, payload []byte) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return writeCoreFrame(conn, kind, payload)
	}
	if err = cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return fmt.Errorf("启动内核失败：%w", err)
	}
	_ = pw.Close()
	job := attachKillOnClose(cmd)
	started, _ := json.Marshal(coreHelperStarted{PID: cmd.Process.Pid})
	if err = send(coreFrameStarted, started); err != nil {
		_ = pr.Close()
		_ = killProcessTree(cmd, job)
		closeKillOnClose(job)
		_ = cmd.Wait()
		return err
	}

	pumpDone := make(chan struct{})
	go func() {
		defer close(pumpDone)
		buf := bufio.NewReaderSize(pr, 64*1024)
		for {
			line, readErr := buf.ReadString('\n')
			if len(line) > 0 {
				trimmed := strings.TrimRight(line, "\r\n")
				if trimmed != "" {
					if sendErr := send(coreFrameLog, []byte(trimmed)); sendErr != nil {
						_ = killProcessTree(cmd, job)
						return
					}
				}
			}
			if readErr != nil {
				return
			}
		}
	}()

	// 主程序退出（管道 EOF）或发送停止帧时立即结束内核进程树。
	controlDone := make(chan struct{})
	go func() {
		defer close(controlDone)
		for {
			kind, _, readErr := readCoreFrame(reader)
			if readErr != nil {
				_ = killProcessTree(cmd, job)
				return
			}
			if kind == coreFrameStop {
				_ = killProcessTree(cmd, job)
				return
			}
		}
	}()

	waitErr := cmd.Wait()
	_ = pr.Close()
	pumpStopped := false
	select {
	case <-pumpDone:
		pumpStopped = true
	case <-time.After(2 * time.Second):
	}
	result := coreHelperResult{}
	if waitErr != nil && !errors.Is(waitErr, os.ErrProcessDone) {
		result.Error = waitErr.Error()
	}
	payload, _ := json.Marshal(result)
	_ = send(coreFrameExit, payload)
	_ = conn.Close()
	controlStopped := false
	select {
	case <-controlDone:
		controlStopped = true
	case <-time.After(2 * time.Second):
	}
	if pumpStopped && controlStopped {
		closeKillOnClose(job)
	}
	return nil
}
