package remote

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	media "hppet/internal/remote/pipe"
)

// FormatLatency 统一延迟显示：不足 1ms 显示 <1ms，其余不留小数并带单位。
func FormatLatency(ms float64) string {
	if math.IsNaN(ms) || math.IsInf(ms, 0) {
		return ""
	}
	if ms < 1 {
		return "<1ms"
	}
	return fmt.Sprintf("%.0f ms", ms)
}

// FormatLatencyValue 格式化以毫秒为单位的延迟字符串（如 "782.00"）。
// 空值和 "-" 表示无数据，返回空串。
func FormatLatencyValue(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "-" {
		return ""
	}
	ms, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return value
	}
	return FormatLatency(ms)
}

// 帧率按实际提交到显示窗口的帧数计算。媒体层计数与用户设置的上限互相独立。
type VideoStats struct {
	Width, Height        int
	Codec                Codec
	Decoder              string
	RTT, FPS, Mbps, Loss float64
}

func SampleVideo(prev, now media.Counters, elapsed time.Duration, frames, w, h int, codec Codec, decoder string) VideoStats {
	seconds := elapsed.Seconds()
	if seconds <= 0 {
		return VideoStats{}
	}
	delta := func(a, b uint64) float64 { return float64(a - min(a, b)) }
	lost := delta(now.Lost, prev.Lost)
	return VideoStats{
		Width: w, Height: h, Codec: codec, Decoder: decoder, RTT: now.RTT,
		FPS:  float64(frames) / seconds,
		Mbps: delta(now.Bytes, prev.Bytes) * 8e-6 / seconds,
		Loss: lost * 100 / max(1, delta(now.Packets, prev.Packets)+lost),
	}
}
