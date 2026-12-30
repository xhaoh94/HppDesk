package core

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type testTarEntry struct {
	name     string
	body     string
	mode     int64
	typeflag byte
	linkname string
}

func writeTestTarGz(t *testing.T, archive string, entries []testTarEntry) {
	t.Helper()
	file, err := os.Create(archive)
	if err != nil {
		t.Fatalf("创建测试压缩包失败：%v", err)
	}
	gz := gzip.NewWriter(file)
	tw := tar.NewWriter(gz)
	for _, entry := range entries {
		typeflag := entry.typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		hdr := &tar.Header{
			Name:     entry.name,
			Mode:     entry.mode,
			Typeflag: typeflag,
			Linkname: entry.linkname,
		}
		if typeflag == tar.TypeReg {
			hdr.Size = int64(len(entry.body))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("写入 tar 头失败：%v", err)
		}
		if typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(entry.body)); err != nil {
				t.Fatalf("写入 tar 内容失败：%v", err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("关闭 tar 失败：%v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("关闭 gzip 失败：%v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("关闭压缩包失败：%v", err)
	}
}

func TestSafeArchivePath(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"hppet", "./hppet", "usr/bin/hppet-remote"} {
		target, err := safeArchivePath(root, name)
		if err != nil {
			t.Errorf("合法路径 %q 被拒绝：%v", name, err)
			continue
		}
		if !strings.HasPrefix(target, root+string(os.PathSeparator)) {
			t.Errorf("路径 %q 解析到目标目录之外：%s", name, target)
		}
	}
	for _, name := range []string{"", ".", "..", "../hppet", "a/../../evil", "/etc/passwd", "a\x00b"} {
		if _, err := safeArchivePath(root, name); err == nil {
			t.Errorf("非法路径 %q 未被拒绝", name)
		}
	}
}

func TestExtractTarGzAndValidate(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "update.tar.gz")
	writeTestTarGz(t, archive, []testTarEntry{
		{name: "hppet", body: "new-hppet", mode: 0o755},
		{name: "hppet-remote", body: "new-remote", mode: 0o755},
		{name: "hppet.desktop", body: "[Desktop Entry]\n", mode: 0o644},
	})
	dest := t.TempDir()
	if err := extractTarGz(archive, dest); err != nil {
		t.Fatalf("解压失败：%v", err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "hppet")); err != nil || string(b) != "new-hppet" {
		t.Fatalf("解压后 hppet 内容错误：%q, %v", b, err)
	}
	if err := validateTarUpdateDir(dest); err != nil {
		t.Fatalf("校验解压目录失败：%v", err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dest, "hppet"))
		if err != nil {
			t.Fatalf("读取 hppet 权限失败：%v", err)
		}
		if info.Mode().Perm()&0o111 == 0 {
			t.Errorf("解压后 hppet 没有可执行权限：%v", info.Mode().Perm())
		}
	}

	missing := t.TempDir()
	writeTestTarGz(t, filepath.Join(missing, "missing.tar.gz"), []testTarEntry{
		{name: "hppet", body: "only-main", mode: 0o755},
	})
	if err := extractTarGz(filepath.Join(missing, "missing.tar.gz"), missing); err != nil {
		t.Fatalf("解压测试包失败：%v", err)
	}
	if err := validateTarUpdateDir(missing); err == nil {
		t.Error("缺少 hppet-remote 时应校验失败")
	}
}

func TestExtractTarGzRejectsUnsafeEntries(t *testing.T) {
	cases := []struct {
		name    string
		entries []testTarEntry
	}{
		{
			name: "traversal",
			entries: []testTarEntry{
				{name: "../evil", body: "bad", mode: 0o644},
			},
		},
		{
			name: "absolute",
			entries: []testTarEntry{
				{name: "/tmp/evil", body: "bad", mode: 0o644},
			},
		},
		{
			name: "symlink",
			entries: []testTarEntry{
				{name: "hppet", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			archive := filepath.Join(root, "bad.tar.gz")
			writeTestTarGz(t, archive, tc.entries)
			dest := filepath.Join(root, "staging")
			if err := os.Mkdir(dest, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := extractTarGz(archive, dest); err == nil {
				t.Fatal("不安全更新包应解压失败")
			}
			if _, err := os.Stat(filepath.Join(root, "evil")); err == nil {
				t.Fatal("更新包在目标目录外写入了文件")
			}
		})
	}
}

func TestInstallTarUpdateDir(t *testing.T) {
	parent := t.TempDir()
	appDir := filepath.Join(parent, "hppet.app")
	if err := os.Mkdir(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "hppet"), []byte("old-hppet"), 0o755); err != nil {
		t.Fatal(err)
	}

	first := filepath.Join(parent, "first.tar.gz")
	writeTestTarGz(t, first, []testTarEntry{
		{name: "hppet", body: "new-hppet-1", mode: 0o755},
		{name: "hppet-remote", body: "new-remote-1", mode: 0o755},
	})
	if err := installTarUpdateDir(appDir, first); err != nil {
		t.Fatalf("首次替换失败：%v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(appDir, "hppet")); string(b) != "new-hppet-1" {
		t.Fatalf("替换后的 hppet 错误：%q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(appDir+".bak", "hppet")); string(b) != "old-hppet" {
		t.Fatalf("备份中的旧 hppet 错误：%q", b)
	}
	if matches, _ := filepath.Glob(filepath.Join(parent, ".hppet.app.install-*")); len(matches) != 0 {
		t.Errorf("替换后仍有临时目录残留：%v", matches)
	}

	second := filepath.Join(parent, "second.tar.gz")
	writeTestTarGz(t, second, []testTarEntry{
		{name: "hppet", body: "new-hppet-2", mode: 0o755},
		{name: "hppet-remote", body: "new-remote-2", mode: 0o755},
	})
	if err := installTarUpdateDir(appDir, second); err != nil {
		t.Fatalf("再次替换失败：%v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(appDir, "hppet")); string(b) != "new-hppet-2" {
		t.Fatalf("再次替换后的 hppet 错误：%q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(appDir+".bak", "hppet")); string(b) != "new-hppet-1" {
		t.Fatalf("再次替换后的备份错误：%q", b)
	}

	bad := filepath.Join(parent, "bad.tar.gz")
	writeTestTarGz(t, bad, []testTarEntry{
		{name: "hppet", body: "broken", mode: 0o755},
	})
	if err := installTarUpdateDir(appDir, bad); err == nil {
		t.Fatal("缺少 hppet-remote 的更新包应安装失败")
	}
	if b, _ := os.ReadFile(filepath.Join(appDir, "hppet")); string(b) != "new-hppet-2" {
		t.Fatalf("失败更新不应改动当前版本：%q", b)
	}
}

func TestIsTarInstallExecutablePath(t *testing.T) {
	home := t.TempDir()
	appDir := filepath.Join(home, ".local", "hppet.app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(appDir, "hppet")
	if err := os.WriteFile(exe, []byte("hppet"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !isTarInstallExecutablePath(exe, home) {
		t.Error("~/.local/hppet.app/hppet 应识别为 tar.gz 安装")
	}
	if isTarInstallExecutablePath(filepath.Join(home, "bin", "hppet"), home) {
		t.Error("其他路径不应识别为 tar.gz 安装")
	}
	if isTarInstallExecutablePath("", home) || isTarInstallExecutablePath(exe, "") {
		t.Error("空路径不应识别为 tar.gz 安装")
	}
}
