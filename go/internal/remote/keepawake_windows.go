//go:build windows

package remote

import (
	"errors"
	"runtime"

	"golang.org/x/sys/windows"
)

// KeepAwakeSupported 表示被控端能在远程服务运行期间阻止系统空闲睡眠。
func KeepAwakeSupported() bool { return true }

// PreventSleep 请求系统在本进程存活期间不因空闲进入睡眠（显示器仍可关闭）。
// SetThreadExecutionState 是线程级状态，因此占用一个锁定到线程的 goroutine。
// 返回的函数必须调用以释放请求。
func PreventSleep() (func(), error) {
	const (
		esContinuous     = 0x80000000
		esSystemRequired = 0x00000001
	)
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")
	stop := make(chan struct{})
	started := make(chan bool, 1)
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		result, _, _ := proc.Call(uintptr(esContinuous | esSystemRequired))
		started <- result != 0
		if result == 0 {
			return
		}
		<-stop
		_, _, _ = proc.Call(uintptr(esContinuous))
	}()
	if !<-started {
		return nil, errors.New("无法请求系统保持唤醒")
	}
	return func() {
		close(stop)
		<-done
	}, nil
}
