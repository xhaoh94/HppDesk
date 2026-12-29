//go:build linux && !android

package remote

import (
	"errors"
	"os/exec"
)

// PowerSupported 表示被控端可以通过已授权的远程会话来重启或关机。
func PowerSupported() bool { return true }

// PowerAction 通过 systemd 执行重启或关机；失败时退回 shutdown 命令。
func PowerAction(action string) error {
	var systemd, fallback string
	switch action {
	case "restart":
		systemd, fallback = "reboot", "-r"
	case "shutdown":
		systemd, fallback = "poweroff", "-h"
	default:
		return errors.New("无效的电源操作")
	}
	if err := exec.Command("systemctl", systemd).Run(); err == nil {
		return nil
	}
	return exec.Command("shutdown", fallback, "now").Run()
}
