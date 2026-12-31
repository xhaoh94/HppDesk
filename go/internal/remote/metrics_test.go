package remote

import (
	media "hppet/internal/remote/pipe"
	"testing"
	"time"
)

func TestRemoteResolutionLimits(t *testing.T) {
	if Presets[1].Resolution() != "1080p" || Presets[1].FPS != 60 {
		t.Fatal(Presets[1])
	}
	for h, label := range map[int]string{540: "", 720: "720p", 900: "", 1080: "1080p", 1440: "2K", 2160: "4K", 4320: ""} {
		for _, codec := range Codecs {
			for _, fps := range FrameRates {
				q := Quality{h * 16 / 9, h, fps, 8, codec}
				if q.Valid() != (label != "") || q.Resolution() != label {
					t.Fatal(q)
				}
				q.Width++
				if q.Valid() {
					t.Fatal(q)
				}
			}
		}
	}
}
func TestFormatLatency(t *testing.T) {
	for value, want := range map[float64]string{
		0:       "<1ms",
		0.55:    "<1ms",
		0.999:   "<1ms",
		1:       "1 ms",
		1.4:     "1 ms",
		8:       "8 ms",
		1234.56: "1235 ms",
	} {
		if got := FormatLatency(value); got != want {
			t.Fatalf("FormatLatency(%v)=%q，期望 %q", value, got, want)
		}
	}
	for value, want := range map[string]string{
		"":       "",
		"-":      "",
		"0.00":   "<1ms",
		"12.34":  "12 ms",
		"782.00": "782 ms",
		"abc":    "abc",
	} {
		if got := FormatLatencyValue(value); got != want {
			t.Fatalf("FormatLatencyValue(%q)=%q，期望 %q", value, got, want)
		}
	}
}

func TestVideoCounters(t *testing.T) {
	now := media.Counters{RTT: 9.2, Packets: 109, Lost: 2, Bytes: 2000010}
	prev := media.Counters{Packets: 10, Lost: 1, Bytes: 10}
	result := SampleVideo(prev, now, 2*time.Second, 60, 1618, 960, H264, "FFmpeg")
	if result.FPS != 30 || result.RTT != 9.2 || result.Mbps != 8 || result.Loss != 1 {
		t.Fatal(result)
	}
	reset := SampleVideo(now, prev, time.Second, 0, 1618, 960, H264, "FFmpeg")
	if reset.Loss != 0 || reset.Mbps != 0 {
		t.Fatal(reset)
	}
}
