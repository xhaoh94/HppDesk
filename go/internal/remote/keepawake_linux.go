//go:build linux && !android

package remote

import (
	"errors"
	"os/exec"
	"sync"
)

// KeepAwakeSupported 表示被控端是否能在服务运行期间阻止空闲睡眠。
func KeepAwakeSupported() bool { _, err := exec.LookPath("systemd-inhibit"); return err == nil }

// PreventSleep 通过 systemd-inhibit 持有空闲与睡眠抑制锁，显示器仍可关闭。
func PreventSleep() (func(), error) {
	path, err := exec.LookPath("systemd-inhibit")
	if err != nil {
		return nil, errors.New("系统缺少 systemd-inhibit")
	}
	cmd := exec.Command(path, "--what=idle:sleep", "--who=HppDesk", "--why=Remote access", "--mode=block", "sleep", "infinity")
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		})
	}, nil
}
