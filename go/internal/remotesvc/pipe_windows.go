//go:build windows

// SPDX-License-Identifier: AGPL-3.0-only

// Package remotesvc implements the Windows high-privilege remote service and
// its per-connection interactive SYSTEM worker bridge.
package remotesvc

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

const (
	// ServiceName is the SCM service name registered by the installer.
	ServiceName = "HppDeskRemote"
	// ServiceDisplayName is shown in Services / Task Manager.
	ServiceDisplayName = "HppDesk Remote Service"
	// ServiceDescription explains why a LocalSystem service is needed.
	ServiceDescription = "允许 HppDesk 远程操作管理员窗口、UAC 提权提示和 Windows 锁屏界面。"
	// HostPipeName is the named pipe accepted by the service.
	HostPipeName = `\\.\pipe\hppdesk-remote-host`
	// SasEventName is signalled by a SYSTEM host worker to request Ctrl+Alt+Del.
	SasEventName = `Global\HppDeskRemote.SendSAS`
)

const servicePipeSDDL = "O:SYG:SYD:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GRGW;;;AU)"

// DialHost opens the service host pipe. The returned duplex stream carries the
// same newline-delimited JSON protocol as the local hppet-remote --worker pipe.
func DialHost() (io.ReadWriteCloser, error) {
	ptr, err := windows.UTF16PtrFromString(HostPipeName)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		h, err := windows.CreateFile(ptr, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil,
			windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
		if err == nil {
			if verifyErr := verifyPipeServerSystem(h); verifyErr != nil {
				windows.CloseHandle(h)
				return nil, verifyErr
			}
			file := os.NewFile(uintptr(h), HostPipeName)
			if file == nil {
				windows.CloseHandle(h)
				return nil, errors.New("无法打开高权限远程服务管道")
			}
			return &pipeConn{file: file}, nil
		}
		if time.Now().After(deadline) || (!errors.Is(err, windows.ERROR_FILE_NOT_FOUND) && !errors.Is(err, windows.ERROR_PIPE_BUSY)) {
			if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PIPE_BUSY) {
				return nil, errors.New("高权限远程服务未运行")
			}
			return nil, fmt.Errorf("无法连接高权限远程服务：%w", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// TriggerSAS asks the service process to invoke SendSAS(Ctrl+Alt+Del).
func TriggerSAS() error {
	name, err := windows.UTF16PtrFromString(SasEventName)
	if err != nil {
		return err
	}
	event, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name)
	if err != nil {
		return errors.New("被控端未启用 Ctrl+Alt+Del 发送")
	}
	defer windows.CloseHandle(event)
	if err := windows.SetEvent(event); err != nil {
		return fmt.Errorf("发送 Ctrl+Alt+Del 失败：%w", err)
	}
	return nil
}

func verifyPipeServerSystem(h windows.Handle) error {
	sd, err := windows.GetSecurityInfo(h, windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("无法校验高权限远程服务身份：%w", err)
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil || !owner.IsWellKnown(windows.WinLocalSystemSid) {
		return errors.New("高权限远程服务身份校验失败")
	}
	return nil
}

type pipeConn struct {
	file      *os.File
	closeOnce sync.Once
}

func (c *pipeConn) Read(p []byte) (int, error) {
	return c.file.Read(p)
}

func (c *pipeConn) Write(p []byte) (int, error) {
	return c.file.Write(p)
}

func (c *pipeConn) Close() error {
	c.closeOnce.Do(func() { _ = c.file.Close() })
	return nil
}

func writeAllHandle(h windows.Handle, data []byte) error {
	for len(data) > 0 {
		var n uint32
		if err := windows.WriteFile(h, data, &n, nil); err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	return nil
}

func copyHandle(dst, src windows.Handle) error {
	buf := make([]byte, 32*1024)
	for {
		var n uint32
		err := windows.ReadFile(src, buf, &n, nil)
		if n > 0 {
			if writeErr := writeAllHandle(dst, buf[:n]); writeErr != nil {
				return writeErr
			}
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.EOF
		}
	}
}

func copyHandleToWriter(dst io.Writer, src windows.Handle) error {
	buf := make([]byte, 32*1024)
	for {
		var n uint32
		err := windows.ReadFile(src, buf, &n, nil)
		if n > 0 {
			if writeErr := writeFull(dst, buf[:n]); writeErr != nil {
				return writeErr
			}
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.EOF
		}
	}
}

func copyReaderToHandle(dst windows.Handle, src io.Reader) error {
	buf := make([]byte, 32*1024)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			if writeErr := writeAllHandle(dst, buf[:n]); writeErr != nil {
				return writeErr
			}
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.EOF
		}
	}
}
