//go:build windows

// SPDX-License-Identifier: AGPL-3.0-only

package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"hppet/internal/remotesvc"
)

const remoteServiceExeName = "hppet-remote.exe"
const remoteServiceMediaName = "hppet-media.dll"

// RemoteServiceStatus reports whether the Windows high-privilege remote
// service is installed and running.
func RemoteServiceStatus() (installed, running bool) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false, false
	}
	defer windows.CloseServiceHandle(scm)
	name, err := windows.UTF16PtrFromString(remotesvc.ServiceName)
	if err != nil {
		return false, false
	}
	svc, err := windows.OpenService(scm, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return false, false
	}
	defer windows.CloseServiceHandle(svc)
	ssp, err := queryServiceStatusProcess(svc)
	if err != nil {
		return true, false
	}
	return true, ssp.CurrentState == windows.SERVICE_RUNNING
}

// RemoteServiceAvailable reports whether the configured privileged host
// worker transport is ready and its installed components match the bundled
// ones. An outdated service binary must not carry privileged sessions.
func RemoteServiceAvailable() bool {
	installed, running := RemoteServiceStatus()
	return installed && running && remoteServiceComponentsCurrent()
}

// EnsureRemoteServiceEnabled makes sure the Windows high-privilege remote
// service is installed, running and up to date. It prompts for elevation only
// when the service is missing, stopped or its bundled components changed, so
// toggling remote access again does not show UAC.
func EnsureRemoteServiceEnabled() error {
	installed, running := RemoteServiceStatus()
	if installed && running && remoteServiceComponentsCurrent() {
		return nil
	}
	return SetRemoteServiceEnabled(true)
}

func remoteServiceComponentsCurrent() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	return remoteServiceComponentsMatch(filepath.Dir(exe))
}

// remoteServiceComponentsMatch 报告受保护目录中的服务组件是否与主程序
// 同目录下的内置组件一致，避免升级开发版后继续运行旧服务协议。
func remoteServiceComponentsMatch(srcDir string) bool {
	target, err := remoteServiceBinaryPath()
	if err != nil {
		return false
	}
	mediaTarget := filepath.Join(filepath.Dir(target), remoteServiceMediaName)
	return sameFileContent(filepath.Join(srcDir, remoteServiceExeName), target) &&
		sameFileContent(filepath.Join(srcDir, remoteServiceMediaName), mediaTarget)
}

// SetRemoteServiceEnabled installs/starts or stops/removes the Windows
// high-privilege remote service, prompting for elevation when necessary.
func SetRemoteServiceEnabled(enabled bool) error {
	if !IsElevated() {
		arg := "--install-remote-service"
		if !enabled {
			arg = "--remove-remote-service"
		}
		return runElevatedMaintenance(arg)
	}
	if enabled {
		return installRemoteService()
	}
	return removeRemoteService()
}

// HandleRemoteServiceMaintenance handles the elevated maintenance commands
// used by the settings page and installer.
func HandleRemoteServiceMaintenance(arg string) bool {
	if arg != "--install-remote-service" && arg != "--remove-remote-service" {
		return false
	}
	if !IsElevated() {
		if err := relaunchAsAdmin(true, false); err != nil {
			os.Exit(1)
		}
		return true
	}
	var err error
	if arg == "--install-remote-service" {
		err = installRemoteService()
	} else {
		err = removeRemoteService()
	}
	if err != nil {
		os.Exit(1)
	}
	return true
}

func remoteServiceBinaryPath() (string, error) {
	dir, err := coreHelperDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, remoteServiceExeName), nil
}

func queryServiceStatusProcess(svc windows.Handle) (windows.SERVICE_STATUS_PROCESS, error) {
	var ssp windows.SERVICE_STATUS_PROCESS
	var needed uint32
	err := windows.QueryServiceStatusEx(svc, windows.SC_STATUS_PROCESS_INFO,
		(*byte)(unsafe.Pointer(&ssp)), uint32(unsafe.Sizeof(ssp)), &needed)
	return ssp, err
}

func waitServiceState(svc windows.Handle, desired uint32, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		ssp, err := queryServiceStatusProcess(svc)
		if err != nil {
			return err
		}
		if ssp.CurrentState == desired {
			return nil
		}
		if ssp.CurrentState == windows.SERVICE_STOPPED && desired != windows.SERVICE_STOPPED {
			return errors.New("服务已停止")
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待服务状态超时（当前状态 %d）", ssp.CurrentState)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func stopRemoteServiceForUpdate() error {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return fmt.Errorf("无法连接服务管理器：%w", err)
	}
	defer windows.CloseServiceHandle(scm)
	name, err := windows.UTF16PtrFromString(remotesvc.ServiceName)
	if err != nil {
		return err
	}
	svc, err := windows.OpenService(scm, name, windows.SERVICE_STOP|windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("无法打开高权限远程服务：%w", err)
	}
	defer windows.CloseServiceHandle(svc)
	ssp, err := queryServiceStatusProcess(svc)
	if err != nil {
		return fmt.Errorf("无法查询高权限远程服务：%w", err)
	}
	if ssp.CurrentState == windows.SERVICE_STOPPED {
		return nil
	}
	if ssp.CurrentState != windows.SERVICE_STOP_PENDING {
		var status windows.SERVICE_STATUS
		if err := windows.ControlService(svc, windows.SERVICE_CONTROL_STOP, &status); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			return fmt.Errorf("停止旧版高权限远程服务失败：%w", err)
		}
	}
	if err := waitServiceState(svc, windows.SERVICE_STOPPED, 12*time.Second); err != nil {
		return fmt.Errorf("停止旧版高权限远程服务超时：%w", err)
	}
	return nil
}

func installRemoteService() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	srcDir := filepath.Dir(exe)
	srcRemote := filepath.Join(srcDir, remoteServiceExeName)
	srcMedia := filepath.Join(srcDir, remoteServiceMediaName)
	for _, path := range []string{srcRemote, srcMedia} {
		st, statErr := os.Stat(path)
		if statErr != nil || !st.Mode().IsRegular() {
			return fmt.Errorf("缺少远程服务组件：%s", path)
		}
	}
	if _, err = EnsureCoreHelperDataDir(); err != nil {
		return fmt.Errorf("准备受保护服务目录失败：%w", err)
	}
	target, err := remoteServiceBinaryPath()
	if err != nil {
		return err
	}
	mediaTarget := filepath.Join(filepath.Dir(target), remoteServiceMediaName)
	if err = stopRemoteServiceForUpdate(); err != nil {
		return err
	}
	if err = copyProtectedFile(srcRemote, target); err != nil {
		return fmt.Errorf("写入高权限远程服务组件失败：%w", err)
	}
	if err = copyProtectedFile(srcMedia, mediaTarget); err != nil {
		return fmt.Errorf("写入高权限远程媒体组件失败：%w", err)
	}

	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT|windows.SC_MANAGER_CREATE_SERVICE)
	if err != nil {
		return fmt.Errorf("无法连接服务管理器：%w", err)
	}
	defer windows.CloseServiceHandle(scm)
	name, err := windows.UTF16PtrFromString(remotesvc.ServiceName)
	if err != nil {
		return err
	}
	display, err := windows.UTF16PtrFromString(remotesvc.ServiceDisplayName)
	if err != nil {
		return err
	}
	binPath, err := windows.UTF16PtrFromString(`"` + target + `" --service`)
	if err != nil {
		return err
	}
	svc, err := windows.OpenService(scm, name, windows.SERVICE_ALL_ACCESS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		svc, err = windows.CreateService(scm, name, display, windows.SERVICE_ALL_ACCESS,
			windows.SERVICE_WIN32_OWN_PROCESS, windows.SERVICE_AUTO_START, windows.SERVICE_ERROR_NORMAL,
			binPath, nil, nil, nil, nil, nil)
	} else if err == nil {
		err = windows.ChangeServiceConfig(svc, windows.SERVICE_WIN32_OWN_PROCESS, windows.SERVICE_AUTO_START,
			windows.SERVICE_ERROR_NORMAL, binPath, nil, nil, nil, nil, nil, display)
	}
	if err != nil {
		return fmt.Errorf("注册高权限远程服务失败：%w", err)
	}
	defer windows.CloseServiceHandle(svc)
	desc, _ := windows.UTF16PtrFromString(remotesvc.ServiceDescription)
	description := windows.SERVICE_DESCRIPTION{Description: desc}
	_ = windows.ChangeServiceConfig2(svc, windows.SERVICE_CONFIG_DESCRIPTION, (*byte)(unsafe.Pointer(&description)))
	if err = setRemoteServiceSecurity(svc); err != nil {
		return fmt.Errorf("设置高权限远程服务访问权限失败：%w", err)
	}
	if err = windows.StartService(svc, 0, nil); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		return fmt.Errorf("启动高权限远程服务失败：%w", err)
	}
	if err = waitServiceState(svc, windows.SERVICE_RUNNING, 10*time.Second); err != nil {
		return fmt.Errorf("高权限远程服务未能启动：%w", err)
	}
	return nil
}

func setRemoteServiceSecurity(svc windows.Handle) error {
	system, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err != nil {
		return err
	}
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return err
	}
	auth, err := windows.CreateWellKnownSid(windows.WinAuthenticatedUserSid)
	if err != nil {
		return err
	}
	entry := func(sid *windows.SID, kind windows.TRUSTEE_TYPE, mask windows.ACCESS_MASK) windows.EXPLICIT_ACCESS {
		return windows.EXPLICIT_ACCESS{
			AccessPermissions: mask,
			AccessMode:        windows.GRANT_ACCESS,
			Inheritance:       windows.NO_INHERITANCE,
			Trustee: windows.TRUSTEE{
				TrusteeForm:  windows.TRUSTEE_IS_SID,
				TrusteeType:  kind,
				TrusteeValue: windows.TrusteeValueFromSID(sid),
			},
		}
	}
	acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{
		entry(system, windows.TRUSTEE_IS_WELL_KNOWN_GROUP, windows.SERVICE_ALL_ACCESS),
		entry(admins, windows.TRUSTEE_IS_GROUP, windows.SERVICE_ALL_ACCESS),
		entry(auth, windows.TRUSTEE_IS_WELL_KNOWN_GROUP, windows.SERVICE_START|windows.SERVICE_QUERY_STATUS|windows.SERVICE_QUERY_CONFIG),
	}, nil)
	if err != nil {
		return err
	}
	return windows.SetSecurityInfo(svc, windows.SE_SERVICE, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

func removeRemoteService() error {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return fmt.Errorf("无法连接服务管理器：%w", err)
	}
	name, err := windows.UTF16PtrFromString(remotesvc.ServiceName)
	if err != nil {
		windows.CloseServiceHandle(scm)
		return err
	}
	svc, err := windows.OpenService(scm, name, windows.SERVICE_STOP|windows.SERVICE_QUERY_STATUS|windows.DELETE)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		windows.CloseServiceHandle(scm)
		removeRemoteServiceFiles()
		return nil
	}
	if err != nil {
		windows.CloseServiceHandle(scm)
		return fmt.Errorf("无法打开高权限远程服务：%w", err)
	}
	ssp, statusErr := queryServiceStatusProcess(svc)
	if statusErr == nil && ssp.CurrentState != windows.SERVICE_STOPPED {
		if ssp.CurrentState != windows.SERVICE_STOP_PENDING {
			var status windows.SERVICE_STATUS
			if err := windows.ControlService(svc, windows.SERVICE_CONTROL_STOP, &status); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
				windows.CloseServiceHandle(svc)
				windows.CloseServiceHandle(scm)
				return fmt.Errorf("停止高权限远程服务失败：%w", err)
			}
		}
		if err := waitServiceState(svc, windows.SERVICE_STOPPED, 12*time.Second); err != nil {
			windows.CloseServiceHandle(svc)
			windows.CloseServiceHandle(scm)
			return fmt.Errorf("停止高权限远程服务超时：%w", err)
		}
	}
	if err := windows.DeleteService(svc); err != nil && !errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
		windows.CloseServiceHandle(svc)
		windows.CloseServiceHandle(scm)
		return fmt.Errorf("删除高权限远程服务失败：%w", err)
	}
	windows.CloseServiceHandle(svc)
	windows.CloseServiceHandle(scm)
	removeRemoteServiceFiles()
	return nil
}

func removeRemoteServiceFiles() {
	target, err := remoteServiceBinaryPath()
	if err != nil {
		return
	}
	dir := filepath.Dir(target)
	for _, path := range []string{target, filepath.Join(dir, remoteServiceMediaName)} {
		for range 20 {
			if err := os.Remove(path); err == nil || errors.Is(err, os.ErrNotExist) {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
}
