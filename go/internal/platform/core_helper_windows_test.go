//go:build windows

package platform

import (
	"encoding/xml"
	"path/filepath"
	"strings"
	"testing"
)

func TestCoreHelperTaskXML(t *testing.T) {
	exe := `D:\自选 安装 & 资料\hppdesk-core-helper.exe`
	sid := "S-1-5-21-123-456-789-1001"
	raw := coreHelperTaskXML(exe, sid)
	if len(raw) < 2 || raw[0] != 0xff || raw[1] != 0xfe {
		t.Fatal("组网内核助手任务缺少 UTF-16LE BOM")
	}
	var task coreHelperTask
	if err := xml.Unmarshal(stripUTF16XML(raw), &task); err != nil {
		t.Fatal(err)
	}
	if !task.valid(exe) {
		t.Fatalf("任务内容不符: %+v", task)
	}
	if task.valid(`D:\other\hppdesk-core-helper.exe`) || task.valid(exe+"x") {
		t.Fatal("任务不应接受其他可执行文件路径")
	}
	text := string(stripUTF16XML(raw))
	if !strings.Contains(text, sid) || !strings.Contains(text, "<RunLevel>HighestAvailable</RunLevel>") {
		t.Fatalf("任务主体或权限级别不符: %s", text)
	}
}

func TestCoreHelperExecutablePath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ProgramData", dir)
	got, err := coreHelperExecutablePath()
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(dir, "hppdesk", coreHelperExeName) {
		t.Fatalf("助手路径 = %q", got)
	}
}
