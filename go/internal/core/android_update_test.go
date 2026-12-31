package core

import (
	"runtime"
	"strings"
	"testing"
)

func TestAndroidUpdateAssetCandidatesPreferHppDesk(t *testing.T) {
	got := androidUpdateAssetCandidates()
	if len(got) == 0 {
		t.Fatal("候选资产列表为空")
	}
	all := strings.Join(got, ",")
	arch := map[string]string{
		"arm64": "arm64",
		"amd64": "x86_64",
		"arm":   "armv7",
		"386":   "i686",
	}[runtime.GOARCH]
	if arch != "" {
		want := "HppDesk-android-" + arch + "-release.apk"
		if got[0] != want {
			t.Fatalf("首个候选应为 %q，实际 %q", want, got[0])
		}
		if !strings.Contains(all, "hppet-android-"+arch+"-release.apk") {
			t.Fatalf("缺少旧版命名回退: %v", got)
		}
	}
	for _, name := range got {
		if !strings.HasPrefix(name, "HppDesk-") && !strings.HasPrefix(name, "hppet-") && !strings.HasPrefix(name, "Hppet-") {
			t.Fatalf("未知命名: %q", name)
		}
	}
	if got[len(got)-1] != "hppet-android-release.apk" {
		t.Fatalf("旧版通用回退应保留在末尾: %v", got)
	}
}
