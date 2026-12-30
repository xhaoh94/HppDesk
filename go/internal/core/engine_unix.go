//go:build linux || darwin

package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const kernelRPCPortal = "127.0.0.1:15888"

func (e *Engine) startPlatformKernel(*Profile, []string, bool) (bool, error) {
	return false, nil
}

func prepareCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func attachKillOnClose(cmd *exec.Cmd) any { return nil }

func killProcessTree(cmd *exec.Cmd, job any) error {
	if cmd.Process == nil {
		return nil
	}
	if pgid, err := syscall.Getpgid(cmd.Process.Pid); err == nil {
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
	}
	return cmd.Process.Kill()
}

func closeKillOnClose(job any) {}

// CleanupStaleKernels terminates orphaned HppDesk EasyTier kernels left by a
// previous app process that did not shut down cleanly. The fixed loopback RPC
// portal identifies our kernel and avoids touching unrelated EasyTier processes.
func CleanupStaleKernels() { cleanupStaleKernels() }

func cleanupStaleKernels() {
	if runtime.GOOS != "linux" {
		return
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return
	}
	self := os.Getpid()
	euid := os.Geteuid()
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 1 || pid == self {
			continue
		}
		dir := filepath.Join("/proc", entry.Name())
		if st, err := os.Stat(dir); err == nil {
			if sys, ok := st.Sys().(*syscall.Stat_t); ok && int(sys.Uid) != euid {
				continue
			}
		}
		data, err := os.ReadFile(filepath.Join(dir, "cmdline"))
		if err != nil || len(data) == 0 {
			continue
		}
		args := strings.Split(strings.TrimRight(string(data), "\x00"), "\x00")
		if len(args) == 0 || filepath.Base(args[0]) != PlatformCoreName() || !isHppetKernelArgs(args) {
			continue
		}
		terminateStaleKernel(pid)
	}
}

func isHppetKernelArgs(args []string) bool {
	for i, arg := range args {
		if arg == "--rpc-portal" && i+1 < len(args) && args[i+1] == kernelRPCPortal {
			return true
		}
		if arg == "--rpc-portal="+kernelRPCPortal {
			return true
		}
	}
	return false
}

func terminateStaleKernel(pid int) {
	pgid, err := syscall.Getpgid(pid)
	group := 0
	if err == nil && pgid == pid {
		group = pgid
	}
	signal := func(sig syscall.Signal) {
		if group > 0 {
			_ = syscall.Kill(-group, sig)
		} else {
			_ = syscall.Kill(pid, sig)
		}
	}
	signal(syscall.SIGTERM)
	deadline := time.Now().Add(800 * time.Millisecond)
	for time.Now().Before(deadline) {
		if !staleKernelAlive(pid) {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	signal(syscall.SIGKILL)
	deadline = time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) && staleKernelAlive(pid) {
		time.Sleep(30 * time.Millisecond)
	}
}

func staleKernelAlive(pid int) bool {
	data, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return false
	}
	if i := strings.LastIndexByte(string(data), ')'); i >= 0 && i+2 < len(data) && data[i+2] == 'Z' {
		return false
	}
	return syscall.Kill(pid, 0) == nil
}
