//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"hppet/internal/remote"
)

// hostLANIPs 返回本机可被局域网访问的私有 IPv4，主网卡优先。
func hostLANIPs() []string {
	out := make([]string, 0, 4)
	for _, l := range remote.LANs("") {
		if ip := l.IP(); ip != "" && !slices.Contains(out, ip) {
			out = append(out, ip)
			if len(out) == 8 {
				break
			}
		}
	}
	return out
}

// A reservation covers failed and in-flight logins. Successful logins clear
// their own source address. All state expires within one minute.
type attempt struct {
	ip string
	at time.Time
}
type loginLimits struct {
	mu     sync.Mutex
	recent []attempt
}

func (l *loginLimits) reserve(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	count := 0
	keep := l.recent[:0]
	for _, a := range l.recent {
		if now.Sub(a.at) >= time.Minute {
			continue
		}
		keep = append(keep, a)
		if a.ip == ip {
			count++
		}
	}
	l.recent = keep
	if count >= 5 || len(keep) >= 20 {
		return false
	}
	l.recent = append(l.recent, attempt{ip, now})
	return true
}

func (l *loginLimits) success(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	keep := l.recent[:0]
	for _, a := range l.recent {
		if a.ip != ip {
			keep = append(keep, a)
		}
	}
	l.recent = keep
}

// Embedded by the official release workflow only.
var releaseVersion string

type host struct {
	control                               bool
	clipboard, privacy, lockAfter, unlock bool
	audio, audioMute                      bool
	files                                 bool
	unlockLimits                          loginLimits
	unlocking                             atomic.Bool
	password                              *remote.PasswordRecord
	attempts                              loginLimits
	lan                                   remote.LAN
	local                                 string
	mu                                    sync.RWMutex
	peers                                 map[string]remote.Peer
	busy                                  atomic.Bool
	serial                                atomic.Uint64
}

func (h *host) refresh(peers []remote.Peer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.peers = map[string]remote.Peer{}
	for _, p := range peers {
		if p.IP != "" && p.IP != h.local && p.IP == remote.IPv4(p.IP) {
			h.peers[p.IP] = p
		}
	}
}

// lanReady 判断当前监听模式依赖的网卡是否仍然有效。监听全部地址（默认全 IP
// 可访问）使用通配监听，不因局域网网卡增删而暂停。
func (h *host) lanReady() bool {
	return !h.lan.Enabled() || h.lan.All || h.lan.Current()
}

func (h *host) find(ip string) (remote.Peer, bool) {
	if h.lan.Enabled() {
		// 默认全 IP 可访问时优先识别已知组网节点，其余私有 IPv4 来源按局域网设备处理；
		// 本机地址除外。
		if h.lan.All && ip != h.local {
			h.mu.RLock()
			p, ok := h.peers[ip]
			h.mu.RUnlock()
			if ok {
				return p, true
			}
		}
		ok := h.lan.Allows(ip)
		if h.lan.All && ip == h.local {
			ok = false
		}
		return remote.Peer{ID: "lan", IP: ip, Name: "局域网设备"}, ok
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	p, ok := h.peers[ip]
	return p, ok
}

type request struct {
	conn   *tls.Conn
	peer   remote.Peer
	reader remote.Reader
	offer  remote.Message
}

func (h *host) accept(ctx context.Context, ln net.Listener, cfg *tls.Config, in chan<- request) error {
	slots := make(chan struct{}, 8)
	for {
		raw, err := ln.Accept()
		if err != nil {
			return err
		}
		peer, ok := h.find(raw.RemoteAddr().(*net.TCPAddr).IP.String())
		if !ok {
			raw.Close()
			continue
		}
		select {
		case slots <- struct{}{}:
		default:
			raw.Close()
			continue
		}
		go func() {
			defer func() { <-slots }()
			c := tls.Server(raw, cfg)
			handed := false
			defer func() {
				if !handed {
					c.Close()
				}
			}()
			c.SetDeadline(time.Now().Add(4 * time.Second))
			reader := remote.NewReader(c)
			msg, err := reader.Next()
			if err != nil {
				return
			}
			respond := func(kind string) {
				m := remote.Message{Type: kind, Platform: runtime.GOOS}
				if addr, ok := raw.RemoteAddr().(*net.TCPAddr); ok && addr.IP != nil {
					m.PeerIP = addr.IP.String()
				}
				if h.lan.Enabled() {
					m.LANIPs = hostLANIPs()
				}
				_ = json.NewEncoder(c).Encode(m)
			}
			if msg.Type == "probe" {
				if h.busy.Load() || h.unlocking.Load() {
					respond("busy")
				} else if !activeDesktop() {
					if h.control && h.unlock && remote.SystemUnlockSupported() {
						respond("unlockable")
					} else {
						respond("locked")
					}
				} else {
					respond("ready")
				}
				return
			}
			if msg.Type != "login" || len(msg.Proof) == 0 {
				return
			}
			isFile := msg.Purpose == "files"
			if msg.Purpose != "" && !isFile {
				return
			}
			if (h.busy.Load() || h.unlocking.Load()) && !isFile {
				respond("busy")
				return
			}
			if !isFile && !activeDesktop() && !h.unlock {
				respond("locked")
				return
			}
			if !h.attempts.reserve(peer.IP, time.Now()) {
				respond("limited")
				return
			}
			c.SetDeadline(time.Now().Add(12 * time.Second))
			if h.password.Authenticate(c, reader, msg) != nil {
				respond("denied")
				return
			}
			h.attempts.success(peer.IP)
			if !isFile && !activeDesktop() {
				if !h.unlock || !h.control || !h.unlockSystem(ctx, c, reader, peer) {
					return
				}
				c.SetDeadline(time.Now().Add(12 * time.Second))
			} else {
				respond("authenticated")
			}
			msg, err = reader.Next()
			if err != nil {
				return
			}
			if isFile {
				if msg.Type != "files" {
					return
				}
				if !h.files {
					_ = put(c, remote.Message{Type: "files-denied"})
					return
				}
				if err := put(c, remote.Message{Type: "files-ready", Platform: runtime.GOOS}); err != nil {
					return
				}
				c.SetDeadline(time.Time{})
				_ = serveHostFiles(ctx, reader.Reader, c)
				return
			}
			// 已认证的连接可请求一次网络唤醒包，由本机在同一网段的接口上发出，
			// 供控制端在目标关机时通过组网内的在线节点代为唤醒；随后关闭连接。
			if msg.Type == "wake" {
				if h.control && remote.SendWake(msg.WakeMAC, msg.WakeIP) {
					respond("woke")
				} else {
					respond("wake-failed")
				}
				return
			}
			if msg.Type != "offer" || !msg.Quality.Valid() || msg.SDP == "" {
				return
			}
			if !h.busy.CompareAndSwap(false, true) {
				respond("busy")
				return
			}
			select {
			case in <- request{c, peer, reader, msg}:
				handed = true
			case <-ctx.Done():
				h.busy.Store(false)
			}
		}()
	}
}

// 锁屏期间只接受一次独立的系统认证，不协商媒体，不创建键鼠通道。
func (h *host) unlockSystem(ctx context.Context, c *tls.Conn, reader remote.Reader, peer remote.Peer) bool {
	if !h.unlocking.CompareAndSwap(false, true) {
		return false
	}
	defer h.unlocking.Store(false)
	check := func() bool {
		p, ok := h.find(peer.IP)
		return ctx.Err() == nil && ok && p.ID == peer.ID && !h.busy.Load() && h.lanReady()
	}
	if !check() {
		return false
	}
	account, session := lockedAccount(ctx)
	if account == "" || session == "" {
		_ = put(c, remote.Message{Type: "locked"})
		return false
	}
	if put(c, remote.Message{Type: "authenticated", Platform: runtime.GOOS, Locked: true, Account: account}) != nil {
		return false
	}
	c.SetReadDeadline(time.Now().Add(90 * time.Second))
	msg, err := reader.Next()
	defer clear(msg.SystemPassword)
	if err != nil || msg.Type != "unlock" || len(msg.SystemPassword) < 1 || len(msg.SystemPassword) > 512 || !check() {
		return false
	}
	if !h.unlockLimits.reserve("desktop", time.Now()) {
		_ = put(c, remote.Message{Type: "limited"})
		return false
	}
	if !authenticateDesktop(ctx, account, session, peer.IP, msg.SystemPassword, check) || !activeDesktop() {
		_ = put(c, remote.Message{Type: "unlock-failed"})
		return false
	}
	h.unlockLimits.success("desktop")
	return put(c, remote.Message{Type: "unlocked"}) == nil
}

// 组网刚启动或地址切换时，虚拟网卡地址可能比节点列表晚几百毫秒就绪；
// 短暂重试监听，避免把这一瞬间的竞态当成启动失败抛给用户。
func listenHost(ctx context.Context, local string) (net.Listener, error) {
	addr := fmt.Sprintf("%s:%d", local, remote.Port)
	deadline := time.Now().Add(5 * time.Second)
	for {
		ln, err := net.Listen("tcp4", addr)
		if err == nil {
			return ln, nil
		}
		if !isAddrNotAvailable(err) && !isAddrInUse(err) {
			return nil, err
		}
		if !time.Now().Before(deadline) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func listenError(local string, err error) error {
	if local == "0.0.0.0" {
		local = "所有局域网地址"
	}
	switch {
	case isAddrInUse(err):
		return fmt.Errorf("无法在本机地址启用远程服务：端口 %d 已被占用，请关闭占用该端口的程序后重试 (%w)", remote.Port, err)
	case isAddrNotAvailable(err):
		return fmt.Errorf("无法在本机地址启用远程服务：本机地址 %s 尚未就绪，请确认组网或网卡已连接 (%w)", local, err)
	case isBindPermissionError(err):
		return fmt.Errorf("无法在本机地址启用远程服务：系统拒绝监听 %s:%d，请检查防火墙或安全软件 (%w)", local, remote.Port, err)
	default:
		return fmt.Errorf("无法在本机地址启用远程服务 (%w)", err)
	}
}

func serve(ctx context.Context, c remote.Command, cmds <-chan remote.Command) error {
	if c.KeepAwake {
		if stop, e := remote.PreventSleep(); e != nil {
			notify(remote.Event{State: "warning", Detail: "保持唤醒未生效：" + e.Error()})
		} else {
			defer stop()
		}
	}
	var password *remote.PasswordRecord
	var err error
	if c.Privileged && len(c.CredentialRecord) > 0 {
		password, err = remote.ParsePasswordRecord(c.CredentialRecord)
		clear(c.CredentialRecord)
	} else {
		password, err = remote.LoadPassword(c.Credential)
	}
	if err != nil {
		return err
	}
	cfg, err := remote.TLSConfig(true)
	if err != nil {
		return err
	}
	bind := c.Local
	if c.LAN.All {
		// 监听全部局域网地址：绑定通配地址，交给每个会话从连接本地地址取网卡 IP。
		bind = "0.0.0.0"
	}
	ln, err := listenHost(ctx, bind)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return listenError(bind, err)
	}
	defer ln.Close()
	unlock := c.Control && c.Unlock && remote.SystemUnlockSupported()
	h := &host{local: c.Local, lan: c.LAN, control: c.Control, clipboard: c.Control && c.Clipboard, privacy: c.Privacy, lockAfter: c.LockAfter, audio: c.Audio, audioMute: c.AudioMute, files: c.Files, unlock: unlock, password: password}
	h.refresh(c.Peers)
	in := make(chan request)
	stopped := make(chan error, 1)
	go func() { stopped <- h.accept(ctx, ln, cfg, in) }()
	notify(remote.Event{State: "listening"})
	for {
		select {
		case <-ctx.Done():
			return nil
		case err = <-stopped:
			return err
		case cmd := <-cmds:
			if cmd.Op == "peers" {
				h.refresh(cmd.Peers)
			}
		case req := <-in:
			err := h.session(ctx, req, cmds)
			req.conn.Close()
			h.busy.Store(false)
			ev := remote.Event{State: "listening"}
			if err != nil {
				ev.Detail = err.Error()
			}
			notify(ev)
		}
	}
}

func incoming(ctx context.Context, r remote.Reader) <-chan remote.Message {
	ch := make(chan remote.Message)
	go func() {
		defer close(ch)
		for {
			m, err := r.Next()
			if err != nil {
				return
			}
			select {
			case ch <- m:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch
}

func put(c net.Conn, msg remote.Message) error {
	c.SetWriteDeadline(time.Now().Add(3 * time.Second))
	return json.NewEncoder(c).Encode(msg)
}

func (h *host) session(ctx context.Context, req request, cmds <-chan remote.Command) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	valid := func() bool { p, ok := h.find(req.peer.IP); return ok && p.ID == req.peer.ID }
	if !valid() {
		return nil
	}
	if ctx.Err() != nil || !activeDesktop() || !h.lanReady() {
		put(req.conn, remote.Message{Type: "busy"})
		return nil
	}
	id := h.serial.Add(1)
	control := h.control
	msgs := incoming(ctx, req.reader)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	mediaLocal := h.local
	if h.lan.All {
		// 连接被系统转发到哪张网卡，媒体就绑定哪个本机地址。
		if addr, ok := req.conn.LocalAddr().(*net.TCPAddr); ok && addr.IP != nil && addr.IP.To4() != nil {
			mediaLocal = addr.IP.To4().String()
		}
	}
	showCursor := req.offer.ShowCursor == nil || *req.offer.ShowCursor
	m, err := openMediaWithCursor(mediaLocal, req.peer.IP, false, control, req.offer.Quality.Codec, showCursor)
	if err != nil {
		if errors.Is(err, errVideoCodec) {
			_ = put(req.conn, remote.Message{Type: "codec-unavailable"})
		}
		return err
	}
	outputs := hostOutputs{conn: req.conn, local: mediaLocal, peer: req.peer.IP, q: req.offer.Quality, control: control, showCursor: showCursor, links: make(map[uint32]*hostOutput)}
	mainScreen := uint32(0)
	if screens := localScreens(); len(screens) > 0 {
		outputs.main = screens[0].ID
		m.screen = outputs.main
		mainScreen = outputs.main
	}
	streaming := false
	audioOK := h.audio && remote.AudioHostSupported()
	wantAudio := audioOK && req.offer.Audio != nil && *req.offer.Audio
	audioOn := false
	var audioPump *hostAudioPump
	var audioTicker *time.Ticker
	var audioC <-chan time.Time
	stopAudio := func() {
		if audioTicker != nil {
			audioTicker.Stop()
			audioTicker = nil
			audioC = nil
		}
		if audioOn {
			m.stopAudio()
			audioOn = false
		}
		audioPump = nil
	}
	startAudio := func() {
		if audioOn || !wantAudio || !streaming || !audioOK {
			return
		}
		if err := m.startAudio(h.audioMute); err != nil {
			audioOK = false
			notify(remote.Event{State: "warning", Detail: "声音共享未开启：" + err.Error()})
			return
		}
		audioOn = true
		audioPump = newHostAudioPump()
		audioTicker = time.NewTicker(audioPollInterval)
		audioC = audioTicker.C
	}
	// 控制端可在 offer/prefs 中请求隐私屏与断开后锁屏；被控端只给有键鼠权限的会话。
	lockAfter := h.lockAfter || (control && req.offer.LockAfter)
	privacy := h.privacy || (control && req.offer.Privacy)
	var shield *privacyScreen
	var interrupted <-chan struct{}
	// 隐私屏是辅助能力：当前桌面不支持时不能把已经建立的远程会话踢掉。
	activatePrivacy := func() {
		p, e := startPrivacy()
		if e != nil {
			privacy = false
			notify(remote.Event{State: "warning", Detail: "隐私屏未开启，会话继续：" + e.Error()})
			return
		}
		shield = p
		interrupted = p.interrupted
	}
	defer func() {
		// 先停止声音采集并恢复被控端静音状态，再关闭主媒体连接。
		stopAudio()
		// 先关闭采集和输入，再请求系统锁屏，最后恢复本机显示。
		// 主采集必须先停止，才能安全移除它正在采集的虚拟桌面。
		m.close()
		outputs.close()
		// 不再用 activeDesktop() 拦截这里的锁屏请求；断开时桌面状态可能已经
		// 被采集线程改变，但 Windows/Linux 的锁屏实现会自行做最终状态校验。
		if streaming && lockAfter {
			if e := lockDesktop(); e != nil {
				notify(remote.Event{State: "warning", Detail: e.Error()})
			}
		}
		if shield != nil {
			shield.close()
		}
	}()
	answer, err := m.signal(req.offer.SDP)
	if err != nil {
		return err
	}
	if err = put(req.conn, remote.Message{
		Type: "answer", SDP: answer, Displays: outputs.list(), Control: control,
		ActiveScreen: mainScreen,
		Version:      releaseVersion, Platform: runtime.GOOS, Clipboard: control && h.clipboard,
		Privileged:       privilegedHost(),
		PrivacySupported: privacySupported(), LockAfterSupported: lockAfterSupported(),
		AudioSupported: audioOK, Audio: &wantAudio,
		Wake: remote.LocalWakeAdapters(),
	}); err != nil {
		return err
	}
	notify(remote.Event{State: "sharing", Peer: req.peer, Request: id, Control: control})
	tick := time.NewTicker(80 * time.Millisecond)
	defer tick.Stop()
	start := time.Now()
	var sending <-chan remote.Message
	var receive remote.ClipReceiver
	defer receive.Reset()
	localClip := make(chan remote.Command, 1)
	var reading, writing, textOnly bool
	var discard bool
	replyClip := func(ok bool) error {
		kind := "clip-failed"
		if ok {
			kind = "clip-ok"
		}
		return put(req.conn, remote.Message{Type: kind})
	}
	onClipboard := func(cmd remote.Command) error {
		if cmd.Request == id && streaming && control && h.clipboard && activeDesktop() {
			switch {
			case reading && cmd.Op == "clip-read":
				reading = false
				if textOnly && cmd.Clip != nil && len(cmd.Clip.Files) > 0 {
					cmd.Clip = nil
				}
				sending = remote.ClipMessages(ctx, cmd.Clip)
			case writing && cmd.Op == "clip-write":
				writing = false
				return replyClip(cmd.Clipboard)
			}
		}
		return nil
	}
	// Linux pumps its own Wayland event queue. Windows has a capture thread.
	var pump <-chan time.Time
	req.conn.SetReadDeadline(start.Add(12 * time.Second))
	change := time.Time{}
	switchMain := func(id uint32) error {
		if id == 0 || id == mainScreen {
			return nil
		}
		old := mainScreen
		m.screen = id
		if err := m.stream(req.offer.Quality); err != nil {
			m.screen = old
			_ = m.stream(req.offer.Quality)
			return err
		}
		mainScreen = id
		return nil
	}
	screenError := func(reason string) error {
		return put(req.conn, remote.Message{Type: "screen-error", Reason: reason, Displays: outputs.list(), ActiveScreen: mainScreen})
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-interrupted:
			return errors.New("已在本机结束隐私共享")
		case part, ok := <-sending:
			if !ok {
				sending = nil
				continue
			}
			if err := put(req.conn, part); err != nil {
				return err
			}
			if part.Block.Kind == "done" || part.Block.Kind == "error" {
				sending = nil
			}
		case cmd := <-localClip:
			if e := onClipboard(cmd); e != nil {
				return e
			}
		case cmd := <-cmds:
			if e := onClipboard(cmd); e != nil {
				return e
			}
			if cmd.Op == "peers" {
				h.refresh(cmd.Peers)
				if !valid() {
					return nil
				}
			}
			if cmd.Op == "stop" && cmd.Request == id {
				return nil
			}
		case msg, ok := <-msgs:
			if !ok {
				return nil
			}
			req.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
			if msg.Type == "prefs" && audioOK && msg.Audio != nil {
				if *msg.Audio != wantAudio {
					wantAudio = *msg.Audio
					if wantAudio {
						startAudio()
					} else {
						stopAudio()
					}
				}
			}
			switch msg.Type {
			case "ping":
				if put(req.conn, remote.Message{Type: "pong"}) != nil {
					return nil
				}
			case "sas":
				if !streaming || !control || !privilegedHost() {
					err = put(req.conn, remote.Message{Type: "sas-failed"})
				} else if e := sendHostSAS(); e != nil {
					err = put(req.conn, remote.Message{Type: "sas-failed"})
				} else {
					err = put(req.conn, remote.Message{Type: "sas-ok"})
				}
				if err != nil {
					return err
				}
			case "clip-get", "clip":
				if !streaming || !control || !h.clipboard || !valid() || !activeDesktop() || reading || writing {
					return errors.New("剪贴板请求未获授权")
				}
				if msg.Type == "clip-get" {
					if sending != nil {
						return errors.New("剪贴板传输中")
					}
					reading, textOnly = true, msg.TextOnly
					requestClipboard(ctx, remote.Event{State: "clip-read", Request: id}, localClip)
					continue
				}
				block := msg.Block
				if block == nil {
					return errors.New("剪贴板传输无效")
				}
				if !discard {
					clip, e := receive.Push(block)
					if e != nil {
						discard = true
					} else if clip != nil {
						writing = true
						requestClipboard(ctx, remote.Event{State: "clip-write", Request: id, Clip: clip}, localClip)
					}
				}
				if discard && (block.Kind == "done" || block.Kind == "error") {
					discard = false
					if e := replyClip(false); e != nil {
						return e
					}
				}
			case "screen-offer", "screen-close", "screens", "screen-switch", "virtual-add", "virtual-resize", "virtual-remove":
				if !streaming || !valid() || !activeDesktop() || !h.lanReady() {
					return errors.New("已停止共享屏幕")
				}
				switch msg.Type {
				case "screens":
					err = put(req.conn, remote.Message{Type: "screens", Displays: outputs.list(), ActiveScreen: mainScreen})
				case "screen-offer":
					err = outputs.open(msg)
				case "screen-close":
					if outputs.links[msg.StreamID] != nil {
						err = outputs.drop(msg.StreamID, "")
					}
				case "screen-switch":
					list := outputs.list()
					if !list.Valid() || !hasScreen(list.Screens, msg.ScreenID) {
						err = screenError("所选虚拟桌面不可用")
						break
					}
					if switchErr := switchMain(msg.ScreenID); switchErr != nil {
						err = screenError("无法切换到所选虚拟桌面：" + switchErr.Error())
						break
					}
					err = put(req.conn, remote.Message{Type: "screen-switched", ScreenID: msg.ScreenID, ActiveScreen: mainScreen, Displays: outputs.list()})
				case "virtual-add":
					if !control {
						err = screenError("需要键鼠控制权限才能新增虚拟桌面")
						break
					}
					screen, e := outputs.addVirtual(msg.Width, msg.Height, true)
					if e != nil {
						err = screenError(e.Error())
						break
					}
					err = put(req.conn, remote.Message{Type: "virtual-added", ScreenID: screen.ID, Width: screen.Width, Height: screen.Height, ActiveScreen: mainScreen, Displays: outputs.list()})
				case "virtual-resize":
					if !control {
						err = screenError("需要键鼠控制权限才能调整虚拟桌面")
						break
					}
					if outputs.virtualByID(msg.ScreenID) == nil {
						err = screenError("虚拟桌面不存在")
						break
					}
					screen, e := outputs.resizeVirtual(msg.ScreenID, msg.Width, msg.Height)
					if e != nil {
						err = screenError(e.Error())
						break
					}
					if mainScreen == msg.ScreenID {
						if e := m.stream(req.offer.Quality); e != nil {
							_ = switchMain(outputs.main)
							err = screenError("无法应用虚拟桌面分辨率")
							break
						}
					}
					err = put(req.conn, remote.Message{Type: "virtual-updated", ScreenID: screen.ID, Width: screen.Width, Height: screen.Height, ActiveScreen: mainScreen, Displays: outputs.list()})
				case "virtual-remove":
					if !control {
						err = screenError("需要键鼠控制权限才能移除虚拟桌面")
						break
					}
					if outputs.virtualByID(msg.ScreenID) == nil {
						err = screenError("虚拟桌面不存在")
						break
					}
					if mainScreen == msg.ScreenID {
						if switchMain(outputs.main) != nil {
							err = screenError("无法切回主屏幕")
							break
						}
					}
					if e := outputs.removeVirtual(msg.ScreenID); e != nil {
						err = screenError(e.Error())
						break
					}
					err = put(req.conn, remote.Message{Type: "virtual-removed", ScreenID: msg.ScreenID, ActiveScreen: mainScreen, Displays: outputs.list()})
				}
				if err != nil {
					return err
				}
			case "prefs":
				// 声音开关已在上方处理；隐私屏和锁屏仍只对有键鼠权限的会话开放。
				if !control {
					continue
				}
				lockAfter = h.lockAfter || msg.LockAfter
				wantPrivacy := h.privacy || msg.Privacy
				if wantPrivacy != privacy {
					if wantPrivacy {
						privacy = true
						if streaming && shield == nil {
							activatePrivacy()
						}
					} else {
						privacy = false
						if shield != nil {
							shield.close()
							shield = nil
							interrupted = nil
						}
					}
				}
			case "quality":
				if !msg.Quality.Valid() || msg.Quality.Codec != req.offer.Quality.Codec || time.Since(change) < 500*time.Millisecond {
					return errors.New("无效的画质请求")
				}
				change = time.Now()
				req.offer.Quality = msg.Quality
				if err = outputs.quality(msg.Quality); err != nil {
					return err
				}
				if streaming {
					if err = m.stream(msg.Quality); err != nil {
						return err
					}
				}
			default:
				return nil
			}
		case <-audioC:
			if audioPump != nil {
				if e := audioPump.pump(m); e != nil {
					stopAudio()
					audioOK = false
					notify(remote.Event{State: "warning", Detail: "声音共享已停止：" + e.Error()})
				}
			}
		case <-pump:
			if err := outputs.pump(); err != nil {
				return err
			}
			if err := m.pump(); err != nil {
				if errors.Is(err, errVideoCodec) {
					_ = put(req.conn, remote.Message{Type: "codec-error"})
				}
				return err
			}
		case <-tick.C:
			st := m.stats()
			if !activeDesktop() || st.failed {
				return errors.New("桌面不可用，已停止共享")
			}
			if err := outputs.tick(); err != nil {
				return err
			}
			if !streaming {
				if time.Since(start) > 10*time.Second {
					return errors.New("媒体连接超时")
				}
				if st.ready {
					if privacy {
						activatePrivacy()
					}
					if err = m.stream(req.offer.Quality); err != nil {
						return err
					}
					streaming = true
					startAudio()
					if d := m.interval(); d > 0 {
						frames := time.NewTicker(d)
						defer frames.Stop()
						pump = frames.C
					}
				}
			}
		}
	}
}
