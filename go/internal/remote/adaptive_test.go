package remote

import "testing"

func TestAdaptiveScreenMode(t *testing.T) {
	modes := DefaultVirtualModes()
	cases := []struct {
		name          string
		width, height int
		want          ScreenMode
	}{
		{"exact desktop", 1920, 1200, ScreenMode{1920, 1200}},
		{"phone portrait", 1080, 2340, ScreenMode{1920, 1080}},
		{"phone landscape", 2340, 1080, ScreenMode{1920, 1080}},
		{"large portrait phone", 1440, 3200, ScreenMode{2560, 1440}},
		{"nearest small desktop", 1366, 768, ScreenMode{1360, 768}},
		{"16:10 larger", 2560, 1600, ScreenMode{2560, 1440}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := AdaptiveScreenMode(modes, tc.width, tc.height); got != tc.want {
				t.Fatalf("AdaptiveScreenMode(%d×%d)=%+v want %+v", tc.width, tc.height, got, tc.want)
			}
		})
	}
	if got := AdaptiveScreenMode(nil, 1080, 2340); got != (ScreenMode{1920, 1080}) {
		t.Fatalf("fallback adaptive=%+v", got)
	}
}
