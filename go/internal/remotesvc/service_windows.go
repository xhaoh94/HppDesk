//go:build windows

// SPDX-License-Identifier: AGPL-3.0-only

package remotesvc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const maxFirstCommandBytes = 1 << 20

var (
	activeServiceMu sync.RWMutex
	activeService   *serviceState
)

// RunService connects the process to the Windows Service Control Manager and
// serves until the service is stopped. It must be called from main on Windows.
func RunService() error {
	name, err := windows.UTF16PtrFromString(ServiceName)
	if err != nil {
		return err
	}
	table := []windows.SERVICE_TABLE_ENTRY{
		{ServiceName: name, ServiceProc: serviceMainCallback},
		{},
	}
	return windows.StartServiceCtrlDispatcher(&table[0])
}

var (
	serviceMainCallback = syscall.NewCallback(serviceMain)
	serviceCtrlCallback = syscall.NewCallback(serviceControlHandler)
)

func serviceControlHandler(control, eventType uint32, eventData, context uintptr) uintptr {
	switch control {
	case windows.SERVICE_CONTROL_STOP, windows.SERVICE_CONTROL_SHUTDOWN:
		activeServiceMu.RLock()
		s := activeService
		activeServiceMu.RUnlock()
		if s != nil {
			s.requestStop()
		}
		return 0
	case windows.SERVICE_CONTROL_INTERROGATE:
		return 0
	default:
		return uintptr(windows.ERROR_CALL_NOT_IMPLEMENTED)
	}
}

type handleCloser struct {
	once sync.Once
	h    windows.Handle
	file *os.File
}

func (c *handleCloser) Close() {
	c.once.Do(func() {
		if c.file != nil {
			_ = c.file.Close()
			return
		}
		if c.h == 0 {
			return
		}
		// 取消阻塞在该句柄上的同步 ReadFile/WriteFile，避免 CloseHandle
		// 等待进行中的 I/O 而使连接转发或服务停止卡住。
		_ = windows.CancelIoEx(c.h, nil)
		_ = windows.CloseHandle(c.h)
	})
}

type serviceState struct {
	status windows.Handle

	mu        sync.Mutex
	stopEvent windows.Handle
	stopped   bool
	listen    *handleCloser
	conns     map[windows.Handle]*handleCloser
	procs     map[windows.Handle]struct{}
	launchMu  sync.Mutex
	wg        sync.WaitGroup
}

func serviceMain(argc uint32, argv uintptr) uintptr {
	name, err := windows.UTF16PtrFromString(ServiceName)
	if err != nil {
		return 0
	}
	status, err := windows.RegisterServiceCtrlHandlerEx(name, serviceCtrlCallback, 0)
	if err != nil {
		return 0
	}
	stopEvent, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0
	}
	s := &serviceState{
		status:    status,
		stopEvent: stopEvent,
		conns:     map[windows.Handle]*handleCloser{},
		procs:     map[windows.Handle]struct{}{},
	}
	activeServiceMu.Lock()
	activeService = s
	activeServiceMu.Unlock()
	defer func() {
		activeServiceMu.Lock()
		if activeService == s {
			activeService = nil
		}
		activeServiceMu.Unlock()
		_ = windows.CloseHandle(stopEvent)
	}()

	s.report(windows.SERVICE_START_PENDING, 0, 3000)
	pipeSD, err := windows.SecurityDescriptorFromString(servicePipeSDDL)
	if err != nil {
		s.report(windows.SERVICE_STOPPED, uint32(windows.ERROR_INVALID_SECURITY_DESCR), 0)
		return 0
	}
	pipeSA := windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: pipeSD,
	}

	sasOK := ensureSoftwareSasPolicy()
	var sasEvent windows.Handle
	if sasOK {
		sasEvent, sasOK = createSASEvent()
	}
	s.report(windows.SERVICE_RUNNING, 0, 0)

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.acceptLoop(pipeSA)
	}()
	if sasOK {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.sasLoop(sasEvent)
		}()
	} else if sasEvent != 0 {
		_ = windows.CloseHandle(sasEvent)
	}

	_, _ = windows.WaitForSingleObject(s.stopEvent, windows.INFINITE)
	s.requestStop()
	s.wg.Wait()
	s.report(windows.SERVICE_STOPPED, 0, 0)
	return 0
}

func (s *serviceState) report(state, exitCode, waitHint uint32) {
	status := windows.SERVICE_STATUS{
		ServiceType:   windows.SERVICE_WIN32_OWN_PROCESS,
		CurrentState:  state,
		Win32ExitCode: exitCode,
		WaitHint:      waitHint,
	}
	if state == windows.SERVICE_RUNNING {
		status.ControlsAccepted = windows.SERVICE_ACCEPT_STOP | windows.SERVICE_ACCEPT_SHUTDOWN
	}
	_ = windows.SetServiceStatus(s.status, &status)
}

func (s *serviceState) requestStop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return
	}
	s.stopped = true
	if s.stopEvent != 0 {
		_ = windows.SetEvent(s.stopEvent)
	}
	if s.listen != nil {
		s.listen.Close()
		s.listen = nil
	}
	for _, c := range s.conns {
		c.Close()
	}
	for p := range s.procs {
		_ = windows.TerminateProcess(p, 1)
	}
}

func (s *serviceState) isStopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopped
}

func (s *serviceState) trackConn(c *handleCloser, add bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if add {
		if s.stopped {
			return false
		}
		s.conns[c.h] = c
		return true
	}
	delete(s.conns, c.h)
	return true
}

func (s *serviceState) trackProc(h windows.Handle, add bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if add {
		s.procs[h] = struct{}{}
	} else {
		delete(s.procs, h)
		_ = windows.CloseHandle(h)
	}
}

func (s *serviceState) acceptLoop(sa windows.SecurityAttributes) {
	first := true
	for {
		if s.isStopped() {
			return
		}
		// 客户端句柄会在同一管道上同时转发命令与事件，必须使用重叠 I/O；
		// 同步句柄上的挂起读取会阻塞写入，导致远程会话和退出卡死。
		flags := uint32(windows.PIPE_ACCESS_DUPLEX | windows.FILE_FLAG_OVERLAPPED)
		if first {
			flags |= windows.FILE_FLAG_FIRST_PIPE_INSTANCE
		}
		name, err := windows.UTF16PtrFromString(HostPipeName)
		if err != nil {
			return
		}
		h, err := windows.CreateNamedPipe(name, flags,
			windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS,
			8, 64*1024, 64*1024, 0, &sa)
		if err != nil {
			if first {
				// 另一个进程抢先创建了这个名字的管道，或系统拒绝。不要
				// 降级为非 FIRST 实例，避免把高权限通道交到伪造管道上。
				return
			}
			time.Sleep(100 * time.Millisecond)
			continue
		}
		first = false

		closer := &handleCloser{h: h}
		s.mu.Lock()
		if s.stopped {
			s.mu.Unlock()
			closer.Close()
			return
		}
		s.listen = closer
		s.mu.Unlock()

		connectErr := connectNamedPipe(h)
		s.mu.Lock()
		if s.listen == closer {
			s.listen = nil
		}
		s.mu.Unlock()
		if s.isStopped() {
			closer.Close()
			return
		}
		if connectErr != nil {
			closer.Close()
			continue
		}
		s.wg.Add(1)
		go func(conn windows.Handle) {
			defer s.wg.Done()
			s.handleClient(conn)
		}(h)
	}
}

func connectNamedPipe(h windows.Handle) error {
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
	if _, err := windows.WaitForSingleObject(event, windows.INFINITE); err != nil {
		return err
	}
	var n uint32
	return windows.GetOverlappedResult(h, overlapped, &n, false)
}

func (s *serviceState) handleClient(conn windows.Handle) {
	file := os.NewFile(uintptr(conn), HostPipeName)
	if file == nil {
		_ = windows.CloseHandle(conn)
		return
	}
	closer := &handleCloser{h: conn, file: file}
	if !s.trackConn(closer, true) {
		closer.Close()
		return
	}
	defer func() {
		s.trackConn(closer, false)
		closer.Close()
	}()
	if err := validatePipeClient(conn); err != nil {
		sendErrorEvent(file, err.Error())
		return
	}
	line, rest, err := readFirstLine(file, 5*time.Second)
	if err != nil {
		sendErrorEvent(file, err.Error())
		return
	}
	var head struct {
		Op string `json:"op"`
	}
	if err := json.Unmarshal([]byte(line), &head); err != nil || head.Op != "host" {
		sendErrorEvent(file, "远程高权限服务仅支持被控端会话")
		return
	}
	if err := s.runHostWorker(file, line, rest, closer.Close); err != nil {
		sendErrorEvent(file, err.Error())
	}
}

func sendErrorEvent(conn io.Writer, detail string) {
	ev := struct {
		State  string
		Detail string
	}{State: "error", Detail: detail}
	data, err := json.Marshal(ev)
	if err != nil {
		return
	}
	data = append(data, '\n')
	_ = writeFull(conn, data)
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

func readFirstLine(conn io.Reader, timeout time.Duration) (string, []byte, error) {
	type result struct {
		line string
		rest []byte
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		line, rest, err := readLineRaw(conn, maxFirstCommandBytes)
		ch <- result{line, rest, err}
	}()
	select {
	case r := <-ch:
		return r.line, r.rest, r.err
	case <-time.After(timeout):
		// Closing conn is done by the caller's defer and unblocks the reader.
		return "", nil, errors.New("等待远程命令超时")
	}
}

func readLineRaw(r io.Reader, limit int) (string, []byte, error) {
	buf := make([]byte, 0, 4096)
	chunk := make([]byte, 4096)
	for {
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			if i > limit {
				return "", nil, errors.New("远程命令过大")
			}
			line := strings.TrimSuffix(string(buf[:i]), "\r")
			rest := append([]byte(nil), buf[i+1:]...)
			if strings.TrimSpace(line) == "" {
				buf = rest
				if len(buf) > limit {
					return "", nil, errors.New("远程命令过大")
				}
				continue
			}
			return line, rest, nil
		}
		if len(buf) > limit {
			return "", nil, errors.New("远程命令过大")
		}
		n, err := r.Read(chunk)
		if n > 0 {
			buf = append(buf, chunk[:n]...)
			continue
		}
		if err != nil {
			if len(buf) > 0 {
				return strings.TrimSuffix(string(buf), "\r"), nil, nil
			}
			return "", nil, errors.New("读取远程命令失败")
		}
		if n == 0 {
			if len(buf) > 0 {
				return strings.TrimSuffix(string(buf), "\r"), nil, nil
			}
			return "", nil, io.EOF
		}
	}
}

func validatePipeClient(pipe windows.Handle) error {
	var pid uint32
	if err := windows.GetNamedPipeClientProcessId(pipe, &pid); err != nil {
		return errors.New("无法识别远程控制端进程")
	}
	var clientSession uint32
	if err := windows.ProcessIdToSessionId(pid, &clientSession); err != nil {
		return errors.New("无法识别远程控制端会话")
	}
	active := windows.WTSGetActiveConsoleSessionId()
	if active == 0xFFFFFFFF || clientSession != active {
		return errors.New("控制端不在当前活动会话")
	}
	userToken, err := queryActiveUserToken(active)
	if err != nil {
		return errors.New("当前会话没有可用的登录用户")
	}
	defer userToken.Close()
	userInfo, err := userToken.GetTokenUser()
	if err != nil || userInfo.User.Sid == nil {
		return errors.New("无法读取当前登录用户")
	}
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return errors.New("无法校验控制端进程")
	}
	defer windows.CloseHandle(proc)
	var clientToken windows.Token
	if err := windows.OpenProcessToken(proc, windows.TOKEN_QUERY, &clientToken); err != nil {
		return errors.New("无法校验控制端身份")
	}
	defer clientToken.Close()
	clientInfo, err := clientToken.GetTokenUser()
	if err != nil || clientInfo.User.Sid == nil || !clientInfo.User.Sid.Equals(userInfo.User.Sid) {
		return errors.New("控制端账户与当前登录用户不一致")
	}
	return nil
}

func queryActiveUserToken(session uint32) (windows.Token, error) {
	var token windows.Token
	if err := windows.WTSQueryUserToken(session, &token); err != nil {
		return 0, err
	}
	return token, nil
}

func (s *serviceState) runHostWorker(client *os.File, firstLine string, rest []byte, closeClient func()) error {
	session := windows.WTSGetActiveConsoleSessionId()
	if session == 0xFFFFFFFF {
		return errors.New("当前没有活动控制台会话")
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("无法确定远程组件路径：%w", err)
	}
	worker := filepath.Join(filepath.Dir(exe), "hppet-remote.exe")
	if st, err := os.Stat(worker); err != nil || !st.Mode().IsRegular() {
		return errors.New("高权限远程服务缺少远程组件")
	}

	var stdinRead, stdinWrite, stdoutRead, stdoutWrite windows.Handle
	if err := windows.CreatePipe(&stdinRead, &stdinWrite, nil, 64*1024); err != nil {
		return fmt.Errorf("创建远程组件输入管道失败：%w", err)
	}
	if err := windows.CreatePipe(&stdoutRead, &stdoutWrite, nil, 64*1024); err != nil {
		windows.CloseHandle(stdinRead)
		windows.CloseHandle(stdinWrite)
		return fmt.Errorf("创建远程组件输出管道失败：%w", err)
	}
	closePipeHandle := func(h windows.Handle) {
		if h != 0 {
			_ = windows.CancelIoEx(h, nil)
			_ = windows.CloseHandle(h)
		}
	}
	var closeInR, closeInW, closeOutR, closeOutW sync.Once
	closeStdinRead := func() { closeInR.Do(func() { closePipeHandle(stdinRead) }) }
	closeStdinWrite := func() { closeInW.Do(func() { closePipeHandle(stdinWrite) }) }
	closeStdoutRead := func() { closeOutR.Do(func() { closePipeHandle(stdoutRead) }) }
	closeStdoutWrite := func() { closeOutW.Do(func() { closePipeHandle(stdoutWrite) }) }
	defer func() {
		closeStdinRead()
		closeStdinWrite()
		closeStdoutRead()
		closeStdoutWrite()
	}()

	token, err := sessionSystemToken(session)
	if err != nil {
		return fmt.Errorf("创建 SYSTEM 会话令牌失败：%w", err)
	}
	defer token.Close()

	var env *uint16
	flags := uint32(windows.CREATE_NO_WINDOW)
	if err := windows.CreateEnvironmentBlock(&env, token, false); err == nil {
		defer windows.DestroyEnvironmentBlock(env)
		flags |= windows.CREATE_UNICODE_ENVIRONMENT
	}
	desktop, _ := windows.UTF16PtrFromString(`winsta0\default`)
	cmdLine := windows.EscapeArg(worker) + " --worker"
	cmdPtr, _ := windows.UTF16PtrFromString(cmdLine)
	appPtr, _ := windows.UTF16PtrFromString(worker)
	dirPtr, _ := windows.UTF16PtrFromString(filepath.Dir(worker))
	nulName, _ := windows.UTF16PtrFromString("NUL")
	nulSA := windows.SecurityAttributes{
		Length:        uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		InheritHandle: 1,
	}
	nul, nulErr := windows.CreateFile(nulName, windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		&nulSA, windows.OPEN_EXISTING, 0, 0)
	if nulErr == nil {
		defer windows.CloseHandle(nul)
	}

	si := windows.StartupInfo{
		Desktop:   desktop,
		Flags:     windows.STARTF_USESTDHANDLES,
		StdInput:  stdinRead,
		StdOutput: stdoutWrite,
		StdErr:    stdoutWrite,
	}
	if nulErr == nil {
		si.StdErr = nul
	}
	si.Cb = uint32(unsafe.Sizeof(si))

	var pi windows.ProcessInformation
	s.launchMu.Lock()
	_ = windows.SetHandleInformation(stdinRead, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT)
	_ = windows.SetHandleInformation(stdoutWrite, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT)
	err = windows.CreateProcessAsUser(token, appPtr, cmdPtr, nil, nil, true, flags, env, dirPtr, &si, &pi)
	_ = windows.SetHandleInformation(stdinRead, windows.HANDLE_FLAG_INHERIT, 0)
	_ = windows.SetHandleInformation(stdoutWrite, windows.HANDLE_FLAG_INHERIT, 0)
	s.launchMu.Unlock()
	if err != nil {
		return fmt.Errorf("启动 SYSTEM 远程组件失败：%w", err)
	}
	_ = windows.CloseHandle(pi.Thread)
	// 父进程只保留 stdinWrite 与 stdoutRead，立即关闭继承给子进程的端。
	closeStdinRead()
	closeStdoutWrite()
	proc := pi.Process
	s.trackProc(proc, true)
	defer s.trackProc(proc, false)
	if s.isStopped() {
		// 服务在创建进程期间收到停止请求，此时 requestStop 尚未看到该进程。
		_ = windows.TerminateProcess(proc, 1)
		return errors.New("高权限远程服务正在停止")
	}

	initial := append([]byte(firstLine+"\n"), rest...)
	if err := writeAllHandle(stdinWrite, initial); err != nil {
		_ = windows.TerminateProcess(proc, 1)
		_, _ = windows.WaitForSingleObject(proc, 3000)
		return errors.New("向 SYSTEM 远程组件发送命令失败")
	}

	var copies sync.WaitGroup
	stdoutDone := make(chan struct{})
	copies.Add(1)
	go func() {
		defer copies.Done()
		defer close(stdoutDone)
		_ = copyHandleToWriter(client, stdoutRead)
	}()
	copies.Add(1)
	go func() {
		defer copies.Done()
		_ = copyReaderToHandle(stdinWrite, client)
		closeStdinWrite()
	}()

	waited := make(chan struct{})
	go func() {
		_, _ = windows.WaitForSingleObject(proc, windows.INFINITE)
		close(waited)
	}()
	<-waited
	// 先把 worker 退出前的最后事件（例如 error）完整转发给控制端。
	<-stdoutDone
	closeStdinWrite()
	closeClient()
	copies.Wait()
	closeStdoutRead()
	closeStdinRead()
	closeStdoutWrite()
	return nil
}

func sessionSystemToken(session uint32) (windows.Token, error) {
	// GetCurrentProcessToken 返回伪句柄，只能用于查询；复制令牌前必须打开真实句柄。
	var procToken windows.Token
	err := windows.OpenProcessToken(windows.CurrentProcess(),
		windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY|windows.TOKEN_ADJUST_PRIVILEGES, &procToken)
	if err != nil {
		return 0, err
	}
	defer procToken.Close()
	enablePrivilege(procToken, `SeTcbPrivilege`)
	enablePrivilege(procToken, `SeAssignPrimaryTokenPrivilege`)
	enablePrivilege(procToken, `SeIncreaseQuotaPrivilege`)
	var token windows.Token
	if err := windows.DuplicateTokenEx(procToken, windows.MAXIMUM_ALLOWED, nil,
		windows.SecurityImpersonation, windows.TokenPrimary, &token); err != nil {
		return 0, err
	}
	// SetTokenInformation 会用 ProbeForRead 按 ULONG 对齐检查缓冲区；
	// [4]byte 只有 1 字节对齐，编译器可能把它放在非 4 字节对齐位置，
	// 导致返回 ERROR_NOACCESS。使用 uint32 保证 4 字节对齐。
	raw := session
	if err := windows.SetTokenInformation(token, windows.TokenSessionId, (*byte)(unsafe.Pointer(&raw)), 4); err != nil {
		token.Close()
		return 0, err
	}
	return token, nil
}

func enablePrivilege(token windows.Token, name string) {
	ptr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return
	}
	var luid windows.LUID
	if err := windows.LookupPrivilegeValue(nil, ptr, &luid); err != nil {
		return
	}
	tp := windows.Tokenprivileges{PrivilegeCount: 1}
	tp.Privileges[0].Luid = luid
	tp.Privileges[0].Attributes = windows.SE_PRIVILEGE_ENABLED
	_ = windows.AdjustTokenPrivileges(token, false, &tp, 0, nil, nil)
}

func createSASEvent() (windows.Handle, bool) {
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;SY)(A;;GA;;;BA)")
	if err != nil {
		return 0, false
	}
	sa := &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}
	name, err := windows.UTF16PtrFromString(SasEventName)
	if err != nil {
		return 0, false
	}
	h, err := windows.CreateEvent(sa, 0, 0, name)
	if err != nil {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		return 0, false
	}
	return h, true
}

func ensureSoftwareSasPolicy() bool {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`,
		registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	value, _, err := key.GetIntegerValue("SoftwareSASGeneration")
	if err == nil {
		return value&1 != 0
	}
	if !errors.Is(err, registry.ErrNotExist) {
		return false
	}
	return key.SetDWordValue("SoftwareSASGeneration", 1) == nil
}

func invokeSendSAS() {
	dll := windows.NewLazySystemDLL("sas.dll")
	proc := dll.NewProc("SendSAS")
	if proc.Find() != nil {
		return
	}
	_, _, _ = proc.Call(0)
}

func (s *serviceState) sasLoop(event windows.Handle) {
	defer windows.CloseHandle(event)
	var last uint64
	for {
		handles := []windows.Handle{s.stopEvent, event}
		idx, err := windows.WaitForMultipleObjects(handles, false, windows.INFINITE)
		if err != nil || idx == windows.WAIT_OBJECT_0 {
			return
		}
		if idx == windows.WAIT_OBJECT_0+1 {
			now := uint64(time.Now().UnixMilli())
			if last == 0 || now-last >= 500 {
				last = now
				invokeSendSAS()
			}
		}
	}
}
