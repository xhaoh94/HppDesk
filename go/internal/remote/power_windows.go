//go:build windows

package remote

import (
	"errors"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// PowerSupported 表示被控端可以通过已授权的远程会话来重启或关机。
func PowerSupported() bool { return true }

// PowerAction 执行重启或关机。动作在回复控制端之后由调用方延迟触发，
// 让网络回复有机会发出。
func PowerAction(action string) error {
	var arg string
	switch action {
	case "restart":
		arg = "/r"
	case "shutdown":
		arg = "/s"
	default:
		return errors.New("无效的电源操作")
	}
	cmd := exec.Command("shutdown.exe", arg, "/t", "0")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd.Run()
}
