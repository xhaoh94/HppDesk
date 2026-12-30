//go:build windows

package platform

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// CoreHelperTaskName 是运行提权组网内核助手（--core-helper）的计划任务名。
// 主程序以普通权限运行，通过该任务或 UAC 单独提权组网内核。
const CoreHelperTaskName = "hppdesk-core-helper"

const coreHelperExeName = "hppdesk-core-helper.exe"

type coreHelperTask struct {
	Actions []struct {
		Command   string
		Arguments string
	} `xml:"Actions>Exec"`
	RunLevel string `xml:"Principals>Principal>RunLevel"`
}

func (t coreHelperTask) valid(exe string) bool {
	if len(t.Actions) != 1 || t.RunLevel != "HighestAvailable" {
		return false
	}
	return strings.EqualFold(filepath.Clean(strings.Trim(strings.TrimSpace(t.Actions[0].Command), `"`)), filepath.Clean(exe)) &&
		strings.TrimSpace(t.Actions[0].Arguments) == "--core-helper"
}

func coreHelperDir() (string, error) {
	base := strings.TrimSpace(os.Getenv("ProgramData"))
	if base == "" {
		sys, err := windows.GetSystemDirectory()
		if err != nil {
			return "", err
		}
		base = filepath.Join(filepath.Dir(filepath.Dir(sys)), "ProgramData")
	}
	return filepath.Join(base, "hppdesk"), nil
}

// EnsureCoreHelperDataDir 创建并加固 ProgramData\hppdesk 目录，返回其路径。
// 提权助手自身也调用它，确保首次 UAC 启动时目录权限同样受保护。
func EnsureCoreHelperDataDir() (string, error) {
	dir, err := coreHelperDir()
	if err != nil {
		return "", err
	}
	if err = secureCoreHelperDirectory(dir); err != nil {
		return "", err
	}
	return dir, nil
}

func coreHelperExecutablePath() (string, error) {
	dir, err := EnsureCoreHelperDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, coreHelperExeName), nil
}

// HandleCoreHelperMaintenance 处理安装器调用的提权助手安装/卸载命令。
func HandleCoreHelperMaintenance(arg string) bool {
	if arg != "--install-core-helper" && arg != "--remove-core-helper" {
		return false
	}
	if !IsElevated() {
		if err := relaunchAsAdmin(true, false); err != nil {
			os.Exit(1)
		}
		return true
	}
	var err error
	if arg == "--install-core-helper" {
		err = installCoreHelper()
	} else {
		err = removeCoreHelper()
	}
	if err != nil {
		os.Exit(1)
	}
	return true
}

func sameFileContent(a, b string) bool {
	ha, err := fileSHA256(a)
	if err != nil {
		return false
	}
	hb, err := fileSHA256(b)
	if err != nil {
		return false
	}
	return ha == hb
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func copyProtectedFile(src, dst string) error {
	if sameFileContent(src, dst) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), filepath.Base(dst)+".*.part")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err = io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Chmod(0o755); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	tmpPtr, err := windows.UTF16PtrFromString(tmpName)
	if err != nil {
		return err
	}
	dstPtr, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	for i := 0; i < 20; i++ {
		if err = windows.MoveFileEx(tmpPtr, dstPtr, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		return fmt.Errorf("写入组网内核助手失败：%w", err)
	}
	cleanup = false
	return nil
}

func coreHelperTaskXML(exe, sid string) []byte {
	var path strings.Builder
	_ = xml.EscapeText(&path, []byte(exe))
	doc := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <Triggers />
  <Principals><Principal id="User"><UserId>%s</UserId><LogonType>InteractiveToken</LogonType><RunLevel>HighestAvailable</RunLevel></Principal></Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <Enabled>true</Enabled>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <AllowStartOnDemand>true</AllowStartOnDemand>
  </Settings>
  <Actions Context="User"><Exec><Command>%s</Command><Arguments>--core-helper</Arguments></Exec></Actions>
</Task>`, sid, path.String())
	units := utf16Encode("\ufeff" + doc)
	data := make([]byte, len(units)*2)
	for i, v := range units {
		binary.LittleEndian.PutUint16(data[i*2:], v)
	}
	return data
}

func utf16Encode(s string) []uint16 {
	units := make([]uint16, 0, len(s))
	for _, r := range s {
		if r <= 0xFFFF {
			units = append(units, uint16(r))
			continue
		}
		r -= 0x10000
		units = append(units, uint16(0xD800+(r>>10)), uint16(0xDC00+(r&0x3FF)))
	}
	return units
}

// secureCoreHelperDirectory 让 ProgramData\hppdesk 只允许管理员/SYSTEM 修改，
// 当前用户只能读取和执行；避免普通权限进程替换提权助手或内核文件。
func secureCoreHelperDirectory(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	system, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err != nil {
		return err
	}
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return err
	}
	trustee := func(sid *windows.SID, kind windows.TRUSTEE_TYPE, mask windows.ACCESS_MASK) windows.EXPLICIT_ACCESS {
		return windows.EXPLICIT_ACCESS{
			AccessPermissions: mask,
			AccessMode:        windows.GRANT_ACCESS,
			Inheritance:       windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
			Trustee: windows.TRUSTEE{
				TrusteeForm:  windows.TRUSTEE_IS_SID,
				TrusteeType:  kind,
				TrusteeValue: windows.TrusteeValueFromSID(sid),
			},
		}
	}
	entries := []windows.EXPLICIT_ACCESS{
		trustee(system, windows.TRUSTEE_IS_WELL_KNOWN_GROUP, windows.GENERIC_ALL),
		trustee(admins, windows.TRUSTEE_IS_GROUP, windows.GENERIC_ALL),
		trustee(user.User.Sid, windows.TRUSTEE_IS_USER, windows.GENERIC_READ|windows.GENERIC_EXECUTE),
	}
	acl, err := windows.ACLFromEntries(entries, nil)
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, acl, nil)
}

func installCoreHelper() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	target, err := coreHelperExecutablePath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(target)
	// 结束可能仍在运行的旧助手，其 Job Object 会同步终止旧内核，避免文件被占用。
	_, _ = taskCommand("/End", "/TN", CoreHelperTaskName)
	time.Sleep(200 * time.Millisecond)
	// 升级时清空旧内核目录，避免继承自旧版本或预先存在目录的文件权限继续生效。
	if err = os.RemoveAll(filepath.Join(dir, "kernels")); err != nil {
		return fmt.Errorf("清理旧组网内核失败：%w", err)
	}
	if err = copyProtectedFile(exe, target); err != nil {
		return err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	f, err := os.CreateTemp("", "hppdesk-core-task-*.xml")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(coreHelperTaskXML(target, user.User.Sid.String())); err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	out, err := taskCommand("/Create", "/TN", CoreHelperTaskName, "/XML", name, "/F")
	if err != nil {
		return fmt.Errorf("注册组网内核助手任务失败：%w %s", err, strings.TrimSpace(decodeSchtasksOutput(out)))
	}
	check, err := taskCommand("/Query", "/TN", CoreHelperTaskName, "/XML")
	if err != nil {
		return fmt.Errorf("校验组网内核助手任务失败：%w", err)
	}
	var task coreHelperTask
	if err = xml.Unmarshal(stripUTF16XML(check), &task); err != nil || !task.valid(target) {
		return errors.New("组网内核助手任务校验失败")
	}
	return nil
}

func stripUTF16XML(data []byte) []byte {
	if len(data) >= 2 && (data[0] == 0xFF && data[1] == 0xFE || data[0] == '<' && data[1] == 0) {
		text := decodeSchtasksOutput(data)
		if i := strings.Index(text, "<Task"); i >= 0 {
			return []byte(text[i:])
		}
	}
	text := decodeSchtasksOutput(data)
	if i := strings.Index(text, "<Task"); i >= 0 {
		return []byte(text[i:])
	}
	return data
}

func removeCoreHelper() error {
	out, err := taskCommand("/Delete", "/TN", CoreHelperTaskName, "/F")
	if err != nil {
		msg := strings.TrimSpace(decodeSchtasksOutput(out))
		if exit, ok := err.(interface{ ExitCode() int }); !ok || exit.ExitCode() != 1 || !taskNotFound(msg) {
			return fmt.Errorf("删除组网内核助手任务失败：%w %s", err, msg)
		}
	}
	if dir, dirErr := coreHelperDir(); dirErr == nil {
		// 任务已删除；残留文件（例如助手的旧副本）尽力清理，不影响卸载成功。
		_ = os.RemoveAll(dir)
	}
	return nil
}

// repairAutoStartTask 在安装/更新提权维护后修复旧版 HighestAvailable 自启任务。
func repairAutoStartTask() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if !installedExecutable(exe) {
		return nil
	}
	t, err := readTask()
	if err != nil {
		return err
	}
	if !t.needsRepair(exe) {
		return nil
	}
	return registerTask(exe)
}
