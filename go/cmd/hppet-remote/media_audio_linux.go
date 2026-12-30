//go:build linux && !android && amd64 && cgo && hppet_remote

// SPDX-License-Identifier: AGPL-3.0-only
package main

/*
#include <stdint.h>
#include "host.h"
*/
import "C"

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime/cgo"
	"strings"
	"sync"
	"time"
	"unsafe"

	"hppet/internal/remote/audio"
)

//export viewerData
func viewerData(id C.uintptr_t, data *C.uint8_t, n C.size_t) {
	v := cgo.Handle(id).Value()
	r, ok := v.(*receiver)
	if !ok || r == nil || n == 0 || n > 2048 {
		return
	}
	b := C.GoBytes(unsafe.Pointer(data), C.int(n))
	select {
	case r.messages <- b:
	default:
		select {
		case <-r.messages:
		default:
		}
		select {
		case r.messages <- b:
		default:
		}
	}
}

func (m *media) readHostData() ([]byte, bool) {
	if m.rx == nil {
		return nil, false
	}
	select {
	case b := <-m.rx.messages:
		return b, true
	default:
		return nil, false
	}
}

func (m *media) sendHostData(p []byte) bool {
	if m.ptr == nil || len(p) == 0 || len(p) > 2048 {
		return false
	}
	return C.hp_send_data(m.ptr, (*C.uint8_t)(&p[0]), C.int(len(p))) >= 0
}

type cmdAudioOutput struct {
	mu     sync.Mutex
	cmd    *exec.Cmd
	in     io.WriteCloser
	closed bool
}

func (o *cmdAudioOutput) WritePCM(pcm []int16) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed || o.in == nil {
		return errors.New("音频播放器已关闭")
	}
	_, err := o.in.Write(audio.PCM16Bytes(pcm))
	return err
}

func (o *cmdAudioOutput) Close() error {
	o.mu.Lock()
	if o.closed {
		o.mu.Unlock()
		return nil
	}
	o.closed = true
	in := o.in
	cmd := o.cmd
	o.in = nil
	o.cmd = nil
	o.mu.Unlock()
	if in != nil {
		_ = in.Close()
	}
	if cmd != nil {
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(500 * time.Millisecond):
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			<-done
		}
	}
	return nil
}

// newAudioOutput starts a system audio sink reading raw 24 kHz stereo PCM.
func newAudioOutput(*media) (audioOutput, error) {
	type candidate struct {
		name string
		args []string
	}
	candidates := []candidate{
		{"paplay", []string{"--raw", "--format=s16le", "--rate=24000", "--channels=2", "--latency-msec=50"}},
		{"pw-play", []string{"--raw", "--format=s16", "--rate=24000", "--channels=2", "-"}},
		{"pw-cat", []string{"--playback", "--raw", "--format=s16", "--rate=24000", "--channels=2", "-"}},
		{"aplay", []string{"-q", "-t", "raw", "-f", "S16_LE", "-r", "24000", "-c", "2"}},
		{"ffplay", []string{"-nodisp", "-autoexit", "-loglevel", "quiet", "-f", "s16le", "-ar", "24000", "-ac", "2", "-i", "pipe:0"}},
	}
	lastErr := errors.New("未找到音频播放工具（需要 paplay、pw-play 或 ffplay）")
	for _, c := range candidates {
		path, err := exec.LookPath(c.name)
		if err != nil {
			continue
		}
		cmd := exec.Command(path, c.args...)
		cmd.Stdout = io.Discard
		cmd.Stderr = io.Discard
		in, err := cmd.StdinPipe()
		if err != nil {
			lastErr = err
			continue
		}
		if err := cmd.Start(); err != nil {
			_ = in.Close()
			lastErr = err
			continue
		}
		return &cmdAudioOutput{cmd: cmd, in: in}, nil
	}
	return nil, lastErr
}

const (
	linuxVirtualSink        = "hppet_remote_audio"
	linuxVirtualDescription = "HppDeskRemoteAudio"
)

type linuxAudioCapture struct {
	cmd          *exec.Cmd
	chunks       chan []int16
	errMu        sync.Mutex
	err          error
	stopOnce     sync.Once
	moduleID     string
	origSink     string
	prevMuted    string
	prevMutedSet bool
}

func (a *linuxAudioCapture) setErr(err error) {
	a.errMu.Lock()
	if a.err == nil {
		a.err = err
	}
	a.errMu.Unlock()
}

func (a *linuxAudioCapture) resultErr() error {
	a.errMu.Lock()
	defer a.errMu.Unlock()
	return a.err
}

func runPactl(args ...string) (string, error) {
	path, err := exec.LookPath("pactl")
	if err != nil {
		return "", errors.New("未找到 pactl")
	}
	out, err := exec.Command(path, args...).Output()
	return strings.TrimSpace(string(out)), err
}

func sinkIndexByName(name string) string {
	out, err := runPactl("list", "short", "sinks")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) >= 2 && f[1] == name {
			return f[0]
		}
	}
	return ""
}

func unloadStaleVirtualSinks() {
	out, err := runPactl("list", "short", "modules")
	if err != nil {
		return
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 3 || f[1] != "module-null-sink" {
			continue
		}
		for _, arg := range strings.Fields(f[2]) {
			if arg == "sink_name="+linuxVirtualSink {
				_, _ = runPactl("unload-module", strings.TrimSpace(f[0]))
				break
			}
		}
	}
}

func moveSinkInputsTo(target string) {
	out, err := runPactl("list", "short", "sink-inputs")
	if err != nil {
		return
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) >= 2 && f[0] != "" {
			_, _ = runPactl("move-sink-input", f[0], target)
		}
	}
}

func moveSinkInputsFrom(source, target string) {
	idx := sinkIndexByName(source)
	if idx == "" {
		return
	}
	out, err := runPactl("list", "short", "sink-inputs")
	if err != nil {
		return
	}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\t")
		if len(f) >= 2 && f[1] == idx {
			_, _ = runPactl("move-sink-input", f[0], target)
		}
	}
}

func (a *linuxAudioCapture) cleanupVirtual() {
	if a.origSink != "" {
		_, _ = runPactl("set-default-sink", a.origSink)
		moveSinkInputsFrom(linuxVirtualSink, a.origSink)
		if a.prevMutedSet {
			value := "0"
			if strings.Contains(strings.ToLower(a.prevMuted), "yes") {
				value = "1"
			}
			_, _ = runPactl("set-sink-mute", a.origSink, value)
		}
	}
	if a.moduleID != "" {
		_, _ = runPactl("unload-module", a.moduleID)
		a.moduleID = ""
	}
}

func (m *media) startAudio(mute bool) error {
	m.stopAudio()
	parec, err := exec.LookPath("parec")
	if err != nil {
		return errors.New("系统缺少 parec，请安装 PulseAudio/PipeWire-pulse 工具")
	}
	a := &linuxAudioCapture{chunks: make(chan []int16, 32)}
	device := "@DEFAULT_MONITOR@"
	if mute {
		unloadStaleVirtualSinks()
		orig, err := runPactl("get-default-sink")
		if err != nil || orig == "" {
			return fmt.Errorf("读取默认音频输出失败：%w", err)
		}
		prevMute, err := runPactl("get-sink-mute", orig)
		if err != nil {
			return fmt.Errorf("读取被控端静音状态失败：%w", err)
		}
		modID, err := runPactl("load-module", "module-null-sink", "sink_name="+linuxVirtualSink,
			"sink_properties=device.description="+linuxVirtualDescription)
		if err != nil || modID == "" {
			return fmt.Errorf("创建静音虚拟输出失败：%w", err)
		}
		a.moduleID = strings.TrimSpace(modID)
		a.origSink = orig
		a.prevMuted = prevMute
		a.prevMutedSet = true
		ready := false
		for i := 0; i < 20; i++ {
			if sinkIndexByName(linuxVirtualSink) != "" {
				ready = true
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if !ready {
			a.cleanupVirtual()
			return errors.New("创建静音虚拟输出失败：未找到虚拟设备")
		}
		if _, err := runPactl("set-default-sink", linuxVirtualSink); err != nil {
			a.cleanupVirtual()
			return fmt.Errorf("切换音频输出失败：%w", err)
		}
		moveSinkInputsTo(linuxVirtualSink)
		if _, err := runPactl("set-sink-mute", orig, "1"); err != nil && sinkIndexByName(orig) != "" {
			a.cleanupVirtual()
			return fmt.Errorf("静音被控端失败：%w", err)
		}
		device = linuxVirtualSink + ".monitor"
	} else if sink, err := runPactl("get-default-sink"); err == nil && sink != "" {
		device = sink + ".monitor"
	}
	cmd := exec.Command(parec,
		"--device="+device, "--format=s16le", "--rate=48000", "--channels=2",
		"--raw", "--latency-msec=20")
	cmd.Stderr = io.Discard
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		a.cleanupVirtual()
		return fmt.Errorf("启动声音采集失败：%w", err)
	}
	if err := cmd.Start(); err != nil {
		a.cleanupVirtual()
		return fmt.Errorf("启动声音采集失败：%w", err)
	}
	a.cmd = cmd
	go func() {
		defer stdout.Close()
		buf := make([]byte, 3840) // 20 ms at 48 kHz stereo int16
		for {
			if _, err := io.ReadFull(stdout, buf); err != nil {
				a.setErr(errors.New("声音采集已中断"))
				return
			}
			pcm := make([]int16, len(buf)/2)
			for i := range pcm {
				pcm[i] = int16(binary.LittleEndian.Uint16(buf[i*2:]))
			}
			select {
			case a.chunks <- pcm:
			default:
				select {
				case <-a.chunks:
				default:
				}
				select {
				case a.chunks <- pcm:
				default:
				}
			}
		}
	}()
	m.audio = a
	return nil
}

func (m *media) stopAudio() {
	a := m.audio
	if a == nil {
		return
	}
	m.audio = nil
	a.stopOnce.Do(func() {
		if a.cmd != nil && a.cmd.Process != nil {
			_ = a.cmd.Process.Kill()
			_ = a.cmd.Wait()
		}
		a.cleanupVirtual()
	})
}

func (m *media) readAudio(dst []int16) (int, error) {
	a := m.audio
	if a == nil {
		return 0, nil
	}
	written := 0
	for written < len(dst) {
		select {
		case pcm := <-a.chunks:
			n := copy(dst[written:], pcm)
			written += n
		default:
			if err := a.resultErr(); err != nil {
				return written, err
			}
			return written, nil
		}
	}
	return written, nil
}
