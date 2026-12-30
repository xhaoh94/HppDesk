package phone

import (
	"bytes"
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/native"
	"hppet/internal/remote"
	remoteaudio "hppet/internal/remote/audio"
	"hppet/internal/remote/pipe"
	"hppet/modules/androidbridge"
)

type testPlatform struct {
	androidbridge.Remote
	opened      []*testDecoder
	unsupported map[int]bool
	audio       *testAudioPlayer
	openedAudio bool
}

type testAudioPlayer struct {
	written chan []byte
	closed  atomic.Bool
}

func (p *testAudioPlayer) Write(pcm []byte) error {
	select {
	case p.written <- append([]byte(nil), pcm...):
	default:
	}
	return nil
}

func (p *testAudioPlayer) Close() error {
	p.closed.Store(true)
	return nil
}

type testDecoder struct {
	width, height int
	closed        bool
	empty         int
}

func (p *testPlatform) OpenAudio(rate, channels int) (androidbridge.AudioPlayer, error) {
	p.openedAudio = true
	if p.audio == nil {
		return nil, errors.New("audio unavailable")
	}
	return p.audio, nil
}

func (p *testPlatform) OpenVideo(w, h, fps, codec int) (androidbridge.VideoDecoder, error) {
	if p.unsupported[codec] {
		return nil, errors.New("decoder unavailable")
	}
	d := &testDecoder{width: w, height: h}
	p.opened = append(p.opened, d)
	return d, nil
}

func (d *testDecoder) Name() string { return "硬解" }

func (d *testDecoder) Decode(packet []byte, key bool, buf *native.Buffer) (int, error) {
	if d.closed {
		return 0, errors.New("decoder closed")
	}
	if len(packet) == 0 {
		d.empty++
		return 0, nil
	}
	if !key {
		return -1, nil
	}
	buf.Bytes()[0] = packet[0]
	return d.width<<16 | d.height, nil
}

func (d *testDecoder) Close() error {
	d.closed = true
	return nil
}

func TestProbeDecoderFallback(t *testing.T) {
	platform := &testPlatform{unsupported: map[int]bool{int(remote.H265): true, int(remote.AV1): true}}
	q := remote.Presets[0]
	q.Codec = remote.AV1
	got, err := probeDecoder(platform, q)
	if err != nil || got.Codec != remote.H264 || len(platform.opened) != 1 || !platform.opened[0].closed {
		t.Fatalf("未降级到可用解码器: %v %v", got, err)
	}
}

func TestProbeDecodersKeepsAllLocalCandidates(t *testing.T) {
	platform := &testPlatform{unsupported: map[int]bool{int(remote.H265): true}}
	q := remote.Presets[0]
	q.Codec = remote.H265
	got, err := probeDecoders(platform, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Codec != remote.H264 || got[1].Codec != remote.AV1 {
		t.Fatalf("候选解码顺序错误: %+v", got)
	}
	if len(platform.opened) != 2 || !platform.opened[0].closed || !platform.opened[1].closed {
		t.Fatalf("探测后未关闭解码器: %+v", platform.opened)
	}
}

func TestDecoderTiers(t *testing.T) {
	q := remote.Quality{Width: 3840, Height: 2160, FPS: 120, Mbps: 20, Codec: remote.H265}
	tiers := decoderTiers(q)
	if len(tiers) < 4 || tiers[0] != q {
		t.Fatalf("降档顺序错误: %+v", tiers)
	}
	found := false
	for _, tier := range tiers {
		if tier.Width == 1920 && tier.Height == 1080 && tier.FPS == 60 {
			found = true
		}
	}
	if !found {
		t.Fatalf("缺少 1080p60 降档: %+v", tiers)
	}
}

func TestCodecUnavailableErrorText(t *testing.T) {
	err := codecUnavailableError{codec: remote.H265}
	if got := err.Error(); got != "电脑缺少 H.265 编码器，请检查 FFmpeg 或更换编码" {
		t.Fatalf("提示文案错误: %s", got)
	}
}

func TestSessionPermissions(t *testing.T) {
	for _, control := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var dst bytes.Buffer
			platform := new(testPlatform)
			s := &Session{Quality: remote.Presets[0], Platform: platform, Input: make(chan []byte, 1)}
			done := make(chan error, 1)
			go func() { done <- s.play(ctx, nil, &dst, nil, nil, control, false) }()
			s.Input <- []byte{5, 0, 0, 3, 'T', 'a', 'b'}
			synctest.Wait()
			cancel()
			if !errors.Is(<-done, context.Canceled) || !platform.opened[0].closed {
				t.Fatal("session did not close")
			}
			if control {
				p, err := pipe.Read(&dst)
				if err != nil || p.Kind != pipe.Input || string(p.Data[4:]) != "Tab" {
					t.Fatalf("invalid input %v %v", p, err)
				}
			} else if dst.Len() != 0 {
				t.Fatal("input forwarded while viewing only")
			}
		})
	}
}

func TestSessionDisplayRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		platform := new(testPlatform)
		s := &Session{Quality: remote.Presets[0], Platform: platform, DisplayRequests: make(chan remote.Message, 1)}
		packets := make(chan pipe.Packet, 1)
		messages := make(chan remote.Message, 2)
		var dst bytes.Buffer
		var sent []remote.Message
		write := func(m remote.Message) error { sent = append(sent, m); return nil }
		type event struct {
			name string
			msg  remote.Message
		}
		var events []event
		s.Displays = func(name string, msg remote.Message) { events = append(events, event{name, msg}) }
		done := make(chan error, 1)
		go func() { done <- s.play(ctx, packets, &dst, write, messages, false, false) }()
		s.DisplayRequests <- remote.Message{Type: "virtual-add", Width: 1920, Height: 1080}
		synctest.Wait()
		if len(sent) != 1 || sent[0].Type != "virtual-add" || sent[0].Width != 1920 {
			t.Fatalf("display request not forwarded: %+v", sent)
		}
		list := &remote.DisplayList{Screens: []remote.Screen{{ID: 2, Name: "主屏", Width: 1920, Height: 1080, Primary: true}}}
		messages <- remote.Message{Type: "screens", ActiveScreen: 2, Displays: list}
		messages <- remote.Message{Type: "screen-error", Reason: "测试错误"}
		synctest.Wait()
		if len(events) != 2 || events[0].name != "screens" || events[1].name != "screen-error" || events[1].msg.Reason != "测试错误" {
			t.Fatalf("display events not delivered: %+v", events)
		}
		cancel()
		if !errors.Is(<-done, context.Canceled) {
			t.Fatal("session did not close")
		}
	})
}

func TestSessionAudioPlayback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		platform := &testPlatform{audio: &testAudioPlayer{written: make(chan []byte, 1)}}
		s := &Session{Quality: remote.Presets[0], Platform: platform}
		packets := make(chan pipe.Packet, 1)
		var dst bytes.Buffer
		done := make(chan error, 1)
		go func() {
			done <- s.play(ctx, packets, &dst, func(remote.Message) error { return nil }, nil, false, true)
		}()
		var encoded []byte
		enc := remoteaudio.NewEncoder()
		enc.Feed48k(make([]int16, 48*2*20), func(pkt []byte) {
			encoded = append([]byte(nil), pkt...)
		})
		packets <- pipe.Packet{Kind: pipe.Audio, Data: encoded}
		synctest.Wait()
		select {
		case pcm := <-platform.audio.written:
			if len(pcm) != remoteaudio.FrameSamples*remoteaudio.Channels*2 {
				t.Fatalf("音频帧长度错误: %d", len(pcm))
			}
		default:
			t.Fatal("未播放解码后的音频")
		}
		cancel()
		if !errors.Is(<-done, context.Canceled) || !platform.audio.closed.Load() {
			t.Fatal("会话结束时未关闭音频输出")
		}
	})
}

func TestSessionVideo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		platform := new(testPlatform)
		s := &Session{Quality: remote.Presets[0], Platform: platform, Change: make(chan remote.Quality, 1)}
		packets := make(chan pipe.Packet, 2)
		var dst bytes.Buffer
		var presented []Frame
		var release func()
		s.Present = func(f Frame, done func()) {
			presented = append(presented, f)
			release = done
		}
		var sent []remote.Message
		write := func(m remote.Message) error { sent = append(sent, m); return nil }
		done := make(chan error, 1)
		go func() { done <- s.play(ctx, packets, &dst, write, nil, false, false) }()
		packets <- pipe.Packet{Kind: pipe.KeyFrame, Data: []byte{10}}
		packets <- pipe.Packet{Kind: pipe.KeyFrame, Data: []byte{20}}
		synctest.Wait()
		if len(presented) != 1 || presented[0].Buffer.Bytes()[0] != 10 {
			t.Fatal("overwrote a frame in use")
		}
		if platform.opened[0].empty != 0 {
			t.Fatalf("轮询不能向解码器发送空媒体包: %d", platform.opened[0].empty)
		}
		release()
		s.Change <- remote.Presets[1]
		time.Sleep(50 * time.Millisecond)
		synctest.Wait()
		if len(sent) != 1 || sent[0].Type != "quality" || sent[0].Quality != remote.Presets[1] || len(platform.opened) != 2 || !platform.opened[0].closed {
			t.Fatal("decoder was not replaced on resolution change")
		}
		packets <- pipe.Packet{Kind: pipe.DeltaFrame, Data: []byte{30}}
		packets <- pipe.Packet{Kind: pipe.KeyFrame, Data: []byte{40}}
		synctest.Wait()
		if p, err := pipe.Read(&dst); err != nil || p.Kind != pipe.Refresh {
			t.Fatal("missing keyframe request")
		}
		if len(presented) != 2 || presented[1].Width != 1920 || presented[1].Height != 1080 || presented[1].Buffer.Bytes()[0] != 40 {
			t.Fatal("new frame not presented")
		}
		release()
		cancel()
		if !errors.Is(<-done, context.Canceled) || !platform.opened[1].closed {
			t.Fatal("second decoder not closed")
		}
	})
}
