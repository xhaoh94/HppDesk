//go:build windows

package platform

import (
	"context"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const taskName = "hppet-autostart"

// 旧版曾使用过不同的安装标识；读取安装目录时一并兼容，避免卸载/同步自启
// 因找不到主程序而被误判为非安装版。
var installKeys = []string{
	`Software\Microsoft\Windows\CurrentVersion\Uninstall\com.hplusplus.hppdesk`,
	`Software\Microsoft\Windows\CurrentVersion\Uninstall\com.ylk.hppet`,
	`Software\Microsoft\Windows\CurrentVersion\Uninstall\hppet`,
}

type loginTask struct {
	XMLName xml.Name `xml:"Task"`
	Exec    []struct {
		Command   string
		Arguments string
	} `xml:"Actions>Exec"`
	Logon []struct {
		Enabled *bool
		UserID  string `xml:"UserId"`
	} `xml:"Triggers>LogonTrigger"`
	Settings struct {
		Enabled                    *bool
		DisallowStartIfOnBatteries *bool
		StopIfGoingOnBatteries     *bool
		ExecutionTimeLimit         string
	}
	RunLevel string `xml:"Principals>Principal>RunLevel"`
}

func (t loginTask) path() string {
	if len(t.Exec) != 1 {
		return ""
	}
	return strings.Trim(strings.TrimSpace(t.Exec[0].Command), `"`)
}

func (t loginTask) belongsToApp() bool {
	path := t.path()
	if !filepath.IsAbs(path) {
		return false
	}
	name := filepath.Base(path)
	args := strings.TrimSpace(t.Exec[0].Arguments)
	return (args == "" || args == "--autostart") &&
		(strings.EqualFold(name, "hppdesk.exe") || strings.EqualFold(name, "hppet.exe") || strings.EqualFold(name, "hppet-desktop.exe"))
}

func (t loginTask) enabled() bool {
	return len(t.Logon) == 1 && (t.Logon[0].Enabled == nil || *t.Logon[0].Enabled) &&
		(t.Settings.Enabled == nil || *t.Settings.Enabled)
}

func (t loginTask) current(exe string) bool {
	return t.enabled() && t.path() != "" && strings.EqualFold(filepath.Clean(t.path()), filepath.Clean(exe)) &&
		strings.TrimSpace(t.Exec[0].Arguments) == "--autostart"
}

func (t loginTask) runLevel() string {
	level := strings.TrimSpace(t.RunLevel)
	if level == "" {
		// schtasks /XML 会省略默认的 LeastPrivilege，缺省不是“需要提权”。
		return "LeastPrivilege"
	}
	return level
}

func (t loginTask) needsRepair(exe string) bool {
	if !t.belongsToApp() || !t.enabled() {
		return false
	}
	s := t.Settings
	// 这三项缺省时，计划任务会限制电池供电及最长运行时间。
	return !t.current(exe) || t.Logon[0].UserID == "" || !strings.EqualFold(t.runLevel(), "LeastPrivilege") ||
		s.DisallowStartIfOnBatteries == nil || *s.DisallowStartIfOnBatteries ||
		s.StopIfGoingOnBatteries == nil || *s.StopIfGoingOnBatteries ||
		s.ExecutionTimeLimit != "PT0S"
}

func taskCommand(args ...string) ([]byte, error) {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(sys, "schtasks.exe"), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd.CombinedOutput()
}

func parseTask(data []byte) (loginTask, error) {
	var task loginTask
	text := decodeSchtasksOutput(data)
	// 输出流可能已经被控制台转换编码，去掉此时不再适用的 XML 编码声明。
	if i := strings.Index(text, "<Task"); i >= 0 {
		text = text[i:]
	}
	err := xml.Unmarshal([]byte(text), &task)
	return task, err
}

// schtasks 对「不存在」和「访问被拒绝」都返回 1，按系统消息区分。
func taskNotFound(message string) bool {
	var buf [256]uint16
	for _, lang := range []uint32{0, 0x0409} { // 本地化或英文的系统工具
		n, err := windows.FormatMessage(windows.FORMAT_MESSAGE_FROM_SYSTEM|windows.FORMAT_MESSAGE_IGNORE_INSERTS,
			0, uint32(windows.ERROR_FILE_NOT_FOUND), lang, buf[:], nil)
		if err == nil && n > 0 && strings.HasSuffix(strings.TrimSpace(message), strings.TrimSpace(windows.UTF16ToString(buf[:n]))) {
			return true
		}
	}
	return false
}

func readTask() (loginTask, error) {
	out, err := taskCommand("/Query", "/TN", taskName, "/XML")
	if err != nil {
		msg := strings.TrimSpace(decodeSchtasksOutput(out))
		if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 && taskNotFound(msg) {
			return loginTask{}, nil
		}
		return loginTask{}, fmt.Errorf("读取开机自启失败：%w %s", err, msg)
	}
	return parseTask(out)
}

func AutoStartEnabled() bool {
	task, err := readTask()
	exe, exeErr := os.Executable()
	return err == nil && exeErr == nil && task.current(exe)
}

func taskXML(exe, sid string) []byte {
	var path strings.Builder
	_ = xml.EscapeText(&path, []byte(exe))
	doc := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <Triggers><LogonTrigger><Enabled>true</Enabled><UserId>%s</UserId></LogonTrigger></Triggers>
  <Principals><Principal id="User"><UserId>%s</UserId><LogonType>InteractiveToken</LogonType><RunLevel>LeastPrivilege</RunLevel></Principal></Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <Enabled>true</Enabled>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
  </Settings>
  <Actions Context="User"><Exec><Command>%s</Command><Arguments>--autostart</Arguments></Exec></Actions>
</Task>`, sid, sid, path.String())
	units := utf16.Encode([]rune("\ufeff" + doc))
	data := make([]byte, len(units)*2)
	for i, v := range units {
		binary.LittleEndian.PutUint16(data[i*2:], v)
	}
	return data
}

func registerTask(exe string) error {
	if !IsElevated() {
		return fmt.Errorf("设置开机自启需要管理员权限，请先以管理员身份运行")
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	f, err := os.CreateTemp("", "hppet-logon-*.xml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(taskXML(exe, user.User.Sid.String()))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	// /F 原位更新，避免先删后建导致升级失败后丢失原任务。
	out, err := taskCommand("/Create", "/TN", taskName, "/XML", f.Name(), "/F")
	if err != nil {
		return fmt.Errorf("写入开机自启失败：%w %s", err, strings.TrimSpace(decodeSchtasksOutput(out)))
	}
	check, err := readTask()
	if err != nil {
		return err
	}
	if !check.current(exe) || check.needsRepair(exe) {
		return fmt.Errorf("开机自启保存后校验失败")
	}
	return nil
}

func setAutoStartDirect(enable bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	t, err := readTask()
	if err != nil {
		return err
	}
	if t.XMLName.Local != "" && !t.current(exe) && !t.belongsToApp() {
		return fmt.Errorf("存在非 hppdesk 的同名计划任务，未修改")
	}
	if enable {
		return registerTask(exe)
	}
	if t.XMLName.Local == "" {
		return nil
	}
	if !strings.EqualFold(filepath.Clean(t.path()), filepath.Clean(exe)) && !sameInstallDir(t.path(), exe) {
		return fmt.Errorf("计划任务属于其他安装目录，未删除")
	}
	out, err := taskCommand("/Delete", "/TN", taskName, "/F")
	if err != nil {
		return fmt.Errorf("关闭开机自启失败：%w %s", err, strings.TrimSpace(decodeSchtasksOutput(out)))
	}
	return nil
}

func SetAutoStart(enable bool) error {
	if IsElevated() {
		return setAutoStartDirect(enable)
	}
	arg := "--disable-autostart"
	if enable {
		arg = "--enable-autostart"
	}
	if err := runElevatedMaintenance(arg); err != nil {
		return fmt.Errorf("修改开机自启需要管理员授权：%w", err)
	}
	return nil
}

// executableInInstallDir 判断 exe 是否为安装目录中的主程序（兼容历代文件名）。
func executableInInstallDir(dir, exe string) bool {
	if !filepath.IsAbs(dir) {
		return false
	}
	base := strings.ToLower(filepath.Base(exe))
	switch base {
	case "hppdesk.exe", "hppet.exe", "hppet-desktop.exe":
	default:
		return false
	}
	return strings.EqualFold(filepath.Clean(filepath.Join(dir, base)), filepath.Clean(exe))
}

// sameInstallDir 判断计划任务入口与当前程序是否位于同一安装目录，
// 用于兼容任务仍指向旧文件名 hppet.exe/hppet-desktop.exe 的升级场景。
func sameInstallDir(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return strings.EqualFold(filepath.Clean(filepath.Dir(a)), filepath.Clean(filepath.Dir(b)))
}

// 自动修复只由实际安装的版本执行，调试版、便携副本和测试程序不接管任务。
func installedExecutable(exe string) bool {
	for _, key := range installKeys {
		k, err := registry.OpenKey(registry.CURRENT_USER, key, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		dir, _, err := k.GetStringValue("InstallLocation")
		_ = k.Close()
		if err == nil && executableInInstallDir(dir, exe) {
			return true
		}
	}
	return false
}

func EnsureAutoStartCurrent() (bool, error) {
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	if !installedExecutable(exe) {
		return AutoStartEnabled(), nil
	}
	t, err := readTask()
	if err != nil {
		return false, err
	}
	if !t.needsRepair(exe) {
		return t.current(exe), nil
	}
	if !IsElevated() {
		// 安装/升级器会在提权维护阶段修复；普通权限界面启动时不弹 UAC。
		return t.current(exe), nil
	}
	if err = registerTask(exe); err != nil {
		return t.current(exe), fmt.Errorf("修复开机自启失败：%w", err)
	}
	return true, nil
}

// 安装器的维护入口不初始化 UI、配置或内核。没有开启过自启时不请求提权。
func HandleAutoStartMaintenance(arg string) bool {
	if arg == "--enable-autostart" || arg == "--disable-autostart" {
		if !IsElevated() {
			if err := relaunchAsAdmin(true, false); err != nil {
				os.Exit(1)
			}
			return true
		}
		var err error
		if arg == "--enable-autostart" {
			err = setAutoStartDirect(true)
		} else {
			err = setAutoStartDirect(false)
		}
		if err != nil {
			os.Exit(1)
		}
		return true
	}
	if arg == "--remove-autostart" {
		if !IsElevated() {
			if err := relaunchAsAdmin(true, false); err != nil {
				os.Exit(1)
			}
			return true
		}
		exe, err := os.Executable()
		if err != nil {
			os.Exit(1)
		}
		// 卸载清理不应再依赖注册表安装标识：旧版曾因安装标识/文件名不匹配
		// 直接退出，导致卸载器报“无法清理开机自启”。这里只删除确实属于本安装
		// 目录的任务，仍避免误删其他目录的同名任务。
		t, err := readTask()
		if err != nil {
			os.Exit(1)
		}
		if t.belongsToApp() && sameInstallDir(t.path(), exe) {
			out, err := taskCommand("/Delete", "/TN", taskName, "/F")
			if err != nil {
				msg := strings.TrimSpace(decodeSchtasksOutput(out))
				if exit, ok := err.(interface{ ExitCode() int }); !ok || exit.ExitCode() != 1 || !taskNotFound(msg) {
					os.Exit(1)
				}
			}
		}
		if err := removeCoreHelper(); err != nil {
			os.Exit(1)
		}
		return true
	}
	if arg != "--sync-autostart" {
		return false
	}
	exe, err := os.Executable()
	if err != nil || !installedExecutable(exe) {
		os.Exit(1)
	}
	t, err := readTask()
	if err != nil {
		os.Exit(1)
	}
	if !t.needsRepair(exe) {
		return true
	}
	if !IsElevated() {
		err = relaunchAsAdmin(true, false)
	} else {
		err = registerTask(exe)
	}
	if err != nil {
		os.Exit(1)
	}
	return true
}

func decodeSchtasksOutput(b []byte) string {
	if len(b) >= 2 && (b[0] == 0xFF && b[1] == 0xFE || b[0] == '<' && b[1] == 0) {
		units := make([]uint16, 0, len(b)/2)
		for i := 0; i+1 < len(b); i += 2 {
			units = append(units, binary.LittleEndian.Uint16(b[i:]))
		}
		return strings.TrimPrefix(string(utf16.Decode(units)), "\ufeff")
	}
	if utf8.Valid(b) {
		return string(b)
	}
	// MyGo 生成的程序清单启用了 activeCodePage=UTF-8，进程内 CP_OEMCP
	// 会变成 65001；而 schtasks.exe 的错误文本仍按系统 OEM 代码页输出。
	// 直接读取系统 OEMCP，避免在中文等双字节代码页系统上解码失败导致
	// 无法识别“任务不存在”。
	if text, ok := decodeCodePage(b, systemOEMCodePage()); ok {
		return text
	}
	return string(b)
}

func systemOEMCodePage() uint32 {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Nls\CodePage`,
		registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err == nil {
		defer key.Close()
		if value, _, err := key.GetStringValue("OEMCP"); err == nil {
			if n, err := strconv.ParseUint(strings.TrimSpace(value), 10, 32); err == nil && n > 0 && n < 65536 {
				return uint32(n)
			}
		}
	}
	return 1
}

func decodeCodePage(b []byte, codePage uint32) (string, bool) {
	if len(b) == 0 {
		return "", true
	}
	units := make([]uint16, len(b))
	if n, err := windows.MultiByteToWideChar(codePage, 0, &b[0], int32(len(b)), &units[0], int32(len(units))); err == nil {
		return windows.UTF16ToString(units[:n]), true
	}
	return "", false
}
