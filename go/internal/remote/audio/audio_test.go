// SPDX-License-Identifier: AGPL-3.0-only
package audio

import (
	"math"
	"testing"
)

func TestEncoderResamplesAndEncodes(t *testing.T) {
	enc := NewEncoder()
	src := make([]int16, CaptureRate/5*Channels) // 200 ms at 48 kHz
	for i := 0; i < CaptureRate/5; i++ {
		v := int16(12000 * math.Sin(2*math.Pi*440*float64(i)/CaptureRate))
		src[i*Channels] = v
		src[i*Channels+1] = -v
	}
	var packets [][]byte
	// Feed in odd-sized chunks to exercise the 48 kHz frame carry.
	for off, n := 0, 0; off < len(src); {
		step := 2 * (n%7 + 1)
		n++
		if off+step > len(src) {
			step = len(src) - off
		}
		enc.Feed48k(src[off:off+step], func(p []byte) { packets = append(packets, p) })
		off += step
	}
	if len(packets) != 10 {
		t.Fatalf("200ms 应产生 10 个 20ms 数据包，实际 %d", len(packets))
	}
	var got []int16
	for i, p := range packets {
		if len(p) != PacketSize || p[0] != Opcode || p[1] != Version {
			t.Fatalf("第 %d 个数据包格式错误", i)
		}
		pcm, err := Decode(p)
		if err != nil {
			t.Fatalf("第 %d 个数据包解码失败：%v", i, err)
		}
		got = append(got, pcm...)
	}
	if len(got) != FrameSamples*Channels*len(packets) {
		t.Fatalf("解码长度错误：%d", len(got))
	}
	// Decoded signal should correlate strongly with the 440 Hz source.
	ref := make([]int16, len(got)/Channels)
	for i := range ref {
		ref[i] = int16(12000 * math.Sin(2*math.Pi*440*float64(i)/SampleRate))
	}
	var dot, norm1, norm2 float64
	for i := range ref {
		a, b := float64(got[i*Channels]), float64(ref[i])
		dot += a * b
		norm1 += a * a
		norm2 += b * b
	}
	corr := dot / math.Sqrt(norm1*norm2)
	if corr < 0.95 {
		t.Fatalf("解码信号相关性过低：%.4f", corr)
	}
}

func TestEncoderStateIsSelfContained(t *testing.T) {
	enc := NewEncoder()
	src := make([]int16, 960*2) // 960 frames at 48 kHz = 20 ms
	for i := range src {
		src[i] = int16(i * 7)
	}
	var packet []byte
	enc.Feed48k(src, func(p []byte) { packet = p })
	if packet == nil {
		t.Fatal("没有输出数据包")
	}
	pcm, err := Decode(packet)
	if err != nil {
		t.Fatal(err)
	}
	if len(pcm) != FrameSamples*Channels {
		t.Fatalf("独立数据包解码长度错误：%d", len(pcm))
	}
}

func TestDecodeRejectsMalformed(t *testing.T) {
	good := make([]byte, PacketSize)
	good[0], good[1] = Opcode, Version
	if _, err := Decode(good); err != nil {
		t.Fatalf("合法空数据包应能解码：%v", err)
	}
	bad := []struct {
		name string
		Data []byte
	}{}
	b := append([]byte(nil), good...)
	b[1] = 2
	bad = append(bad, struct {
		name string
		Data []byte
	}{"version", b})
	b = append([]byte(nil), good...)
	b[0] = 0x10
	bad = append(bad, struct {
		name string
		Data []byte
	}{"opcode", b})
	b = append([]byte(nil), good...)
	b[4] = 0xff
	b[5] = 0x7f
	bad = append(bad, struct {
		name string
		Data []byte
	}{"index", b})
	bad = append(bad, struct {
		name string
		Data []byte
	}{"size", good[:10]})
	for _, tc := range bad {
		if _, err := Decode(tc.Data); err == nil {
			t.Errorf("%s 应被拒绝", tc.name)
		}
	}
}

func TestPCM16Bytes(t *testing.T) {
	got := PCM16Bytes([]int16{0x0102, -2})
	want := []byte{0x02, 0x01, 0xfe, 0xff}
	if len(got) != len(want) {
		t.Fatalf("长度错误：%d", len(got))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("字节序错误：%v", got)
		}
	}
}
