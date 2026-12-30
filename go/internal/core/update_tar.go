package core

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	pathpkg "path"
	"path/filepath"
	"runtime"
	"strings"
)

// desktopStartExecutable 在进程启动时记录。Linux 替换 ~/.local/hppet.app 后，
// /proc/self/exe 可能指向已经被移走的旧 inode，不能等到更新后再调用 os.Executable。
var desktopStartExecutable, _ = os.Executable()

// isTarInstallExecutablePath 判断 exe 是否是 install.sh 安装到
// ~/.local/hppet.app/hppet 的程序。
func isTarInstallExecutablePath(exe, home string) bool {
	if exe == "" || home == "" {
		return false
	}
	want := filepath.Clean(filepath.Join(home, ".local", "hppet.app", "hppet"))
	exe = filepath.Clean(exe)
	if exe == want {
		return true
	}
	exeReal, err1 := filepath.EvalSymlinks(exe)
	wantReal, err2 := filepath.EvalSymlinks(want)
	return err1 == nil && err2 == nil && exeReal == wantReal
}

// tarInstallExecutable 返回当前进程是否运行在 install.sh 安装的 tar.gz 布局中，
// 以及对应的主程序路径。AppImage 和系统包管理器安装的版本不会命中。
func tarInstallExecutable() (string, bool) {
	if runtime.GOOS != "linux" || os.Getenv("APPIMAGE") != "" {
		return "", false
	}
	home, err := os.UserHomeDir()
	if err != nil || !isTarInstallExecutablePath(desktopStartExecutable, home) {
		return "", false
	}
	exe := filepath.Join(home, ".local", "hppet.app", "hppet")
	info, err := os.Stat(exe)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	return exe, true
}

func safeArchivePath(root, name string) (string, error) {
	if name == "" || strings.ContainsRune(name, '\x00') {
		return "", fmt.Errorf("更新包包含无效路径")
	}
	// tar 中的路径按 POSIX 规则处理，先拒绝绝对路径和上跳路径。
	clean := pathpkg.Clean(strings.ReplaceAll(name, "\\", "/"))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || pathpkg.IsAbs(clean) || filepath.VolumeName(filepath.FromSlash(clean)) != "" {
		return "", fmt.Errorf("更新包包含不安全路径：%s", name)
	}
	target := filepath.Join(root, filepath.FromSlash(clean))
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("更新包包含不安全路径：%s", name)
	}
	return target, nil
}

// extractTarGz 将更新包安全解压到 dest。只接受普通文件和目录，拒绝链接和路径穿越。
func extractTarGz(archive, dest string) error {
	file, err := os.Open(archive)
	if err != nil {
		return fmt.Errorf("打开更新包失败：%w", err)
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return fmt.Errorf("更新包不是有效的 tar.gz 文件：%w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("读取更新包失败：%w", err)
		}
		target, err := safeArchivePath(dest, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("创建更新目录失败：%w", err)
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return fmt.Errorf("创建更新目录失败：%w", err)
			}
			mode := os.FileMode(hdr.Mode) & 0o777
			if mode == 0 {
				mode = 0o644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return fmt.Errorf("写入更新文件失败：%w", err)
			}
			_, copyErr := io.Copy(out, tr)
			closeErr := out.Close()
			if copyErr != nil {
				return fmt.Errorf("解压更新包失败：%w", copyErr)
			}
			if closeErr != nil {
				return fmt.Errorf("写入更新文件失败：%w", closeErr)
			}
			if err := os.Chmod(target, mode); err != nil {
				return fmt.Errorf("设置更新文件权限失败：%w", err)
			}
		default:
			return fmt.Errorf("更新包包含不支持的文件类型：%s", hdr.Name)
		}
	}
}

func validateTarUpdateDir(dir string) error {
	for _, name := range []string{"hppet", "hppet-remote"} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("更新包缺少 %s", name)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
			return fmt.Errorf("更新包中的 %s 不可执行", name)
		}
	}
	return nil
}

// installTarUpdateDir 在 appDir 的同级临时目录解压并校验新包，再整体替换 appDir。
// 旧版本保留在 appDir + ".bak"，下次更新时覆盖。
func installTarUpdateDir(appDir, archive string) error {
	parent := filepath.Dir(appDir)
	staging, err := os.MkdirTemp(parent, ".hppet.app.install-")
	if err != nil {
		return fmt.Errorf("创建临时更新目录失败：%w", err)
	}
	// 成功替换后 staging 路径已不存在，defer 只清理失败或中途退出的残留。
	defer os.RemoveAll(staging)
	if err := os.Chmod(staging, 0o755); err != nil {
		return fmt.Errorf("设置临时更新目录权限失败：%w", err)
	}
	if err := extractTarGz(archive, staging); err != nil {
		return err
	}
	if err := validateTarUpdateDir(staging); err != nil {
		return err
	}
	backup := appDir + ".bak"
	if err := os.RemoveAll(backup); err != nil {
		return fmt.Errorf("清理旧版本备份失败：%w", err)
	}
	if err := os.Rename(appDir, backup); err != nil {
		return fmt.Errorf("备份当前版本失败：%w", err)
	}
	if err := os.Rename(staging, appDir); err != nil {
		_ = os.Rename(backup, appDir)
		return fmt.Errorf("替换程序目录失败：%w", err)
	}
	return nil
}

func installTarDesktopUpdate(archive string) (string, error) {
	exe, ok := tarInstallExecutable()
	if !ok {
		return "", fmt.Errorf("当前不是通过 install.sh 安装的 tar.gz 版本，无法自动安装")
	}
	if err := installTarUpdateDir(filepath.Dir(exe), archive); err != nil {
		return "", err
	}
	return exe, nil
}
