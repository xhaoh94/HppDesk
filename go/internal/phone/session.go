// Package phone connects the foreground MyGO viewer to a desktop host.
// TLS and OPAQUE remain in the UI app. Only media crosses the receiver pipes.
package phone

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/native"

	"hppet/internal/remote"
	remoteaudio "hppet/internal/remote/audio"
	"hppet/internal/remote/pipe"
	"hppet/modules/androidbridge"
)

type Frame struct {
	Width, Height int
	Buffer        *native.Buffer
}

// Prefs 是控制端会话中途可修改的选项。
type Prefs struct {
	Privacy, LockAfter, AllowFiles bool
}

type Session struct {
	Local, Peer string
	Quality     remote.Quality
	Platform    androidbridge.Remote
	Input       chan []byte
	// Urgent carries button/key/release packets separately from best-effort
	// pointer motion, so a motion burst cannot delay or drop a click.
	Urgent chan []byte
	Change chan remote.Quality
	Prefs  chan Prefs
	// DisplayRequests 发送虚拟桌面列表、切换、新增、调分辨率与移除请求。
	DisplayRequests chan remote.Message
	// Privacy、LockAfter、AllowFiles 是发起会话时的初始选项。
	Privacy, LockAfter, AllowFiles bool
	// All callbacks run on the session goroutine. Present must call done after
	// handing the frame to MyGO, including if the window is already gone.
	Ready     func(remote.Message)
	Clip      chan remote.ClipRequest
	ClipDone  func(*remote.LocalClip, bool, string)
	allowClip bool
	Present   func(Frame, func())
	Report    func(remote.VideoStats)
	// Cursor 接收被控端的光标形状与视频内是否已嵌入光标。
	Cursor func(shape string, embedded bool)
	// Displays 接收虚拟桌面列表与操作结果（event 为消息类型）。
	Displays func(event string, msg remote.Message)
	// FallbackNote 说明本次会话自动改用的编码及原因，在 Ready 之前写入。
	FallbackNote string
	// Unlock 在系统桌面已锁定时请求对方的系统账户密码（Android 控制端）。
	// remember 为真且系统确认解锁后，由会话保存系统密码。
	Unlock func(ctx context.Context, info remote.LoginInfo) (password []byte, remember bool, ok bool)
	// DeviceKey 是控制端保存设备偏好的标识，也用于绑定保存的系统密码。
	DeviceKey string
	// Power 在已授权的控制会话中请求重启或关机（restart / shutdown）。
	Power chan string
}

type codecUnavailableError struct{ codec remote.Codec }

func (e codecUnavailableError) Error() string {
	return fmt.Sprintf("电脑缺少 %s 编码器，请检查 FFmpeg 或更换编码", e.codec)
}

// decoderTiers 在请求的画质超出设备解码能力时，按刷新率、分辨率逐级降档。
// 保留同一编码的多个编码候选由 probeDecoders 处理。
func decoderTiers(q remote.Quality) []remote.Quality {
	tiers := []remote.Quality{q}
	add := func(width, height, fps int) {
		next := q
		next.Width, next.Height, next.FPS = width, height, fps
		if !next.Valid() || slices.Contains(tiers, next) {
			return
		}
		tiers = append(tiers, next)
	}
	if q.FPS > 60 {
		add(q.Width, q.Height, 60)
	}
	if q.Width > 1920 || q.Height > 1080 {
		add(1920, 1080, min(q.FPS, 60))
	}
	if q.Width > 1280 || q.Height > 720 {
		add(1280, 720, min(q.FPS, 60))
	}
	if q.FPS > 30 {
		add(q.Width, q.Height, 30)
	}
	return tiers
}

// probeDecoders 在发出 offer 之前确认本机能启动哪些编码的解码器。
// 返回按偏好排序的候选列表：Android 不支持 AV1/H.265 时可以改用 H.264，
// 被控端没有对应编码器时还可以继续尝试下一个候选。
func probeDecoders(platform androidbridge.Remote, q remote.Quality) ([]remote.Quality, error) {
	var last error
	for _, tier := range decoderTiers(q) {
		var result []remote.Quality
		for _, codec := range remote.CodecFallbacks(tier.Codec) {
			next := tier
			next.Codec = codec
			decoder, err := platform.OpenVideo(next.Width, next.Height, next.FPS, int(codec))
			if err == nil && decoder != nil {
				_ = decoder.Close()
				result = append(result, next)
				continue
			}
			if err == nil {
				err = errors.New("安卓返回了空解码器")
			}
			last = err
		}
		if len(result) > 0 {
			return result, nil
		}
	}
	if last == nil {
		last = errors.New("没有可用的视频解码器")
	}
	return nil, fmt.Errorf("设备不支持 %s，且没有可用的兼容解码器 (%w)", q.Codec, last)
}

// probeDecoder 返回本机最优先可用的编码。
func probeDecoder(platform androidbridge.Remote, q remote.Quality) (remote.Quality, error) {
	candidates, err := probeDecoders(platform, q)
	if err != nil {
		return q, err
	}
	return candidates[0], nil
}

func (s *Session) Run(parent context.Context, password []byte) error {
	defer clear(password)
	if !s.Quality.Valid() {
		return errors.New("无效画质")
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	path, err := s.Platform.ReceiverPath()
	if err != nil || path == "" {
		return errors.New("获取安卓远程组件失败")
	}
	cfg, err := remote.TLSConfig(false)
	if err != nil {
		return err
	}
	requested := s.Quality
	candidates, err := probeDecoders(s.Platform, requested)
	if err != nil {
		return err
	}
	localFallback := candidates[0].Codec != requested.Codec
	var rejected []string
	for _, q := range candidates {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s.Quality = q
		s.FallbackNote = ""
		if q != requested {
			var reasons []string
			if q.Codec != requested.Codec && localFallback {
				reasons = append(reasons, "设备不支持 "+requested.Codec.String())
			}
			if q.Width != requested.Width || q.Height != requested.Height || q.FPS != requested.FPS {
				reasons = append(reasons, "设备解码能力不足")
			}
			if len(rejected) > 0 {
				reasons = append(reasons, "电脑缺少 "+strings.Join(rejected, "、")+" 编码器")
			}
			if len(reasons) > 0 {
				s.FallbackNote = strings.Join(reasons, "，") + "，已自动使用 " + q.Codec.String()
				if q.Width != requested.Width || q.Height != requested.Height || q.FPS != requested.FPS {
					s.FallbackNote += fmt.Sprintf(" %s %d FPS", q.Resolution(), q.FPS)
				}
			}
		}
		err = s.runCodec(ctx, path, cfg, password)
		if err == nil {
			return nil
		}
		var unavailable codecUnavailableError
		if errors.As(err, &unavailable) {
			rejected = append(rejected, unavailable.codec.String())
			continue
		}
		return err
	}
	if len(rejected) > 0 {
		return fmt.Errorf("电脑缺少 %s 编码器，请检查 FFmpeg 或更换编码", strings.Join(rejected, "、"))
	}
	return errors.New("没有可用的视频编码器")
}

func (s *Session) runCodec(parent context.Context, path string, cfg *tls.Config, password []byte) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	conn, err := remote.Dial(ctx, cfg, s.Local, s.Peer)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	conn.SetDeadline(time.Now().Add(12 * time.Second))
	reader := remote.NewReader(conn)
	var login remote.LoginInfo
	if err = remote.LoginDevice(conn, reader, password, &login); err != nil {
		return err
	}
	if login.Locked {
		if err = s.unlockDesktop(ctx, conn, reader, login); err != nil {
			return err
		}
	}

	proc := exec.CommandContext(ctx, path, "--receive", s.Local, s.Peer, strconv.Itoa(int(s.Quality.Codec)))
	in, err := proc.StdinPipe()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := proc.StdoutPipe()
	if err != nil {
		return err
	}
	defer out.Close()
	if err = proc.Start(); err != nil {
		return errors.New("无法启动接收进程，请安装完整的安卓远程测试包")
	}
	defer func() { cancel(); _ = proc.Wait() }()
	packets := readPackets(ctx, out)
	var offer pipe.Packet
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(5 * time.Second):
		return errors.New("启动接收进程超时")
	case offer = <-packets:
		if offer.Kind != pipe.Offer {
			return errors.New("启动安卓媒体接收端失败")
		}
	}
	write := func(m remote.Message) error { return writeMessage(conn, m) }
	showCursor := false
	wantAudio := true
	if err = write(remote.Message{Type: "offer", SDP: string(offer.Data), Quality: s.Quality, Privacy: s.Privacy, LockAfter: s.LockAfter, ShowCursor: &showCursor, Audio: &wantAudio}); err != nil {
		return err
	}
	answer, err := reader.Next()
	if err == nil && answer.Type == "codec-unavailable" {
		return codecUnavailableError{codec: s.Quality.Codec}
	}
	if err != nil || answer.Type != "answer" || answer.SDP == "" {
		return errors.New("电脑未接受会话，请检查是否已锁屏或正在使用")
	}
	if err = pipe.Write(in, pipe.Answer, []byte(answer.SDP)); err != nil {
		return err
	}
	s.allowClip = answer.Clipboard && answer.Control
	s.Ready(answer)
	messages := make(chan remote.Message)
	go func() {
		defer close(messages)
		for {
			conn.SetReadDeadline(time.Now().Add(10 * time.Second))
			msg, err := reader.Next()
			if err != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case messages <- msg:
			}
		}
	}()
	withAudio := answer.AudioSupported && answer.Audio != nil && *answer.Audio
	return s.play(ctx, packets, in, write, messages, answer.Control, withAudio)
}

func writeMessage(conn *tls.Conn, m remote.Message) error {
	conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	return json.NewEncoder(conn).Encode(m)
}

// unlockDesktop 处理 Windows/Linux 被控端的系统解锁：向 UI 取得系统账户
// 密码后提交给已认证的会话，并等待系统确认解锁。
func (s *Session) unlockDesktop(ctx context.Context, conn *tls.Conn, reader remote.Reader, info remote.LoginInfo) error {
	if s.Unlock == nil {
		return errors.New("请用 Windows 控制端解锁此设备")
	}
	conn.SetDeadline(time.Time{})
	password, remember, ok := s.Unlock(ctx, info)
	defer clear(password)
	if !ok || ctx.Err() != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("已取消系统解锁")
	}
	if len(password) == 0 || len(password) > 512 {
		return errors.New("系统密码长度无效")
	}
	if err := writeMessage(conn, remote.Message{Type: "unlock", SystemPassword: password}); err != nil {
		return errors.New("无法提交系统解锁请求")
	}
	conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	reply, err := reader.Next()
	if err != nil {
		return errors.New("系统解锁请求已中断")
	}
	switch reply.Type {
	case "unlocked":
		if remember && s.DeviceKey != "" {
			_ = info.SaveSystemPassword(s.DeviceKey, password)
		}
		conn.SetDeadline(time.Now().Add(12 * time.Second))
		return nil
	case "limited":
		return errors.New("系统解锁尝试过多，请稍后重试")
	default:
		// 已保存的系统密码失效时删除，避免下次仍用旧密码重试。
		if s.DeviceKey != "" {
			if saved := info.SystemPassword(s.DeviceKey); len(saved) > 0 {
				if bytes.Equal(saved, password) {
					_ = remote.ForgetSystemPassword(s.DeviceKey)
				}
				clear(saved)
			}
		}
		return errors.New("系统密码错误或系统未确认解锁")
	}
}

func readPackets(ctx context.Context, r io.Reader) <-chan pipe.Packet {
	out := make(chan pipe.Packet, 3)
	go func() {
		defer close(out)
		for {
			p, err := pipe.Read(r)
			if err != nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case out <- p:
			}
		}
	}()
	return out
}

func (s *Session) play(ctx context.Context, packets <-chan pipe.Packet, in io.Writer, write func(remote.Message) error, messages <-chan remote.Message, control, withAudio bool) error {
	transfer := remote.ClipClient{TextOnly: !s.AllowFiles}
	defer transfer.Close()
	var audioPackets chan []byte
	if withAudio {
		if player, err := s.Platform.OpenAudio(remoteaudio.SampleRate, remoteaudio.Channels); err == nil && player != nil {
			audioPackets = make(chan []byte, 32)
			audioDone := make(chan struct{})
			go func() {
				defer close(audioDone)
				for pcm := range audioPackets {
					if err := player.Write(pcm); err != nil {
						return
					}
				}
			}()
			defer func() {
				close(audioPackets)
				_ = player.Close()
				<-audioDone
			}()
		}
	}
	q := s.Quality
	decoder, err := s.Platform.OpenVideo(q.Width, q.Height, q.FPS, int(q.Codec))
	if err != nil {
		return fmt.Errorf("设备无法初始化 %s 解码器", q.Codec)
	}
	decoderName := decoder.Name()
	if decoderName == "" {
		decoderName = "MediaCodec"
	}
	defer func() {
		if decoder != nil {
			_ = decoder.Close()
		}
	}()
	keep := time.NewTicker(2 * time.Second)
	defer keep.Stop()
	// 画质切换不是媒体时钟；20ms 足够响应 UI，同时避免无意义的高频唤醒。
	poll := time.NewTicker(20 * time.Millisecond)
	defer poll.Stop()
	var prev pipe.Counters
	var pending remote.Quality
	var cursorShape = "default"
	var cursorEmbedded bool
	var changed time.Time
	start, lastSample := time.Now(), time.Now()
	var w, h, fps int
	// One outstanding UI post, three reusable NV12 buffers. A slow UI drops
	// decoded pictures without breaking the video reference chain.
	var buffers [3]*native.Buffer
	front := 0
	ack := make(chan struct{}, 1)
	posted := false
	// 自适应抖动缓冲：按帧到达间隔的偏差估计抖动，延迟 0～15ms。
	// 网络平稳时立即解码（0 延迟），只有抖动明显增大时才平滑画面，
	// 避免局域网下为了平滑额外牺牲操作响应。
	type heldPacket struct {
		packet pipe.Packet
		due    time.Time
	}
	var held []heldPacket
	var jitter time.Duration
	var lastArrival, nextDue time.Time
	timer := time.NewTimer(time.Hour)
	if !timer.Stop() {
		<-timer.C
	}
	defer timer.Stop()
	var timerC <-chan time.Time
	arm := func(d time.Duration) {
		if d < 0 {
			d = 0
		}
		timer.Reset(d)
		timerC = timer.C
	}
	stopTimer := func() {
		if timerC != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timerC = nil
		}
	}
	resetJitter := func() {
		held = held[:0]
		stopTimer()
		jitter, lastArrival, nextDue = 0, time.Time{}, time.Time{}
	}
	// Video decode/presentation must not sit in front of input forwarding.
	// CrossDesk keeps its input worker independent from the render loop; do the
	// same here and serialize only the small framed writes to the receiver pipe.
	var pipeWriteMu sync.Mutex
	writePipe := func(kind byte, data []byte) error {
		pipeWriteMu.Lock()
		defer pipeWriteMu.Unlock()
		return pipe.Write(in, kind, data)
	}
	sendInput := func(data []byte) error {
		if !control {
			return nil
		}
		return writePipe(pipe.Input, data)
	}
	inputErr := make(chan error, 1)
	var inputStop, inputDone chan struct{}
	if control {
		inputStop, inputDone = make(chan struct{}), make(chan struct{})
		go func() {
			defer close(inputDone)
			urgent, motion := s.Urgent, s.Input
			send := func(data []byte) bool {
				if len(data) == 0 {
					return true
				}
				if err := sendInput(data); err != nil {
					select {
					case inputErr <- err:
					default:
					}
					return false
				}
				return true
			}
			for {
				// Give button/key/release packets a chance before reading the
				// best-effort motion stream. This is the same edge-priority rule
				// used by the receiver and prevents a move burst from delaying a
				// click.
				if urgent != nil {
					select {
					case <-inputStop:
						return
					case <-ctx.Done():
						return
					case data, ok := <-urgent:
						if !ok {
							urgent = nil
							continue
						}
						if !send(data) {
							return
						}
						continue
					default:
					}
				}
				if urgent == nil && motion == nil {
					return
				}
				select {
				case <-inputStop:
					return
				case <-ctx.Done():
					return
				case data, ok := <-urgent:
					if !ok {
						urgent = nil
						continue
					}
					if !send(data) {
						return
					}
				case data, ok := <-motion:
					if !ok {
						motion = nil
						continue
					}
					if len(data) == 0 || data[0] != 1 {
						if !send(data) {
							return
						}
						continue
					}
					// A caller using a larger compatibility channel may still have
					// several moves queued. Keep the newest absolute endpoint and
					// discard stale endpoints before writing to the pipe.
					for {
						select {
						case next, ok := <-motion:
							if !ok {
								motion = nil
								if !send(data) {
									return
								}
								break
							}
							if len(next) > 0 && next[0] == 1 {
								data = next
								continue
							}
							if !send(data) || !send(next) {
								return
							}
							break
						default:
							if !send(data) {
								return
							}
							break
						}
						break
					}
				}
			}
		}()
		defer func() {
			close(inputStop)
			select {
			case <-inputDone:
			case <-time.After(200 * time.Millisecond):
			}
		}()
	}
	for {
		var packet pipe.Packet
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-inputErr:
			return err
		case req := <-s.Clip:
			if s.allowClip && control {
				if err = transfer.Start(ctx, req, write); err != nil {
					return err
				}
			}
			continue
		case prefs := <-s.Prefs:
			transfer.TextOnly = !prefs.AllowFiles
			if err = write(remote.Message{Type: "prefs", Privacy: prefs.Privacy, LockAfter: prefs.LockAfter}); err != nil {
				return err
			}
			continue
		case req := <-s.DisplayRequests:
			if req.Type == "screens" || req.Type == "screen-switch" || req.Type == "virtual-add" || req.Type == "virtual-resize" || req.Type == "virtual-remove" {
				if err = write(req); err != nil {
					return err
				}
			}
			continue
		case m, ok := <-transfer.Out:
			if !ok {
				transfer.Out = nil
				continue
			}
			if err = write(m); err != nil {
				return err
			}
			if m.Block.Kind == "done" || m.Block.Kind == "error" {
				transfer.Out = nil
			}
			continue
		case msg, ok := <-messages:
			if !ok {
				return errors.New("连接中断或对方已停止共享")
			}
			if msg.Type == "codec-error" {
				return fmt.Errorf("被控端 %s 编码失败，请检查 FFmpeg 或更换编码", q.Codec)
			}
			if msg.Type == "power-ok" || msg.Type == "power-failed" {
				continue
			}
			if msg.Type == "screens" || msg.Type == "screen-switched" || msg.Type == "virtual-added" || msg.Type == "virtual-updated" || msg.Type == "virtual-removed" || msg.Type == "screen-error" {
				if s.Displays != nil {
					s.Displays(msg.Type, msg)
				}
				continue
			}
			if msg.Type == "screen-answer" || msg.Type == "screen-closed" {
				continue
			}
			if msg.Type != "pong" {
				if !control || !s.allowClip || s.ClipDone == nil {
					return errors.New("剪贴板未授权")
				}
				if err = transfer.Receive(msg, s.ClipDone); err != nil {
					return err
				}
			}
			continue
		case <-ack:
			posted = false
			continue
		case action := <-s.Power:
			if control && (action == "restart" || action == "shutdown") {
				if err = write(remote.Message{Type: "power", Power: action}); err != nil {
					return err
				}
			}
			continue
		case <-keep.C:
			if w == 0 && time.Since(start) > 12*time.Second {
				return errors.New("未收到画面，请检查电脑的 UDP 防火墙和显示器")
			}
			if err = write(remote.Message{Type: "ping"}); err != nil {
				return err
			}
			continue
		case next := <-s.Change:
			if next.Valid() {
				next.Codec = q.Codec
				if next == q {
					pending = remote.Quality{}
					continue
				}
				pending = next
			}
			continue
		case <-poll.C:
			// poll 只负责检查画质切换；没有媒体包时不能落入下面的
			// 解码路径，否则会拿空 packet 调用解码器并产生无效唤醒。
			if pending.Valid() && time.Since(changed) > time.Second {
				if err = write(remote.Message{Type: "quality", Quality: pending}); err != nil {
					return err
				}
				if q.Width != pending.Width || q.Height != pending.Height {
					_ = decoder.Close()
					decoder, err = s.Platform.OpenVideo(pending.Width, pending.Height, pending.FPS, int(q.Codec))
					if err != nil {
						return errors.New("无法切换解码分辨率")
					}
					decoderName = decoder.Name()
					if decoderName == "" {
						decoderName = "MediaCodec"
					}
				}
				q, changed, pending = pending, time.Now(), remote.Quality{}
				resetJitter()
			}
			continue
		case <-timerC:
			timerC = nil
			if len(held) == 0 {
				continue
			}
			packet = held[0].packet
			held = held[1:]
			if len(held) > 0 {
				arm(time.Until(held[0].due))
			}
		case p, ok := <-packets:
			if !ok {
				return errors.New("媒体接收进程已断开")
			}
			switch p.Kind {
			case pipe.Audio:
				if audioPackets != nil {
					pcm, err := remoteaudio.Decode(p.Data)
					if err == nil {
						data := remoteaudio.PCM16Bytes(pcm)
						select {
						case audioPackets <- data:
						default:
							select {
							case <-audioPackets:
							default:
							}
							select {
							case audioPackets <- data:
							default:
							}
						}
					}
				}
				continue
			case pipe.Cursor:
				if len(p.Data) >= 2 {
					switch p.Data[0] {
					case 0x10:
						cursorEmbedded = p.Data[1] != 0
					case 0x11:
						n := int(p.Data[1])
						if len(p.Data) >= 2+n {
							cursorShape = string(p.Data[2 : 2+n])
						}
					}
					if s.Cursor != nil {
						s.Cursor(cursorShape, cursorEmbedded)
					}
				}
				continue
			case pipe.Stats:
				var stats pipe.Counters
				if json.Unmarshal(p.Data, &stats) != nil {
					return errors.New("无法读取连接统计")
				}
				now := time.Now()
				s.Report(remote.SampleVideo(prev, stats, now.Sub(lastSample), fps, w, h, q.Codec, decoderName))
				prev, lastSample, fps = stats, now, 0
				continue
			case pipe.KeyFrame, pipe.DeltaFrame:
				now := time.Now()
				period := time.Second / time.Duration(q.FPS)
				if !lastArrival.IsZero() {
					dev := now.Sub(lastArrival) - period
					if dev < 0 {
						dev = -dev
					}
					if dev > period {
						dev = period
					}
					jitter = jitter*85/100 + dev*15/100
				}
				lastArrival = now
				delay := jitter * 2
				if delay > 15*time.Millisecond {
					delay = 15 * time.Millisecond
				}
				delay = delay / time.Millisecond * time.Millisecond
				if delay < 4*time.Millisecond {
					delay = 0
				}
				if p.Kind == pipe.KeyFrame {
					// 关键帧是恢复点，立即解码，避免抖动缓冲额外增加恢复延迟。
					held = held[:0]
					stopTimer()
					packet = p
					break
				}
				if len(held) == 0 && delay == 0 {
					packet = p
					break
				}
				if len(held) >= 8 {
					held = held[:0]
					stopTimer()
					resetJitter()
					if err := writePipe(pipe.Refresh, []byte{1}); err != nil {
						return err
					}
					continue
				}
				due := now.Add(delay)
				if len(held) > 0 {
					due = nextDue
					if due.Before(now) {
						due = now
					}
				}
				nextDue = due.Add(period)
				held = append(held, heldPacket{packet: p, due: due})
				if timerC == nil {
					arm(time.Until(held[0].due))
				}
				continue
			default:
				return errors.New("无法识别的媒体数据")
			}
		}
		if size := q.Width * q.Height * 3 / 2; buffers[front] == nil || len(buffers[front].Bytes()) < size {
			buffers[front] = native.NewBuffer(size)
		}
		frame := buffers[front]
		dim, err := decoder.Decode(packet.Data, packet.Kind == pipe.KeyFrame, frame)
		if err != nil {
			return fmt.Errorf("安卓 %s 解码失败 (%w)", q.Codec, err)
		}
		if dim < 0 {
			if err := writePipe(pipe.Refresh, []byte{1}); err != nil {
				return err
			}
			continue
		}
		if dim == 0 || posted {
			continue
		}
		w, h = dim>>16, dim&65535
		if w < 2 || h < 2 || w > remote.MaxVideoWidth || h > remote.MaxVideoHeight || w*h*3/2 > len(frame.Bytes()) || w%2 != 0 || h%2 != 0 {
			return errors.New("画面尺寸不支持")
		}
		posted = true
		front = (front + 1) % len(buffers)
		fps++
		s.Present(Frame{w, h, frame}, func() { ack <- struct{}{} })
	}
}
