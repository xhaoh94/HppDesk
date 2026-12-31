// SPDX-License-Identifier: AGPL-3.0-only

package app

import "testing"

func TestParseAndroidUpdateStatus(t *testing.T) {
	raw := `{"ok":true,"state":"downloading","progress":42,"downloaded":420,"total":1000,"version":"0.3.2","path":"","error":""}`
	status, err := parseAndroidUpdateStatus(raw)
	if err != nil {
		t.Fatal(err)
	}
	if status.State != "downloading" || status.Version != "0.3.2" {
		t.Fatalf("解析结果异常：%+v", status)
	}
	if got := androidUpdatePercent(status); got != 42 {
		t.Fatalf("进度百分比 = %d，期望 42", got)
	}

	status.Progress = -1
	status.Total = -1
	if got := androidUpdatePercent(status); got != -1 {
		t.Fatalf("总大小未知时进度百分比 = %d，期望 -1", got)
	}

	status.State = "verifying"
	if got := androidUpdatePercent(status); got != 100 {
		t.Fatalf("校验阶段进度百分比 = %d，期望 100", got)
	}

	ready, err := parseAndroidUpdateStatus(`{"ok":true,"state":"ready","progress":100,"version":"0.3.2","path":"/data/user/0/app/files/updates/hppet-0.3.2.apk"}`)
	if err != nil {
		t.Fatal(err)
	}
	if ready.State != "ready" || ready.Path == "" || androidUpdatePercent(ready) != 100 {
		t.Fatalf("完成状态解析异常：%+v", ready)
	}

	if _, err := parseAndroidUpdateStatus(`{"ok":false,"error":"存储空间不足"}`); err == nil || err.Error() != "存储空间不足" {
		t.Fatalf("失败状态错误 = %v", err)
	}
	if _, err := parseAndroidUpdateStatus("not json"); err == nil {
		t.Fatal("非法 JSON 应返回错误")
	}
}
