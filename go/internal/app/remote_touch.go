package app

import (
	"encoding/binary"
	"math"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

type touchState struct {
	pressed, drag      bool
	hasPoint           bool
	startX, startY     uint16
	lastX, lastY       uint16
	baseX, baseY       uint16
	sampleX, sampleY   uint16
	cursorX, cursorY   float32
	sampleFX, sampleFY float32
	sx, sy, pinchY     float32
	at, lastPinch      time.Time
	seq                uint32
}

// videoRectSize 返回 Contain 布局下视频画面的实际显示宽高（DIP）。
// 相对鼠标、绝对触摸和本地指针回显都必须使用这套尺寸，才能让手指位移与
// 画面上的指针位移保持 1:1，而不会被黑边或整块 surface 的宽高拉偏。
func videoRectSize(w, h float32, fw, fh int) (float32, float32) {
	if w <= 0 || h <= 0 || fw <= 0 || fh <= 0 {
		return max(0, w), max(0, h)
	}
	k := min(w/float32(fw), h/float32(fh))
	return float32(fw) * k, float32(fh) * k
}

func touchPoint(box ui.Rect, w, h int, x, y float32) (uint16, uint16, bool) {
	if w <= 0 || h <= 0 || box.W <= 0 || box.H <= 0 {
		return 0, 0, false
	}
	vw, vh := videoRectSize(box.W, box.H, w, h)
	nx, ny := (x-(box.W-vw)/2)/vw, (y-(box.H-vh)/2)/vh
	coord := func(q float32) uint16 { return uint16(math.Round(float64(max(0, min(1, q))) * 65535)) }
	return coord(nx), coord(ny), nx >= 0 && nx <= 1 && ny >= 0 && ny <= 1
}

// enqueueLatestMotion implements CrossDesk's absolute-pointer coalescing at
// the UI boundary. A full queue must not preserve stale endpoints: the newest
// endpoint already contains the complete absolute position. Non-motion packets
// are retained if a compatibility caller placed one in the ordinary queue.
func enqueueLatestMotion(ch chan []byte, b []byte) {
	if ch == nil {
		return
	}
	select {
	case ch <- b:
		return
	default:
	}
	pending := make([][]byte, 0, cap(ch))
	for {
		select {
		case old := <-ch:
			if len(old) > 0 && old[0] == 1 {
				continue
			}
			pending = append(pending, old)
		default:
			for _, old := range pending {
				select {
				case ch <- old:
				default:
					return
				}
			}
			select {
			case ch <- b:
			default:
			}
			return
		}
	}
}

func (v *phoneViewer) input(b []byte) {
	if len(b) == 0 || v.session == nil || !v.viewing.Peek() || !v.control.Peek() {
		return
	}
	// Absolute pointer motion is lossy by design: retain only the newest
	// endpoint instead of allowing stale UI samples to add queueing latency.
	if b[0] == 1 {
		enqueueLatestMotion(v.session.Input, b)
		return
	}
	// Button/key/release packets get a separate queue so a burst of pointer
	// motion cannot make the next click cancel the whole remote session.
	if v.session.Urgent != nil {
		select {
		case v.session.Urgent <- b:
			return
		default:
			// Fall back to the ordinary queue. If it is also full, dropping the
			// input is safer than tearing down an otherwise healthy video session.
		}
	}
	select {
	case v.session.Input <- b:
	default:
		// Mouse moves are best-effort and may be dropped under backpressure.
		// Never cancel the remote session from a UI input overflow.
	}
}

func (v *phoneViewer) mouse(op, button byte, x, y uint16) {
	v.touch.seq++
	buf := make([]byte, 11)
	if op == 1 {
		buf = buf[:10]
	} else {
		buf[2] = button
	}
	buf[0] = op
	b := buf[len(buf)-8:]
	binary.LittleEndian.PutUint16(b, x)
	binary.LittleEndian.PutUint16(b[2:], y)
	binary.LittleEndian.PutUint32(b[4:], v.touch.seq)
	v.input(buf)
}

func (v *phoneViewer) mouseRelative(dx, dy int32) {
	if dx == 0 && dy == 0 {
		return
	}
	v.touch.seq++
	buf := make([]byte, 10)
	buf[0] = 9
	binary.LittleEndian.PutUint32(buf[2:], uint32(dx))
	binary.LittleEndian.PutUint32(buf[6:], uint32(dy))
	v.input(buf)
}

// mouseNoMove 发送不移动远端指针的按键事件（mods 最高位标记）。
func (v *phoneViewer) mouseNoMove(op, button byte) {
	v.touch.seq++
	buf := make([]byte, 11)
	buf[0] = op
	buf[1] = 0x80
	buf[2] = button
	binary.LittleEndian.PutUint32(buf[7:], v.touch.seq)
	v.input(buf)
}

func (v *phoneViewer) pointerPosition() (uint16, uint16) {
	if v.touch.hasPoint {
		return v.touch.lastX, v.touch.lastY
	}
	return 32768, 32768
}

// simulatedClick sends a click at the last touched position. It lets the
// mobile controller keep the pointer location while using the large on-screen
// left and right mouse buttons shown beside the remote desktop.
func (v *phoneViewer) simulatedClick(button byte) {
	if !v.control.Peek() {
		return
	}
	// 本地光标是用户看到的权威位置；虚拟键点击时先绝对定位到该位置，
	// 再按下/抬起，保证被控端点击点与画面上的指针完全一致（同 TailRemote）。
	x, y := v.pointerPosition()
	v.mouse(2, button, x, y)
	v.mouse(3, button, x, y)
}

func (v *phoneViewer) sendScrollPacket(delta float32) {
	if !v.control.Peek() {
		return
	}
	// 滚轮包携带本地光标坐标，被控端先对齐光标再滚动，避免首次使用
	// 滚轮时作用在宿主真实指针的旧位置。
	x, y := v.pointerPosition()
	b := make([]byte, 15)
	b[0], b[2] = 4, 2
	binary.LittleEndian.PutUint16(b[3:], x)
	binary.LittleEndian.PutUint16(b[5:], y)
	binary.LittleEndian.PutUint32(b[11:], math.Float32bits(delta))
	v.input(b)
}

func (v *phoneViewer) simulatedScroll(delta float32) {
	if !v.control.Peek() {
		return
	}
	v.nudgeWheel(delta)
	v.sendScrollPacket(delta)
}

func phoneKeyPacket(code string, down bool) []byte {
	op := byte(6)
	if down {
		op = 5
	}
	return append([]byte{op, 0, 0, byte(len(code))}, code...)
}

// keyShortcut presses the chord as a single remote keyboard gesture. The
// release order is reversed so modifiers stay held until the final key-up.
func (v *phoneViewer) keyShortcut(keys ...string) {
	if !v.control.Peek() {
		return
	}
	for _, key := range keys {
		v.input(phoneKeyPacket(key, true))
	}
	for i := len(keys) - 1; i >= 0; i-- {
		v.input(phoneKeyPacket(keys[i], false))
	}
}

// On Android the first finger is a captured pointer. A second finger cancels
// that press and moves the pinch centroid. OnTouch is desktop-only in MyGO.
func (v *phoneViewer) bindSurface(el ui.Element) {
	el.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerUp && !ev.Canceled && v.touch.pressed {
			v.handlePointer(ui.PointerEvent{X: ev.X, Y: ev.Y, Kind: ui.PointerRelease, Button: ev.Button}, el.Bounds(), time.Now())
		}
	}).OnPointer(func(ev ui.PointerEvent) { v.handlePointer(ev, el.Bounds(), time.Now()) }).
		OnPinch(func(ev ui.Pinch) { v.handlePinch(ev, el.Bounds(), time.Now()) })
}

// showCursorEcho 更新本地指针位置。宿主不再把系统指针嵌入视频，
// 这个指针就是用户在远控画面上看到的唯一光标，本地移动零延迟显示，
// 再由绝对定位包同步被控端真实光标（与 TailRemote 的 touchCursor 一致）。
func (v *phoneViewer) showCursorEcho(x, y uint16) {
	v.cursorEcho.Set(phoneCursorEcho{X: float32(x) / 65535, Y: float32(y) / 65535, Visible: true})
}

func (v *phoneViewer) handlePointer(ev ui.PointerEvent, box ui.Rect, now time.Time) {
	if !v.control.Peek() {
		return
	}
	t := &v.touch
	pointerMode := v.mouseTab.Peek() != "touch"
	var x, y uint16
	var inside bool
	if pointerMode {
		// 相对模式下整块 surface（含黑边）都是触摸板区域；坐标增量用视频
		// 画面实际尺寸换算，黑边里滑动也能按 1:1 视觉速度推动指针。
		inside = box.W > 0 && box.H > 0 && v.control.Peek()
	} else {
		x, y, inside = touchPoint(box, v.front.Width, v.front.Height, ev.X, ev.Y)
	}
	switch ev.Kind {
	case ui.PointerPress:
		if inside {
			state := touchState{pressed: true, startX: x, startY: y, sx: ev.X, sy: ev.Y, at: now, seq: t.seq, sampleFX: ev.X, sampleFY: ev.Y}
			if pointerMode {
				ppx, ppy := v.pointerPosition()
				state.hasPoint, state.lastX, state.lastY = t.hasPoint, ppx, ppy
				state.baseX, state.baseY = ppx, ppy
				state.cursorX, state.cursorY = float32(ppx), float32(ppy)
				if !state.hasPoint {
					state.lastX, state.lastY = 32768, 32768
					state.cursorX, state.cursorY = 32768, 32768
				}
			} else {
				state.hasPoint, state.lastX, state.lastY = true, x, y
			}
			*t = state
			if pointerMode {
				// 指针模式首次触摸时远端指针位置未知，等实际拖动后再显示
				// 本地回显，避免单击时在画面中央闪出一个多余指针。
				if t.hasPoint {
					v.showCursorEcho(t.lastX, t.lastY)
				}
			} else {
				v.showCursorEcho(x, y)
			}
		}
	case ui.PointerMove:
		if !t.pressed {
			return
		}
		if pointerMode {
			if !t.drag && math.Hypot(float64(ev.X-t.sx), float64(ev.Y-t.sy)) < 2 {
				return
			}
			// 在客户端累积绝对指针位置，再发送绝对定位事件（op 1）。
			// 与 CrossDesk 的做法一致：避免 Windows 宿主对相对 SendInput
			// 应用系统“提高指针精确度”加速曲线，也不会因增量丢失而漂移。
			t.drag = true
			vw, vh := videoRectSize(box.W, box.H, v.front.Width, v.front.Height)
			if vw <= 0 || vh <= 0 {
				return
			}
			t.cursorX = clampFloat(t.cursorX+(ev.X-t.sampleFX)/vw*65535, 0, 65535)
			t.cursorY = clampFloat(t.cursorY+(ev.Y-t.sampleFY)/vh*65535, 0, 65535)
			t.sampleFX, t.sampleFY = ev.X, ev.Y
			t.lastX = uint16(math.Round(float64(t.cursorX)))
			t.lastY = uint16(math.Round(float64(t.cursorY)))
			t.hasPoint = true
			v.showCursorEcho(t.lastX, t.lastY)
			v.mouse(1, 0, t.lastX, t.lastY)
			return
		}
		t.lastX, t.lastY, t.hasPoint = x, y, true
		v.showCursorEcho(x, y)
		if !t.drag && math.Hypot(float64(ev.X-t.sx), float64(ev.Y-t.sy)) >= 3 {
			t.drag = true
			v.mouse(2, 0, t.startX, t.startY)
		}
		if t.drag {
			v.mouse(1, 0, x, y)
		}
	case ui.PointerRelease, ui.PointerCancel:
		if !t.pressed {
			return
		}
		t.pressed = false
		if ev.Kind == ui.PointerCancel || (!pointerMode && !inside) {
			v.input([]byte{0})
			return
		}
		if pointerMode {
			if t.drag {
				vw, vh := videoRectSize(box.W, box.H, v.front.Width, v.front.Height)
				if vw > 0 && vh > 0 {
					t.cursorX = clampFloat(t.cursorX+(ev.X-t.sampleFX)/vw*65535, 0, 65535)
					t.cursorY = clampFloat(t.cursorY+(ev.Y-t.sampleFY)/vh*65535, 0, 65535)
					t.lastX = uint16(math.Round(float64(t.cursorX)))
					t.lastY = uint16(math.Round(float64(t.cursorY)))
					t.hasPoint = true
					v.showCursorEcho(t.lastX, t.lastY)
					v.mouse(1, 0, t.lastX, t.lastY)
				}
				return
			}
			var button byte
			if ev.Button == 1 || now.Sub(t.at) >= 500*time.Millisecond {
				button = 2
			}
			// 本地指针是权威位置：轻点也先绝对定位到本地光标再按下/抬起，
			// 避免会话开始时宿主真实光标尚未同步导致点击落到旧位置。
			x, y := v.pointerPosition()
			v.mouse(2, button, x, y)
			v.mouse(3, button, x, y)
			return
		}
		t.lastX, t.lastY, t.hasPoint = x, y, true
		if t.drag {
			v.mouse(3, 0, x, y)
			return
		}
		var button byte
		if ev.Button == 1 || now.Sub(t.at) >= 500*time.Millisecond {
			button = 2
		}
		v.mouse(2, button, t.startX, t.startY)
		v.mouse(3, button, t.startX, t.startY)
	}
}

func clampU16(value int) uint16 {
	if value < 0 {
		return 0
	}
	if value > 65535 {
		return 65535
	}
	return uint16(value)
}

func clampFloat(value, low, high float32) float32 {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

func (v *phoneViewer) handlePinch(ev ui.Pinch, box ui.Rect, now time.Time) {
	x, y, inside := touchPoint(box, v.front.Width, v.front.Height, ev.X, ev.Y)
	if !inside || !v.control.Peek() {
		return
	}
	t := &v.touch
	dy := ev.Y - t.pinchY
	fresh := now.Sub(t.lastPinch) > 180*time.Millisecond
	t.pinchY, t.lastPinch = ev.Y, now
	if fresh || dy == 0 {
		return
	}
	b := make([]byte, 15)
	b[0], b[2] = 4, 2
	binary.LittleEndian.PutUint16(b[3:], x)
	binary.LittleEndian.PutUint16(b[5:], y)
	binary.LittleEndian.PutUint32(b[11:], math.Float32bits(dy*3))
	v.nudgeWheel(dy)
	v.input(b)
}

func (v *phoneViewer) tapKey(code string) {
	for _, op := range []byte{5, 6} {
		v.input(append([]byte{op, 0, 0, byte(len(code))}, code...))
	}
}

func (v *phoneViewer) sendText() {
	text := v.text.Peek()
	if len(text) > 4096 {
		ui.Current().Toast("每次最多发送 4096 字节")
		return
	}
	for len(text) > 0 {
		n := min(len(text), 480)
		for n < len(text) && !utf8.RuneStart(text[n]) {
			n--
		}
		if n == 0 {
			return
		}
		b := make([]byte, 3, 3+n)
		b[0] = 7
		binary.LittleEndian.PutUint16(b[1:], uint16(n))
		v.input(append(b, text[:n]...))
		text = text[n:]
	}
	v.text.Set("")
}
