//go:build windows && amd64 && cgo

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"errors"
	"runtime"
	"strings"
	"sync"

	"golang.org/x/sys/windows"

	"hppet/internal/remotesvc"
)

var (
	advapi32                    = windows.NewLazySystemDLL("advapi32.dll")
	procImpersonateLoggedOnUser = advapi32.NewProc("ImpersonateLoggedOnUser")
	systemWorkerOnce            sync.Once
	systemWorkerCached          bool
)

// windowsSystemWorker reports whether this process is the interactive SYSTEM
// worker launched by the HppDeskRemote service.
func windowsSystemWorker() bool {
	systemWorkerOnce.Do(func() {
		user, err := windows.GetCurrentProcessToken().GetTokenUser()
		systemWorkerCached = err == nil && user.User.Sid != nil &&
			user.User.Sid.IsWellKnown(windows.WinLocalSystemSid)
	})
	return systemWorkerCached
}

func privilegedHost() bool { return windowsSystemWorker() }

func sendHostSAS() error { return remotesvc.TriggerSAS() }

func activeSessionUserToken() (windows.Token, error) {
	session := windows.WTSGetActiveConsoleSessionId()
	if session == 0xFFFFFFFF {
		return 0, errors.New("当前没有活动控制台会话")
	}
	var token windows.Token
	if err := windows.WTSQueryUserToken(session, &token); err != nil {
		return 0, err
	}
	return token, nil
}

func activeSessionUserSID() (*windows.SID, error) {
	token, err := activeSessionUserToken()
	if err != nil {
		return nil, err
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil || user.User.Sid == nil {
		return nil, errors.New("无法读取当前登录用户")
	}
	return user.User.Sid.Copy()
}

func activeSessionUserSAMAccount() (string, error) {
	sid, err := activeSessionUserSID()
	if err != nil {
		return "", err
	}
	account, domain, _, err := sid.LookupAccount("")
	if err != nil || account == "" {
		return "", errors.New("无法解析当前登录用户")
	}
	if domain == "" {
		return account, nil
	}
	return domain + `\` + account, nil
}

func sessionUserHome() (string, error) {
	token, err := activeSessionUserToken()
	if err != nil {
		return "", err
	}
	defer token.Close()
	home, err := token.KnownFolderPath(windows.FOLDERID_Profile, 0)
	if err != nil || strings.TrimSpace(home) == "" {
		return "", errors.New("无法确定当前用户主目录")
	}
	return home, nil
}

// impersonateActiveUser switches the current locked OS thread to the active
// session user so file operations inherit that user's identity and ACLs.
func impersonateActiveUser() (func(), error) {
	token, err := activeSessionUserToken()
	if err != nil {
		return nil, err
	}
	runtime.LockOSThread()
	r1, _, callErr := procImpersonateLoggedOnUser.Call(uintptr(token))
	if r1 == 0 {
		runtime.UnlockOSThread()
		token.Close()
		if callErr == windows.ERROR_SUCCESS {
			callErr = errors.New("模拟登录用户失败")
		}
		return nil, callErr
	}
	return func() {
		_ = windows.RevertToSelf()
		token.Close()
		runtime.UnlockOSThread()
	}, nil
}
