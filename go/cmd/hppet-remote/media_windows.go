//go:build windows && amd64 && cgo

// SPDX-License-Identifier: AGPL-3.0-only
package main

/*
#cgo CFLAGS: -I${SRCDIR}/../../../remote/native
#include "remote.h"
#include <stdlib.h>
static const hp_api *api;
static int load(uintptr_t sym){
    api=((const hp_api *(*)(void))sym)();
    return api && api->version==5;
}
static void *create(char *a,char *b,int v,int c,int codec,int cursor){return api->create(a,b,v,c,codec,cursor);}
static int capture(void *p,hp_picture *pic,unsigned char *buf,int n){return api->capture(p,pic,buf,n);}
static int encoded(void *p,unsigned char *buf,int n,int *key){return api->encoded(p,buf,n,key);}
static int publish(void *p,unsigned char *buf,int n,int key,uint32_t ts){return api->publish(p,buf,n,key,ts);}
static void destroy(void *p){api->close(p);}
static int signal_sdp(void *p,char *s,char *out,int cap){return api->signal(p,s,out,cap);}
static int stream(void *p,int w,int h,int fps,int bps,uint32_t screen){return api->stream(p,w,h,fps,bps,screen);}
static int readpic(void *p,hp_picture *pic,unsigned char *bytes,int n,int gpu){return api->poll(p,pic,bytes,n,gpu);}
static int sendmsg(void *p,unsigned char *data,int n){return api->send(p,data,n);}
static void stats(void *p,hp_stats *out){api->stats(p,out);}
static int desktop(void){return api->desktop();}
static int audio_start(void *p,int m){return api->audio_start(p,m);}
static void audio_stop(void *p){api->audio_stop(p);}
static int audio_read(void *p,void *b,int n){return api->audio_read(p,(int16_t *)b,n);}
static int audio_play_start(void *p,int r,int c){return api->audio_play_start(p,r,c);}
static int audio_play_write(void *p,void *b,int n){return api->audio_play_write(p,(const int16_t *)b,n);}
static void audio_play_stop(void *p){api->audio_play_stop(p);}
static int read_message(void *p,unsigned char *b,int n){return api->read_message(p,b,n);}
static int send_data(void *p,unsigned char *b,int n){return api->send_data(p,b,n);}
*/
import "C"

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"hppet/internal/remote"
	remoteaudio "hppet/internal/remote/audio"
)

var loadMedia = sync.OnceValue(func() error {
	path, err := os.Executable()
	if err != nil {
		return err
	}
	return loadLibrary(filepath.Join(filepath.Dir(path), "hppet-media.dll"))
})

func loadLibrary(path string) error {
	// The headless host never starts the GUI toolkit. Set DPI awareness before
	// DXGI enumerates monitors so that capture and input both use physical pixels.
	dpi := windows.NewLazySystemDLL("user32.dll").NewProc("SetProcessDpiAwarenessContext")
	if dpi.Find() == nil {
		dpi.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2
	}
	dll, err := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR|windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
	if err != nil {
		return fmt.Errorf("载入远程组件失败，请检查系统媒体功能包和安装文件 (%w)", err)
	}
	sym, err := windows.GetProcAddress(dll, "hppet_remote_v5")
	if err != nil || C.load(C.uintptr_t(sym)) == 0 {
		return errors.New("远程组件版本不一致")
	}
	return nil
}

func flag(v bool) C.int {
	if v {
		return 1
	}
	return 0
}

type media struct {
	ptr    unsafe.Pointer
	screen uint32
	extraVideo
}

func openMedia(local, peer string, view, control bool, codec remote.Codec) (*media, error) {
	return openMediaWithCursor(local, peer, view, control, codec, true)
}

func openMediaWithCursor(local, peer string, view, control bool, codec remote.Codec, showCursor bool) (*media, error) {
	var path string
	// Windows 主机优先使用 Media Foundation 硬件 HEVC；只有硬件不可用时
	// 才回退到 FFmpeg libx265，因此不在这里提前探测 FFmpeg。
	if view || codec != remote.H265 {
		var err error
		path, err = codecTool(codec, view)
		if err != nil {
			return nil, err
		}
	}
	a, b := C.CString(local), C.CString(peer)
	defer C.free(unsafe.Pointer(a))
	defer C.free(unsafe.Pointer(b))
	ptr := C.create(a, b, flag(view), flag(control), C.int(codec), flag(showCursor))
	if ptr == nil {
		return nil, errors.New("媒体初始化失败，请检查所选网卡和 Media Foundation")
	}
	return &media{ptr: ptr, extraVideo: extraVideo{codec: codec, path: path, waitKey: true}}, nil
}

func (m *media) close() { m.pipe.close(); C.destroy(m.ptr) }

func (m *media) capture(buf []byte) (int, int, error) {
	var pic C.hp_picture
	if C.capture(m.ptr, &pic, (*C.uchar)(unsafe.Pointer(&buf[0])), C.int(len(buf))) < 0 {
		return 0, 0, errors.New("所选屏幕采集失败")
	}
	return int(pic.width), int(pic.height), nil
}
func (m *media) publish(data []byte, key bool, ts uint32) bool {
	return C.publish(m.ptr, (*C.uchar)(unsafe.Pointer(&data[0])), C.int(len(data)), flag(key), C.uint32_t(ts)) > 0
}
func (m *media) signal(s string) (string, error) {
	if len(s) > 16384 || strings.ContainsRune(s, 0) {
		return "", errors.New("SDP 格式错误")
	}
	var in *C.char
	if s != "" {
		in = C.CString(s)
		defer C.free(unsafe.Pointer(in))
	}
	out := make([]byte, 16384)
	if rc := C.signal_sdp(m.ptr, in, (*C.char)(unsafe.Pointer(&out[0])), C.int(len(out))); rc != 0 {
		return "", fmt.Errorf("媒体协商失败 (%d)", rc)
	}
	return C.GoString((*C.char)(unsafe.Pointer(&out[0]))), nil
}

func (m *media) stream(q remote.Quality) error {
	if !q.Valid() || q.Codec != m.codec {
		return errors.New("无法共享所选屏幕")
	}
	rc := int(C.stream(m.ptr, C.int(q.Width), C.int(q.Height), C.int(q.FPS), C.int(q.Mbps*1000000), C.uint32_t(m.screen)))
	if rc < 0 {
		return errors.New("无法共享所选屏幕")
	}
	// 主机 H.265 硬件编码由原生 VideoPipeline 直接采集/编码/发送，
	// Go 侧无需再启动 FFmpeg 软件编码泵。
	m.native = rc == 1
	m.startExtra(q)
	return nil
}

func (m *media) send(p []byte) bool {
	return len(p) > 0 && C.sendmsg(m.ptr, (*C.uchar)(unsafe.Pointer(&p[0])), C.int(len(p))) >= 0
}

func (m *media) stats() stats {
	var s C.hp_stats
	C.stats(m.ptr, &s)
	return stats{uint64(s.packets), uint64(s.bytes), uint64(s.lost), uint64(s.frames), float64(s.rtt), s.connected != 0 && s.channel != 0, s.failed != 0}
}

func activeDesktop() bool { return C.desktop() != 0 }

func (m *media) encoded() (videoUnit, error) {
	if m.raw == nil {
		m.raw = make([]byte, maxVideoPacket)
	}
	var key C.int
	n := int(C.encoded(m.ptr, (*C.uchar)(unsafe.Pointer(&m.raw[0])), C.int(len(m.raw)), &key))
	if n < 0 {
		return videoUnit{}, errVideoCodec
	}
	return videoUnit{data: m.raw[:n], key: key != 0}, nil
}

func (m *media) read(dst []byte, gpu bool) (picture, error) {
	if m.codec != remote.H264 || m.native {
		return m.readExtra(dst)
	}
	var pic C.hp_picture
	if C.readpic(m.ptr, &pic, (*C.uchar)(unsafe.Pointer(&dst[0])), C.int(len(dst)), flag(gpu)) < 0 {
		return picture{}, errors.New("H.264 解码失败")
	}
	return picture{int(pic.width), int(pic.height), uintptr(pic.texture), dst}, nil
}

func (m *media) startAudio(mute bool) error {
	if C.audio_start(m.ptr, flag(mute)) < 0 {
		return errors.New("WASAPI 声音采集初始化失败")
	}
	return nil
}

func (m *media) stopAudio() {
	if m.ptr != nil {
		C.audio_stop(m.ptr)
	}
}

func (m *media) readAudio(dst []int16) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	n := int(C.audio_read(m.ptr, unsafe.Pointer(&dst[0]), C.int(len(dst))))
	if n < 0 {
		return 0, errors.New("WASAPI 声音采集已中断")
	}
	return n, nil
}

func (m *media) sendHostData(p []byte) bool {
	if len(p) == 0 || len(p) > 2048 {
		return false
	}
	return C.send_data(m.ptr, (*C.uchar)(unsafe.Pointer(&p[0])), C.int(len(p))) >= 0
}

func (m *media) readHostData() ([]byte, bool) {
	buf := make([]byte, 1024)
	n := int(C.read_message(m.ptr, (*C.uchar)(unsafe.Pointer(&buf[0])), C.int(len(buf))))
	if n <= 0 {
		return nil, false
	}
	return buf[:n], true
}

type windowsAudioOutput struct {
	m *media
}

func (o *windowsAudioOutput) WritePCM(pcm []int16) error {
	if len(pcm) == 0 {
		return nil
	}
	if C.audio_play_write(o.m.ptr, unsafe.Pointer(&pcm[0]), C.int(len(pcm))) < 0 {
		return errors.New("音频播放失败")
	}
	return nil
}

func (o *windowsAudioOutput) Close() error {
	if o.m != nil && o.m.ptr != nil {
		C.audio_play_stop(o.m.ptr)
	}
	return nil
}

func newAudioOutput(m *media) (audioOutput, error) {
	if C.audio_play_start(m.ptr, C.int(remoteaudio.SampleRate), C.int(remoteaudio.Channels)) < 0 {
		return nil, errors.New("无法打开 Windows 音频输出设备")
	}
	return &windowsAudioOutput{m: m}, nil
}
