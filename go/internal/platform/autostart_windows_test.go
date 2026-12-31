//go:build windows

package platform

import (
	"strings"
	"testing"
)

const (
	taskTestPath = `D:\自选 安装 & 资料\hppet.exe`
	taskTestSID  = "S-1-5-21-123-456-789-1001"
)

func TestDecodeSchtasksOutputCodePage(t *testing.T) {
	// 中文 Windows 上 schtasks.exe 的错误文本按系统 OEM 代码页（936）输出；
	// 即使程序清单启用了 activeCodePage=UTF-8，也必须能正确解码。
	raw := []byte{
		0xb4, 0xed, 0xce, 0xf3, 0x3a, 0x20, 0xcf, 0xb5, 0xcd, 0xb3,
		0xd5, 0xd2, 0xb2, 0xbb, 0xb5, 0xbd, 0xd6, 0xb8, 0xb6, 0xa8,
		0xb5, 0xc4, 0xce, 0xc4, 0xbc, 0xfe, 0xa1, 0xa3, 0x0d, 0x0d, 0x0a,
	}
	got, ok := decodeCodePage(raw, 936)
	if !ok || strings.TrimSpace(got) != "错误: 系统找不到指定的文件。" {
		t.Fatalf("解码 OEM 输出失败：ok=%v got=%q", ok, got)
	}
	if text := decodeSchtasksOutput([]byte("错误: 系统找不到指定的文件。")); text != "错误: 系统找不到指定的文件。" {
		t.Fatalf("UTF-8 输出被破坏：%q", text)
	}
	if systemOEMCodePage() == 936 {
		if text := decodeSchtasksOutput(raw); strings.TrimSpace(text) != "错误: 系统找不到指定的文件。" {
			t.Fatalf("系统 OEM 代码页解码失败：%q", text)
		}
	}
}

func TestLoginTaskXML(t *testing.T) {
	raw := taskXML(taskTestPath, taskTestSID)
	if len(raw) < 2 || raw[0] != 0xff || raw[1] != 0xfe {
		t.Fatal("计划任务缺少 UTF-16LE BOM")
	}
	for _, data := range [][]byte{raw, raw[2:], []byte(decodeSchtasksOutput(raw))} {
		task, err := parseTask(data)
		if err != nil {
			t.Fatal(err)
		}
		if !task.current(taskTestPath) || task.needsRepair(taskTestPath) || task.Logon[0].UserID != taskTestSID {
			t.Fatalf("自启参数或账号不符：%+v", task)
		}
	}
}

func TestLoginTaskUpgrade(t *testing.T) {
	base := decodeSchtasksOutput(taskXML(taskTestPath, taskTestSID))
	for _, tc := range []struct {
		name, from, to  string
		current, repair bool
	}{
		{"旧版带引号的入口", "D:\\自选 安装 &amp; 资料\\hppet.exe", `&quot;C:\旧目录\hppet-desktop.exe&quot;`, false, true},
		{"新程序名的自启任务", "hppet.exe", "hppdesk.exe", false, true},
		{"另一安装目录", "D:", "E:", false, true},
		{"忽略大小写", "hppet.exe", "HPPET.EXE", true, false},
		{"缺少自启参数", "--autostart", "", false, true},
		{"非本程序参数", "--autostart", "--another-job", false, false},
		{"旧版要求最高权限", "LeastPrivilege", "HighestAvailable", true, true},
		{"schtasks 省略默认最低权限", "<RunLevel>LeastPrivilege</RunLevel>", "", true, false},
		{"未限定登录账号", "<UserId>" + taskTestSID + "</UserId>", "", true, true},
		{"电池下不启动", "false</DisallowStartIfOnBatteries>", "true</DisallowStartIfOnBatteries>", true, true},
		{"转为电池后退出", "false</StopIfGoingOnBatteries>", "true</StopIfGoingOnBatteries>", true, true},
		{"限时三天", "PT0S", "PT72H", true, true},
		{"缺省时限", "<ExecutionTimeLimit>PT0S</ExecutionTimeLimit>", "", true, true},
		{"禁用触发器", "<Enabled>true</Enabled><UserId>", "<Enabled>false</Enabled><UserId>", false, false},
		{"禁用任务", "<Enabled>true</Enabled>\n    <ExecutionTimeLimit>", "<Enabled>false</Enabled>\n    <ExecutionTimeLimit>", false, false},
		{"同名任务属于其他程序", "hppet.exe", "other.exe", false, false},
		{"多个动作", "</Actions>", "<Exec><Command>other.exe</Command></Exec></Actions>", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc := strings.Replace(base, tc.from, tc.to, 1)
			if doc == base {
				t.Fatal("测试未能修改 XML")
			}
			task, err := parseTask([]byte(doc))
			if err != nil {
				t.Fatal(err)
			}
			if task.current(taskTestPath) != tc.current || task.needsRepair(taskTestPath) != tc.repair {
				t.Fatalf("当前=%v，需迁移=%v", task.current(taskTestPath), task.needsRepair(taskTestPath))
			}
		})
	}
	if (loginTask{}).needsRepair(taskTestPath) {
		t.Fatal("未启用过自启时不能新增任务")
	}
}

func TestInstalledExecutableMatchesAllNames(t *testing.T) {
	cases := []struct {
		dir, exe string
		want     bool
	}{
		{`C:\Users\u\AppData\Local\Programs\hppet`, `C:\Users\u\AppData\Local\Programs\hppet\hppdesk.exe`, true},
		{`C:\Users\u\AppData\Local\Programs\hppet`, `C:\Users\u\AppData\Local\Programs\hppet\hppet.exe`, true},
		{`C:\Users\u\AppData\Local\Programs\hppet`, `C:\Users\u\AppData\Local\Programs\hppet\hppet-desktop.exe`, true},
		{`C:\Users\u\AppData\Local\Programs\hppet`, `C:\Users\u\AppData\Local\Programs\hppet\HppDesk.exe`, true},
		{`C:\Users\u\AppData\Local\Programs\hppet`, `C:\Users\u\AppData\Local\Programs\hppet\debug.exe`, false},
		{`C:\Users\u\AppData\Local\Programs\hppet`, `C:\Users\u\AppData\Local\Programs\other\hppdesk.exe`, false},
		{`relative\dir`, `relative\dir\hppdesk.exe`, false},
	}
	for _, tc := range cases {
		if got := executableInInstallDir(tc.dir, tc.exe); got != tc.want {
			t.Errorf("executableInInstallDir(%q, %q) = %v, want %v", tc.dir, tc.exe, got, tc.want)
		}
	}
}

func TestSameInstallDir(t *testing.T) {
	if !sameInstallDir(`C:\Apps\hppet\hppet.exe`, `C:\Apps\hppet\hppdesk.exe`) {
		t.Fatal("同目录旧任务名应视为当前安装")
	}
	if sameInstallDir(`C:\Apps\hppet\hppdesk.exe`, `C:\Apps\other\hppdesk.exe`) || sameInstallDir("", `C:\Apps\hppet\hppdesk.exe`) {
		t.Fatal("其他目录或空路径不应匹配")
	}
}

func TestLoginTaskQueryErrors(t *testing.T) {
	if !taskNotFound("ERROR: The system cannot find the file specified.\r\n") || taskNotFound("ERROR: Access is denied.") || taskNotFound("") {
		t.Fatal("未能区分不存在和读取失败")
	}
	if _, err := parseTask([]byte("ERROR: Access is denied.")); err == nil {
		t.Fatal("错误输出不应被当作计划任务")
	}
}
