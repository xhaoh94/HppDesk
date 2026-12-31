package core

import "testing"

func TestDesktopPlatformKeyFor(t *testing.T) {
	cases := []struct {
		goos, goarch, flavor string
		want                 string
		wantErr              bool
	}{
		{"windows", "amd64", "", "windows-x86_64", false},
		{"windows", "amd64", appImageFlavorLite, "windows-x86_64", false},
		{"linux", "amd64", "", "linux-x86_64", false},
		{"linux", "amd64", "full", "linux-x86_64", false},
		{"linux", "amd64", appImageFlavorLite, "linux-x86_64-lite", false},
		{"linux", "amd64", desktopFlavorTar, "linux-x86_64-tar", false},
		{"linux", "arm64", "", "", true},
		{"darwin", "amd64", "", "", true},
	}
	for _, tc := range cases {
		got, err := desktopPlatformKeyFor(tc.goos, tc.goarch, tc.flavor)
		if tc.wantErr {
			if err == nil {
				t.Errorf("%s/%s/%q: 期望报错，实际得到 %q", tc.goos, tc.goarch, tc.flavor, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s/%s/%q: 意外错误：%v", tc.goos, tc.goarch, tc.flavor, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%s/%s/%q: got %q, want %q", tc.goos, tc.goarch, tc.flavor, got, tc.want)
		}
	}
}

func TestDesktopPackageNameFor(t *testing.T) {
	cases := []struct {
		goos, flavor, want string
	}{
		{"windows", "", "HppDesk-0.3.1-setup.exe"},
		{"windows", appImageFlavorLite, "HppDesk-0.3.1-setup.exe"},
		{"linux", "", "HppDesk-0.3.1.AppImage"},
		{"linux", "full", "HppDesk-0.3.1.AppImage"},
		{"linux", appImageFlavorLite, "HppDesk-0.3.1-linux-x86_64-lite.AppImage"},
		{"linux", desktopFlavorTar, "HppDesk-0.3.1-linux-amd64.tar.gz"},
	}
	for _, tc := range cases {
		if got := desktopPackageNameFor(tc.goos, "0.3.1", tc.flavor); got != tc.want {
			t.Errorf("%s/%q: got %q, want %q", tc.goos, tc.flavor, got, tc.want)
		}
	}
}

func TestParseDesktopManifestSelectsChannelEntry(t *testing.T) {
	manifest := `{
		"version": "0.3.1",
		"notes": "test",
		"pub_date": "2026-12-30T00:00:00Z",
		"platforms": {
			"linux-x86_64": {
				"signature": "full-sig",
				"url": "https://github.com/xhaoh94/HppDesk/releases/download/app-v0.3.1/HppDesk-linux-x86_64.AppImage"
			},
			"linux-x86_64-lite": {
				"signature": "lite-sig",
				"url": "https://github.com/xhaoh94/HppDesk/releases/download/app-v0.3.1/HppDesk-linux-x86_64-lite.AppImage"
			},
			"linux-x86_64-tar": {
				"signature": "tar-sig",
				"url": "https://github.com/xhaoh94/HppDesk/releases/download/app-v0.3.1/HppDesk-0.3.1-linux-amd64.tar.gz"
			}
		}
	}`
	full, err := parseDesktopManifest(manifest, "0.3.0", "linux-x86_64")
	if err != nil {
		t.Fatalf("解析完整版清单失败：%v", err)
	}
	if full.AssetName != "HppDesk-linux-x86_64.AppImage" || full.Signature != "full-sig" {
		t.Errorf("完整版条目选择错误：%+v", full)
	}
	lite, err := parseDesktopManifest(manifest, "0.3.0", "linux-x86_64-lite")
	if err != nil {
		t.Fatalf("解析 lite 清单失败：%v", err)
	}
	if lite.AssetName != "HppDesk-linux-x86_64-lite.AppImage" || lite.Signature != "lite-sig" {
		t.Errorf("lite 条目选择错误：%+v", lite)
	}
	tarInfo, err := parseDesktopManifest(manifest, "0.3.0", "linux-x86_64-tar")
	if err != nil {
		t.Fatalf("解析 tar 清单失败：%v", err)
	}
	if tarInfo.AssetName != "HppDesk-0.3.1-linux-amd64.tar.gz" || tarInfo.Signature != "tar-sig" {
		t.Errorf("tar 条目选择错误：%+v", tarInfo)
	}
}
