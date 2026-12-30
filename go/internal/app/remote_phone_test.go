package app

import (
	"bytes"
	"encoding/binary"
	"image"
	"math"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"hppet/internal/core"
	"hppet/internal/phone"
	"hppet/internal/remote"
	"hppet/modules/androidbridge"
)

func TestPhoneTouch(t *testing.T) {
	v := newPhoneViewer(remote.Peer{}, "", remote.LAN{})
	v.front = phone.Frame{Width: 1920, Height: 1080}
	events := make(chan []byte, 16)
	v.session = &phone.Session{Input: events}
	v.viewing.Set(true)
	box := ui.Rect{W: 360, H: 640}
	now := time.Now()
	finger := func(phase ui.PointerEventKind, x, y float32) {
		v.handlePointer(ui.PointerEvent{Kind: phase, X: x, Y: y}, box, now)
	}
	take := func(op byte) []byte {
		t.Helper()
		select {
		case b := <-events:
			if b[0] != op {
				t.Fatalf("expected op %d, got %v", op, b)
			}
			return b
		default:
			t.Fatal("missing event")
			return nil
		}
	}
	finger(ui.PointerPress, 180, 320)
	finger(ui.PointerRelease, 180, 320)
	if len(events) != 0 {
		t.Fatal("view only")
	}
	v.control.Set(true)
	// 屏幕触摸模式仍然忽略上下黑边；鼠标指针模式则把整块 surface
	// 当作可滑动区域，黑边中的滑动也要把指针移动到桌面边缘。
	v.mouseTab.Set("touch")
	finger(ui.PointerPress, 180, 40)
	finger(ui.PointerRelease, 180, 40)
	if len(events) != 0 {
		t.Fatal("屏幕触摸模式不应点击黑边")
	}
	v.mouseTab.Set("pointer")
	finger(ui.PointerPress, 180, 40)
	finger(ui.PointerMove, 180, 600)
	finger(ui.PointerRelease, 180, 600)
	take(1) // 首次移动：绝对定位已到屏幕边缘
	blackbarMove := take(1)
	if got := binary.LittleEndian.Uint16(blackbarMove[4:]); got < 60000 {
		t.Fatalf("鼠标指针模式黑边滑动未到达桌面边缘: %d", got)
	}
	v.touch = touchState{}
	for _, btn := range []byte{0, 2} {
		finger(ui.PointerPress, 180, 320)
		if btn == 2 {
			now = now.Add(time.Second)
		}
		finger(ui.PointerRelease, 180, 320)
		b := take(2)
		if b[1]&0x80 != 0 || b[2] != btn || take(3)[2] != btn {
			t.Fatal("tap or long press")
		}
		if binary.LittleEndian.Uint16(b[3:]) != 32768 || binary.LittleEndian.Uint16(b[5:]) != 32768 {
			t.Fatal("鼠标指针模式轻点应在本地光标位置触发")
		}
	}
	// 鼠标指针模式：在客户端累积位置后发送绝对定位（避免宿主相对加速），
	// 滑动不按下鼠标键；点击不移动指针。
	finger(ui.PointerPress, 180, 320)
	finger(ui.PointerMove, 200, 322)
	finger(ui.PointerRelease, 200, 322)
	move, final := take(1), take(1)
	if len(events) != 0 {
		t.Fatal("鼠标指针模式滑动不应触发按键")
	}
	if mx, my := binary.LittleEndian.Uint16(move[2:]), binary.LittleEndian.Uint16(move[4:]); mx <= 32768 || my <= 32768 {
		t.Fatal("鼠标指针模式滑动未移动指针", mx, my)
	}
	if binary.LittleEndian.Uint16(final[2:]) != binary.LittleEndian.Uint16(move[2:]) {
		t.Fatal("鼠标指针模式松手位置应与最后一次移动一致")
	}
	finger(ui.PointerPress, 180, 320)
	finger(ui.PointerRelease, 180, 320)
	down, up := take(2), take(3)
	if down[1]&0x80 != 0 || up[1]&0x80 != 0 {
		t.Fatal("鼠标指针模式轻点应使用当前本地光标绝对位置")
	}
	if binary.LittleEndian.Uint16(down[3:]) != binary.LittleEndian.Uint16(final[2:]) ||
		binary.LittleEndian.Uint16(down[5:]) != binary.LittleEndian.Uint16(final[4:]) {
		t.Fatal("鼠标指针模式轻点坐标应与本地光标一致")
	}

	// 屏幕触摸模式：点击直接在触摸位置触发，拖动保持左键按下。
	v.mouseTab.Set("touch")
	finger(ui.PointerPress, 90, 320)
	finger(ui.PointerRelease, 90, 320)
	down, up = take(2), take(3)
	if down[2] != 0 || up[2] != 0 || binary.LittleEndian.Uint16(down[3:]) != 16384 ||
		binary.LittleEndian.Uint16(down[5:]) != 32768 || binary.LittleEndian.Uint16(up[3:]) != 16384 {
		t.Fatal("屏幕触摸模式点击未在触摸位置触发")
	}
	finger(ui.PointerPress, 180, 320)
	finger(ui.PointerMove, 200, 322)
	finger(ui.PointerRelease, 200, 322)
	take(2)
	take(1)
	take(3)
	v.handlePinch(ui.Pinch{X: 180, Y: 320}, box, now)
	v.handlePinch(ui.Pinch{X: 180, Y: 330}, box, now.Add(20*time.Millisecond))
	if scroll := take(4); len(scroll) != 15 || math.Float32frombits(binary.LittleEndian.Uint32(scroll[11:])) <= 0 {
		t.Fatal("双指下拉应向下滚动", scroll)
	}
	v.simulatedClick(0)
	if take(2)[2] != 0 || take(3)[2] != 0 {
		t.Fatal("simulated left click")
	}
	v.simulatedClick(2)
	if take(2)[2] != 2 || take(3)[2] != 2 {
		t.Fatal("simulated right click")
	}
	v.simulatedScroll(-120)
	if b := take(4); len(b) != 15 || math.Float32frombits(binary.LittleEndian.Uint32(b[11:])) != -120 {
		t.Fatal("simulated wheel")
	}
	v.tapKey("Enter")
	if string(take(5)[4:]) != "Enter" || string(take(6)[4:]) != "Enter" {
		t.Fatal("enter")
	}
	want := strings.Repeat("手机🎵", 130)
	v.text.Set(want)
	v.sendText()
	got := ""
	for len(events) > 0 {
		b := take(7)
		if len(b) > 512 || int(binary.LittleEndian.Uint16(b[1:])) != len(b)-3 || !utf8.Valid(b[3:]) {
			t.Fatal("invalid UTF-8 message")
		}
		got += string(b[3:])
	}
	if got != want || v.text.Peek() != "" {
		t.Fatal("text not sent correctly")
	}
}

func TestPhoneMotionKeepsLatestEndpoint(t *testing.T) {
	moves := make(chan []byte, 2)
	moves <- []byte{1, 0, 1}
	moves <- []byte{1, 0, 2}
	latest := []byte{1, 0, 3}
	enqueueLatestMotion(moves, latest)
	if len(moves) != 1 || !bytes.Equal(<-moves, latest) {
		t.Fatal("移动队列未丢弃旧端点")
	}

	// A compatibility caller may have put a non-motion event in Input. Keep it
	// rather than replacing a click/key event while coalescing motion.
	mixed := make(chan []byte, 2)
	key := []byte{5, 0, 0, 3, 'T', 'a', 'b'}
	mixed <- key
	mixed <- []byte{1, 0, 1}
	enqueueLatestMotion(mixed, latest)
	if len(mixed) != 2 || !bytes.Equal(<-mixed, key) || !bytes.Equal(<-mixed, latest) {
		t.Fatal("移动合并破坏了兼容队列中的控制事件")
	}
}

func TestPhoneInputBackpressureDoesNotCancelSession(t *testing.T) {
	v := newPhoneViewer(remote.Peer{}, "", remote.LAN{})
	v.viewing.Set(true)
	v.control.Set(true)
	cancelled := false
	v.cancel = func() { cancelled = true }
	v.session = &phone.Session{Input: make(chan []byte, 1), Urgent: make(chan []byte, 1)}
	v.session.Input <- []byte{1, 0, 0, 0, 0, 0, 0, 0, 0, 0}

	// A queued motion packet must not make the following click cancel the
	// session, even when the ordinary motion queue is already full.
	v.input([]byte{2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	if cancelled {
		t.Fatal("输入队列背压不应取消远程会话")
	}
	select {
	case packet := <-v.session.Urgent:
		if packet[0] != 2 {
			t.Fatalf("紧急输入包类型错误: %v", packet)
		}
	default:
		t.Fatal("点击包未进入紧急输入队列")
	}

	// Even if the urgent queue is full, release events are dropped safely
	// rather than tearing down the video connection.
	v.session.Urgent <- []byte{2}
	v.input([]byte{0})
	if cancelled {
		t.Fatal("释放事件背压不应取消远程会话")
	}
}

// 宽屏（模拟器/平板）带状态栏安全区时，连接面板应在可见区域居中，
// 左上返回按钮应贴屏幕左侧而不是跟着居中卡片缩进。
func TestPhoneConnectionPageWideInsets(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "10.144.0.99", Name: "archlinux"}, "10.144.0.4", remote.LAN{})
	a.remote.phone.Set(v)
	tt.SetInsets(24, 0, 0, 0)
	tt.Resize(640, 1387)
	tt.Frame()
	card, ok := tt.Find("连接面板")
	if !ok {
		t.Fatal("找不到连接面板")
	}
	if math.Abs(float64(card.Center().X-320)) > 1 {
		t.Fatalf("宽屏连接面板未水平居中: %+v", card)
	}
	wantY := float32(24 + (1387-24)/2.0)
	if math.Abs(float64(card.Center().Y-wantY)) > 1 {
		t.Fatalf("带安全区的连接面板未在可见区域垂直居中: center=%.1f want=%.1f card=%+v", card.Center().Y, wantY, card)
	}
	back, ok := tt.Find("返回")
	if !ok || back.X > 4 {
		t.Fatalf("左上返回按钮未贴边: %+v ok=%v", back, ok)
	}
	title, ok := tt.Find("远程控制")
	if !ok || title.X > 70 {
		t.Fatalf("标题未跟随返回按钮靠左: %+v ok=%v", title, ok)
	}
	saveShot(t, tt, "remote-phone-login-wide")
}

// 安卓操作栏顶部按 退出/旋转/全屏 排列，“虚拟桌面”面板支持新增桌面、
// 单个桌面设置分辨率和移除。
func TestPhoneVirtualDesktopPanel(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	a.remote.phone.Set(v)
	v.session = &phone.Session{Quality: a.remote.quality.Peek(), Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4), DisplayRequests: make(chan remote.Message, 8)}
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	v.actionOpen.Set(true)
	modes := []remote.ScreenMode{{1600, 900}, {1920, 1080}, {2560, 1440}}
	primary := &remote.DisplayList{CanExtend: true, Modes: modes, Screens: []remote.Screen{
		{ID: 2, Name: "显示器 2", Width: 1920, Height: 1200, Primary: true},
	}}
	v.displays.Set(primary)
	v.activeScreen.Set(2)
	tt.Resize(360, 740)
	tt.Frame()
	exit, hasExit := tt.Find("退出")
	rotate, hasRotate := tt.Find("旋转")
	full, hasFull := tt.Find("全屏")
	if !hasExit || !hasRotate || !hasFull || !(exit.X < rotate.X && rotate.X < full.X) {
		t.Fatalf("顶部按钮未按 退出/旋转/全屏 排列: exit=%+v rotate=%+v full=%+v", exit, rotate, full)
	}
	if err := tt.Click("桌面"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !v.desktopOpen.Peek() || !tt.HasText("主屏 · 显示器 2") || !tt.HasText("1920 × 1200") {
		t.Fatalf("虚拟桌面面板缺少主屏信息: %+v %v", v.desktopOpen.Peek(), tt.Texts())
	}
	select {
	case msg := <-v.session.DisplayRequests:
		if msg.Type != "screens" {
			t.Fatalf("打开面板应刷新屏幕列表: %+v", msg)
		}
	default:
		t.Fatal("打开面板没有请求屏幕列表")
	}
	saveShot(t, tt, "remote-phone-virtual-desktop")
	if err := tt.Click("新增虚拟桌面"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("2560 × 1440"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	select {
	case msg := <-v.session.DisplayRequests:
		if msg.Type != "virtual-add" || msg.Width != 2560 || msg.Height != 1440 {
			t.Fatalf("新增桌面请求错误: %+v", msg)
		}
	default:
		t.Fatal("没有发出新增虚拟桌面请求")
	}
	if !v.desktopBusy.Peek() {
		t.Fatal("新增虚拟桌面时应处于处理中")
	}
	withVirtual := &remote.DisplayList{CanExtend: true, Modes: modes, Screens: []remote.Screen{
		{ID: 2, Name: "显示器 2", Width: 1920, Height: 1200, Primary: true},
		{ID: 9, Name: "虚拟桌面 1", Width: 2560, Height: 1440, Virtual: true, Managed: true, CanRemove: true},
	}}
	a.applyPhoneDisplays(v, "virtual-added", remote.Message{Type: "virtual-added", ScreenID: 9, ActiveScreen: 2, Displays: withVirtual})
	tt.Frame()
	select {
	case msg := <-v.session.DisplayRequests:
		if msg.Type != "screen-switch" || msg.ScreenID != 9 {
			t.Fatalf("新增后应自动切换到新桌面: %+v", msg)
		}
	default:
		t.Fatal("新增后没有切换桌面请求")
	}
	a.applyPhoneDisplays(v, "screen-switched", remote.Message{Type: "screen-switched", ScreenID: 9, ActiveScreen: 9, Displays: withVirtual})
	tt.Frame()
	if v.activeScreen.Peek() != 9 || v.desktopBusy.Peek() || !tt.HasText("虚拟桌面 1") || !tt.HasText("2560 × 1440") {
		t.Fatalf("切换到虚拟桌面失败: active=%d busy=%v texts=%v", v.activeScreen.Peek(), v.desktopBusy.Peek(), tt.Texts())
	}
	if err := tt.Click("分辨率 虚拟桌面 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("桌面分辨率") || !tt.HasText("自适应") {
		t.Fatal("未打开桌面分辨率选择或缺少自适应选项", tt.Texts())
	}
	if err := tt.Click("1600 × 900"); err != nil {
		t.Fatal(err)
	}
	select {
	case msg := <-v.session.DisplayRequests:
		if msg.Type != "virtual-resize" || msg.ScreenID != 9 || msg.Width != 1600 || msg.Height != 900 {
			t.Fatalf("分辨率调整请求错误: %+v", msg)
		}
	default:
		t.Fatal("没有发出分辨率调整请求")
	}
	resized := &remote.DisplayList{CanExtend: true, Modes: modes, Screens: []remote.Screen{
		{ID: 2, Name: "显示器 2", Width: 1920, Height: 1200, Primary: true},
		{ID: 9, Name: "虚拟桌面 1", Width: 1600, Height: 900, Virtual: true, Managed: true, CanRemove: true},
	}}
	a.applyPhoneDisplays(v, "virtual-updated", remote.Message{Type: "virtual-updated", ScreenID: 9, Width: 1600, Height: 900, ActiveScreen: 9, Displays: resized})
	tt.Frame()
	if !tt.HasText("1600 × 900") {
		t.Fatal("分辨率更新后未显示", tt.Texts())
	}
	if err := tt.Click("移除 虚拟桌面 1"); err != nil {
		t.Fatal(err)
	}
	select {
	case msg := <-v.session.DisplayRequests:
		if msg.Type != "virtual-remove" || msg.ScreenID != 9 {
			t.Fatalf("移除桌面请求错误: %+v", msg)
		}
	default:
		t.Fatal("没有发出移除虚拟桌面请求")
	}
	a.applyPhoneDisplays(v, "virtual-removed", remote.Message{Type: "virtual-removed", ScreenID: 9, ActiveScreen: 2, Displays: primary})
	tt.Frame()
	if v.activeScreen.Peek() != 2 || tt.HasText("虚拟桌面 1") {
		t.Fatalf("移除桌面后状态错误: active=%d texts=%v", v.activeScreen.Peek(), tt.Texts())
	}
}

// 自适应分辨率应按控制端屏幕选择最接近的宿主支持模式。
func TestPhoneAdaptiveDesktopMode(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	a.remote.phone.Set(v)
	v.session = &phone.Session{Quality: a.remote.quality.Peek(), DisplayRequests: make(chan remote.Message, 4)}
	v.viewing.Set(true)
	v.control.Set(true)
	v.desktopOpen.Set(true)
	v.activeScreen.Set(2)
	modes := remote.DefaultVirtualModes()
	v.displays.Set(&remote.DisplayList{CanExtend: true, Modes: modes, Screens: []remote.Screen{
		{ID: 2, Name: "主屏", Width: 1920, Height: 1200, Primary: true},
		{ID: 9, Name: "虚拟桌面 1", Width: 1920, Height: 1080, Virtual: true, Managed: true, CanRemove: true},
	}})
	tt.Resize(360, 740)
	tt.Frame()
	if err := tt.Click("分辨率 虚拟桌面 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("自适应") {
		t.Fatal("分辨率选择缺少自适应", tt.Texts())
	}
	if err := tt.Click("自适应"); err != nil {
		t.Fatal(err)
	}
	select {
	case msg := <-v.session.DisplayRequests:
		want := remote.AdaptiveScreenMode(modes, 360, 740)
		if msg.Type != "virtual-resize" || msg.ScreenID != 9 || msg.Width != want.Width || msg.Height != want.Height {
			t.Fatalf("自适应请求错误: %+v want %+v", msg, want)
		}
	default:
		t.Fatal("自适应没有发出请求")
	}
}

func TestPhoneViewerPage(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	tt.Frame()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	a.remote.phone.Set(v)
	tt.Frame()
	if !tt.HasText("连接") || !tt.HasText("远程控制") || !tt.HasExactText("返回") ||
		!tt.HasText("连接到被控设备") || !tt.HasText("远程连接") || tt.HasExactText("关闭连接窗口") {
		t.Fatal(tt.Texts())
	}
	back, hasBack := tt.Find("返回")
	title, hasTitle := tt.Find("远程控制")
	if !hasBack || !hasTitle || back.X+back.W > title.X {
		t.Fatal("安卓连接页缺少左上角返回按钮", title, hasTitle, back, hasBack, tt.Texts())
	}
	tt.Resize(360, 740)
	tt.Frame()
	if button, ok := tt.Find("连接"); !ok || math.Abs(float64(button.Center().X-180)) > 1 {
		t.Fatalf("手机连接按钮未居中 %v %v", button, ok)
	}
	card, hasCard := tt.Find("连接面板")
	if !hasCard || math.Abs(float64(card.Center().Y-370)) > 1 {
		t.Fatalf("连接面板未上下居中 %v %v", card, hasCard)
	}
	// 左上角返回箭头左缘应与卡片左缘（内容左边距）对齐。
	img := tt.Image()
	arrowX := -1
	for y := 0; y < 70; y++ {
		for x := 0; x < 80; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			if ((r*299+g*587+b*114)/1000)>>8 < 100 {
				if arrowX < 0 || x < arrowX {
					arrowX = x
				}
				break
			}
		}
	}
	if arrowX < 0 || math.Abs(float64(float32(arrowX)-card.X)) > 2 {
		t.Fatalf("返回按钮未与内容左对齐: arrowX=%d card=%+v", arrowX, card)
	}
	if !tt.HasExactText("连接成功后会记住密码，密码错误时自动清除") {
		t.Fatal(tt.Texts())
	}
	saveShot(t, tt, "remote-phone-login")
	if err := tt.Click("显示密码"); err != nil || !v.revealPassword.Peek() || !tt.HasExactText("隐藏密码") {
		t.Fatal("密码显示切换失败", err, tt.Texts())
	}
	if err := tt.Click("隐藏密码"); err != nil || v.revealPassword.Peek() {
		t.Fatal("密码隐藏切换失败", err, tt.Texts())
	}
	tt.Resize(1120, 780)
	tt.Frame()
	v.password.Set("Abcd5")
	if err := tt.Click("连接"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("访问密码至少需要 6 个字符") || v.busy.Peek() {
		t.Fatal("未在发起连接前提示密码长度", tt.Texts())
	}
	if tt.HasText("视频编码") || tt.HasText("AV1") {
		t.Fatal("登录前不应显示画质选项")
	}
	key := "lan|" + v.peer.IP
	a.remote.deviceKey = key
	v.session = &phone.Session{Quality: a.remote.quality.Peek(), Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4), DisplayRequests: make(chan remote.Message, 8)}
	a.setDevicePrefs(key, remote.Quality{}, "linux")
	v.viewing.Set(true)
	tt.Resize(360, 740)
	tt.Frame()
	if tt.HasText("远程控制") || tt.HasText("仅观看") || tt.HasText("断开") || tt.HasText("键盘") {
		t.Fatal("permission", tt.Texts())
	}
	if err := tt.Click("操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, label := range []string{"显示", "H.265", "720p", "120"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	saveShot(t, tt, "remote-phone-quality")
	if saved := a.qualityFor(key); saved.Codec != remote.H265 || saved.Height != 720 || saved.FPS != 120 || len(v.session.Change) != 1 || <-v.session.Change != saved || a.remote.quality.Peek() == saved {
		t.Fatal("会话画质应按设备保存并发送到当前会话", saved)
	}
	tt.Resize(1120, 780)
	tt.Frame()
	tt.ClickAt(ui.Point{X: 10, Y: 10})
	v.qualityOpen.Set(false)
	v.actionOpen.Set(false)
	tt.Frame()
	v.control.Set(true)
	v.lockAfterSupported.Set(true)
	v.privacySupported.Set(true)
	v.clipAllowed = true
	v.report.Set(remote.VideoStats{Width: 1920, Height: 1080, Codec: remote.H265, Decoder: "MediaCodec", RTT: 8, FPS: 30, Mbps: 8.6, Loss: .12})
	tt.Frame()
	for _, label := range []string{"操作", "键盘", "返回桌面", "显示所有窗口", "左键", "向上滚动", "向下滚动", "右键", "路径未知", "8 ms", "30 FPS", "8.6 Mbps", "0.12%", "1920 × 1080", "H.265", "MediaCodec"} {
		if !tt.HasText(label) {
			t.Fatal("手机控制浮层缺少", label, tt.Texts())
		}
	}
	for _, label := range []string{"链路", "延迟", "帧率", "码率", "丢包", "分辨率", "编码", "解码"} {
		if tt.HasExactText(label) {
			t.Fatal("安卓性能面板不应显示左侧描述", label, tt.Texts())
		}
	}
	if err := tt.Click("操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, label := range []string{"退出", "旋转", "全屏", "显示", "鼠标", "桌面", "更多"} {
		if !tt.HasText(label) {
			t.Fatal("操作菜单缺少", label, tt.Texts())
		}
	}
	saveShot(t, tt, "remote-phone-action")
	tt.Resize(360, 740)
	tt.Frame()
	saveShot(t, tt, "remote-phone-action-mobile")
	tt.Resize(1120, 780)
	tt.Frame()
	if err := tt.Click("旋转"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, label := range []string{"自动", "横屏", "竖屏"} {
		if !tt.HasText(label) {
			t.Fatal("屏幕旋转面板缺少", label, tt.Texts())
		}
	}
	saveShot(t, tt, "remote-phone-orientation-panel")
	tt.Resize(360, 740)
	tt.Frame()
	saveShot(t, tt, "remote-phone-orientation-panel-mobile")
	tt.Resize(1120, 780)
	tt.Frame()
	if err := tt.Click("返回操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("退出") || !tt.HasText("显示") {
		t.Fatal("返回操作面板失败", tt.Texts())
	}
	if err := tt.Click("旋转"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("横屏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.orientation.Peek() != "landscape" {
		t.Fatal("方向模式未保存")
	}
	saveShot(t, tt, "remote-phone-controls")
	tt.Resize(360, 740)
	tt.Frame()
	saveShot(t, tt, "remote-phone-controls-mobile")
	tt.Resize(1120, 780)
	tt.Frame()
	saveShot(t, tt, "remote-phone-orientation")
	if err := tt.Click("操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("旋转"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("自动"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.orientation.Peek() != "auto" {
		t.Fatal("自动方向未保存")
	}
	// 鼠标设置：从操作面板进入，屏幕触摸 / 鼠标指针两个页签。
	if err := tt.Click("操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("鼠标"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, label := range []string{"屏幕触摸", "鼠标指针", "显示虚拟鼠标"} {
		if !tt.HasText(label) {
			t.Fatal("鼠标设置缺少", label, tt.Texts())
		}
	}
	if v.mouseTab.Peek() != "pointer" {
		t.Fatal("鼠标设置应默认选中鼠标指针方式", v.mouseTab.Peek())
	}
	if err := tt.Click("返回操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("显示") || !tt.HasText("桌面") {
		t.Fatal("鼠标设置返回操作面板失败", tt.Texts())
	}
	if err := tt.Click("鼠标"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	saveShot(t, tt, "remote-phone-mouse-touch")
	if err := tt.Click("鼠标指针"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("滚轮") {
		t.Fatal("鼠标指针页签缺少滚轮开关")
	}
	saveShot(t, tt, "remote-phone-mouse-pointer")
	if err := tt.Click("显示虚拟鼠标"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.showVirtualMouse.Peek() {
		t.Fatal("显示虚拟鼠标开关未关闭")
	}
	if err := tt.Click("滚轮"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.showWheel.Peek() {
		t.Fatal("滚轮开关未关闭")
	}
	v.mouseOpen.Set(false)
	tt.Frame()
	// 更多设置：锁屏、隐私屏、剪贴板、文件传输。
	if err := tt.Click("操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("更多"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, label := range []string{"断开后锁屏", "隐私屏", "同步剪切板", "允许传输文件"} {
		if !tt.HasText(label) {
			t.Fatal("更多设置缺少", label, tt.Texts())
		}
	}
	saveShot(t, tt, "remote-phone-more")
	v.clipEnabled.Set(true)
	for _, label := range []string{"断开后锁屏", "隐私屏", "同步剪切板", "允许传输文件"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if !v.lockAfter.Peek() || !v.privacyScreen.Peek() || v.syncClipboard.Peek() || v.allowFiles.Peek() || v.clipEnabled.Peek() {
		t.Fatal("更多设置开关未生效")
	}
	if len(v.session.Prefs) == 0 {
		t.Fatal("更多设置未同步到会话")
	}
	var prefs phone.Prefs
	for len(v.session.Prefs) > 0 {
		prefs = <-v.session.Prefs
	}
	if !prefs.Privacy || !prefs.LockAfter || prefs.AllowFiles {
		t.Fatal("会话选项未发送", prefs)
	}
	v.moreOpen.Set(false)
	tt.Frame()
	for _, size := range [][2]float32{{360, 740}, {740, 360}} {
		tt.Resize(size[0], size[1])
		tt.Frame()
	}
	tt.Resize(1120, 780)
	tt.Frame()
	if err := tt.Click("操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("全屏"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("菜单") || tt.HasText("断开") || tt.HasText("退出") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("菜单"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("退出"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.remote.phone.Peek() != nil {
		t.Fatal("viewer remained open")
	}
}

func TestPhoneMouseButtonsDraggable(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	v.session = &phone.Session{Input: make(chan []byte, 16), Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	a.remote.phone.Set(v)
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	tt.Resize(640, 360)
	tt.Frame()
	left, leftOK := tt.Find("左键")
	right, rightOK := tt.Find("右键")
	if !leftOK || !rightOK || left.X >= right.X {
		t.Fatal("缺少左右鼠标按键", left, leftOK, right, rightOK)
	}
	before := left
	tt.Drag(left.Center(), ui.Point{X: left.Center().X - 110, Y: left.Center().Y - 70})
	tt.Frame()
	moved, _ := tt.Find("左键")
	if !v.mousePos.Peek().Placed || moved.X >= before.X-70 || moved.Y >= before.Y-40 {
		t.Fatal("虚拟鼠标按钮拖动后未移动", before, moved, v.mousePos.Peek())
	}
	right, _ = tt.Find("右键")
	tt.Drag(right.Center(), ui.Point{X: right.Center().X + 90, Y: right.Center().Y + 30})
	tt.Frame()
	rightMoved, _ := tt.Find("右键")
	if rightMoved.X <= right.X+40 || rightMoved.X+rightMoved.W > 640 || rightMoved.Y+rightMoved.H > 360 {
		t.Fatal("拖动右键后位置异常", right, rightMoved, v.mousePos.Peek())
	}
	saveShot(t, tt, "remote-phone-mouse-drag")
	if err := tt.Click("左键"); err != nil {
		t.Fatal(err)
	}
	select {
	case b := <-v.session.Input:
		if b[0] != 2 || b[2] != 0 {
			t.Fatal("拖动后点击左键未发出左键按下", b)
		}
	case <-time.After(time.Second):
		t.Fatal("missing simulated left click")
	}
	select {
	case b := <-v.session.Input:
		if b[0] != 3 || b[2] != 0 {
			t.Fatal("拖动后点击左键未发出左键抬起", b)
		}
	case <-time.After(time.Second):
		t.Fatal("missing simulated left release")
	}
}

func TestPhoneControllerRailFitsWideLandscape(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	a.remote.phone.Set(v)
	v.session = &phone.Session{Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	v.report.Set(remote.VideoStats{Width: 1618, Height: 960, Codec: remote.H264, Decoder: "MediaCodec", RTT: 1, FPS: 31, Mbps: .4})
	tt.Resize(1068, 600)
	tt.Frame()
	saveShot(t, tt, "remote-phone-rail-wide")
	for _, text := range []string{"路径未知", "1 ms", "31 FPS", "400 kbps", "0.00%", "1618 × 960", "H.264", "MediaCodec"} {
		rect, ok := tt.Find(text)
		if !ok || rect.X < 0 || rect.X+rect.W > 120 {
			t.Fatalf("宽屏性能面板读数未放在左侧黑边: %s %+v", text, rect)
		}
	}
	for _, label := range []string{"链路", "延迟", "帧率", "码率", "丢包", "分辨率", "编码", "解码"} {
		if tt.HasExactText(label) {
			t.Fatal("宽屏性能面板不应显示左侧描述", label, tt.Texts())
		}
	}
	var buttons []ui.Rect
	for _, label := range []string{"操作", "键盘", "返回桌面", "显示所有窗口"} {
		rect, ok := tt.Find(label)
		if !ok || rect.X < 970 || rect.X+rect.W > 1068 || rect.Y < 0 || rect.Y+rect.H > 590 {
			t.Fatalf("宽屏操作按钮超出右侧操作栏: %s %+v", label, rect)
		}
		buttons = append(buttons, rect)
	}
	for i := 1; i+1 < len(buttons); i++ {
		if math.Abs(float64(buttons[i+1].Y-buttons[i].Y-(buttons[i].Y-buttons[i-1].Y))) > 2 {
			t.Fatalf("宽屏操作按钮未等间距平铺: %+v", buttons)
		}
	}
	first, last := buttons[0], buttons[len(buttons)-1]
	if topGap, bottomGap := first.Y, 600-(last.Y+last.H); topGap < 24 || bottomGap < 24 || math.Abs(float64(topGap-bottomGap)) > 2 {
		t.Fatalf("宽屏操作按钮上下边距应留白且对称: top=%v bottom=%v", topGap, bottomGap)
	}
	if scroll, ok := tt.Find("拖动滚轮"); !ok || scroll.X+scroll.W > 1068-96 {
		t.Fatalf("宽屏滚轮与右侧操作栏重叠: %+v", scroll)
	}
}

func TestPhoneControllerRailFitsCompactLandscape(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	a.remote.phone.Set(v)
	v.session = &phone.Session{Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	v.report.Set(remote.VideoStats{Width: 1618, Height: 960, Codec: remote.H264, Decoder: "MediaCodec", RTT: 1, FPS: 31, Mbps: .4})
	tt.Resize(640, 360)
	tt.Frame()
	saveShot(t, tt, "remote-phone-rail-360")
	for _, text := range []string{"路径未知", "1 ms", "31 FPS", "400 kbps", "0.00%", "1618 × 960", "H.264", "MediaCodec"} {
		rect, ok := tt.Find(text)
		if !ok || rect.X < 0 || rect.X+rect.W > 100 {
			t.Fatalf("横屏性能面板读数未放在左侧黑边: %s %+v", text, rect)
		}
	}
	for _, label := range []string{"链路", "延迟", "帧率", "码率", "丢包", "分辨率", "编码", "解码"} {
		if tt.HasExactText(label) {
			t.Fatal("横屏性能面板不应显示左侧描述", label, tt.Texts())
		}
	}
	value, _ := tt.Find("1618 × 960")
	if value.W < 48 {
		t.Fatalf("性能面板宽度压缩后读数区域过窄: %+v", value)
	}
	var buttons []ui.Rect
	for _, label := range []string{"操作", "键盘", "返回桌面", "显示所有窗口"} {
		rect, ok := tt.Find(label)
		if !ok || rect.X < 550 || rect.X+rect.W > 640 || rect.Y < 0 || rect.Y+rect.H > 356 {
			t.Fatalf("横屏操作按钮未放在右侧操作栏: %s %+v", label, rect)
		}
		buttons = append(buttons, rect)
	}
	for i := 1; i+1 < len(buttons); i++ {
		if math.Abs(float64(buttons[i+1].Y-buttons[i].Y-(buttons[i].Y-buttons[i-1].Y))) > 2 {
			t.Fatalf("横屏操作按钮未等间距平铺: %+v", buttons)
		}
	}
	first, last := buttons[0], buttons[len(buttons)-1]
	if topGap, bottomGap := first.Y, 360-(last.Y+last.H); topGap < 16 || bottomGap < 16 || math.Abs(float64(topGap-bottomGap)) > 2 {
		t.Fatalf("横屏操作按钮上下边距应留白且对称: top=%v bottom=%v", topGap, bottomGap)
	}
	if scroll, ok := tt.Find("拖动滚轮"); !ok || scroll.X+scroll.W > 640-86 {
		t.Fatalf("横屏滚轮与右侧操作栏重叠: %+v", scroll)
	}
}

// 侧边栏“返回桌面”走 Win+D，“显示所有窗口”走 Win+Tab。
func TestPhoneSidebarShortcuts(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	v.session = &phone.Session{Input: make(chan []byte, 16), Urgent: make(chan []byte, 16), Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	a.remote.phone.Set(v)
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	tt.Resize(1068, 600)
	tt.Frame()
	expect := func(op byte, code string) {
		t.Helper()
		select {
		case packet := <-v.session.Urgent:
			if len(packet) != 4+len(code) || packet[0] != op || string(packet[4:]) != code {
				t.Fatalf("快捷键数据包错误: op=%d code=%q packet=%v", op, code, packet)
			}
		case <-time.After(time.Second):
			t.Fatalf("缺少快捷键数据包: op=%d code=%q", op, code)
		}
	}
	if err := tt.Click("返回桌面"); err != nil {
		t.Fatal(err)
	}
	expect(5, "MetaLeft")
	expect(5, "KeyD")
	expect(6, "KeyD")
	expect(6, "MetaLeft")
	if err := tt.Click("显示所有窗口"); err != nil {
		t.Fatal(err)
	}
	expect(5, "MetaLeft")
	expect(5, "Tab")
	expect(6, "Tab")
	expect(6, "MetaLeft")
}

// 滚动条与双指手势遵循“下拉往下、上拉往上”：正数滚轮增量向下滚动，负数向上滚动。
func TestPhoneScrollDirection(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	v.session = &phone.Session{Input: make(chan []byte, 64), Urgent: make(chan []byte, 64), Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	a.remote.phone.Set(v)
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	tt.Resize(1068, 600)
	tt.Frame()
	drain := func() float32 {
		t.Helper()
		total := float32(0)
		for {
			select {
			case packet := <-v.session.Urgent:
				if len(packet) != 15 || packet[0] != 4 {
					t.Fatalf("滚轮数据包格式错误: %v", packet)
				}
				total += math.Float32frombits(binary.LittleEndian.Uint32(packet[11:]))
			default:
				return total
			}
		}
	}
	if err := tt.Click("向下滚动"); err != nil {
		t.Fatal(err)
	}
	if sum := drain(); sum <= 0 {
		t.Fatalf("点击向下箭头应向下滚动，实际增量 %v", sum)
	}
	if err := tt.Click("向上滚动"); err != nil {
		t.Fatal(err)
	}
	if sum := drain(); sum >= 0 {
		t.Fatalf("点击向上箭头应向上滚动，实际增量 %v", sum)
	}
	knob, ok := tt.Find("拖动滚轮")
	if !ok {
		t.Fatalf("缺少滚轮拖动球: %v", tt.Texts())
	}
	drain()
	tt.Drag(knob.Center(), ui.Point{X: knob.Center().X, Y: knob.Center().Y + 40})
	tt.Frame()
	if sum := drain(); sum <= 0 {
		t.Fatalf("下拉滚轮应向下滚动，实际增量 %v", sum)
	}
	knob, _ = tt.Find("拖动滚轮")
	tt.Drag(knob.Center(), ui.Point{X: knob.Center().X, Y: knob.Center().Y - 40})
	tt.Frame()
	if sum := drain(); sum >= 0 {
		t.Fatalf("上拉滚轮应向上滚动，实际增量 %v", sum)
	}
}

// 操作面板与显示面板跟随主应用主题：浅色主题白底，切到深色主题后自动变深。
func TestPhoneOverlayFollowsTheme(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	a.ThemeMode.Set("light")
	tt.Frame()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	a.remote.phone.Set(v)
	v.session = &phone.Session{Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	tt.Resize(360, 740)
	tt.Frame()
	v.actionOpen.Set(true)
	tt.Frame()
	luma := func(x, y int) uint32 {
		r, g, b, _ := tt.Image().At(x, y).RGBA()
		return ((r*299 + g*587 + b*114) / 1000) >> 8
	}
	if l := luma(20, 250); l < 230 {
		t.Fatalf("浅色主题下操作面板应为浅色底板，亮度 %d", l)
	}
	a.ThemeMode.Set("dark")
	tt.Frame()
	if l := luma(20, 250); l > 60 {
		t.Fatalf("深色主题下操作面板应为深色底板，亮度 %d", l)
	}
	v.actionOpen.Set(false)
	v.qualityOpen.Set(true)
	tt.Frame()
	if l := luma(18, 400); l > 60 {
		t.Fatalf("深色主题下显示面板应为深色底板，亮度 %d", l)
	}
	a.ThemeMode.Set("light")
	a.AccentHex.Set("#8b5cf6")
	tt.Frame()
	if l := luma(18, 400); l < 230 {
		t.Fatalf("切回浅色主题后显示面板应恢复浅色底板，亮度 %d", l)
	}
}

// 性能面板不绘制底板且读数固定白色：浅/深主题下面板区域都透出下方远程画面，
// 面板像素完全一致，不再随主题换色。
func TestPhoneMonitorHasFixedStyle(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	a.remote.phone.Set(v)
	v.session = &phone.Session{Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	v.report.Set(remote.VideoStats{Width: 1920, Height: 1080, Codec: remote.H265, Decoder: "MediaCodec", RTT: 8, FPS: 30, Mbps: .42, Loss: .12})
	// 中灰画面底图：无底板时亮度约 128；加浅色底板 >200、加深色底板 <80，都能识别。
	// 底图比例与屏幕一致，保证性能面板整块都叠在画面上。
	luma := func(x, y int) uint32 {
		r, g, b, _ := tt.Image().At(x, y).RGBA()
		return ((r*299 + g*587 + b*114) / 1000) >> 8
	}
	for _, size := range []struct {
		name   string
		w, h   float32
		iw, ih int
	}{{"竖屏", 360, 740, 18, 37}, {"横屏", 640, 360, 16, 9}} {
		tt.Resize(size.w, size.h)
		img := image.NewRGBA(image.Rect(0, 0, size.iw, size.ih))
		for i := 0; i < len(img.Pix); i += 4 {
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 128, 128, 128, 255
		}
		v.bitmap.Update(img)
		a.ThemeMode.Set("light")
		tt.Frame()
		rect, ok := tt.Find("性能面板")
		if !ok {
			t.Fatalf("%s 缺少性能面板: %v", size.name, tt.Texts())
		}
		if l := luma(int(rect.X+3), int(rect.Y+rect.H/2)); l < 100 || l > 160 {
			t.Fatalf("%s浅色主题下性能面板不应有底板，实际亮度 %d", size.name, l)
		}
		capture := func() [][4]uint32 {
			img := tt.Image()
			x0, y0 := int(rect.X), int(rect.Y)
			x1, y1 := int(rect.X+rect.W), int(rect.Y+rect.H)
			var out [][4]uint32
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					r, g, b, a := img.At(x, y).RGBA()
					out = append(out, [4]uint32{r >> 8, g >> 8, b >> 8, a >> 8})
				}
			}
			return out
		}
		light := capture()
		white := false
		for _, p := range light {
			if p[0] >= 235 && p[1] >= 235 && p[2] >= 235 {
				white = true
				break
			}
		}
		if !white {
			t.Fatalf("%s浅色主题下性能面板应保持白色读数", size.name)
		}
		a.ThemeMode.Set("dark")
		tt.Frame()
		dark := capture()
		if len(light) != len(dark) {
			t.Fatalf("%s切换主题后性能面板区域尺寸变化: %d vs %d", size.name, len(light), len(dark))
		}
		for i := range light {
			if light[i] != dark[i] {
				t.Fatalf("%s性能面板不应随主题变化，像素 %d: %v vs %v", size.name, i, light[i], dark[i])
			}
		}
	}
}

// 远程画面与屏幕比例不一致时的留边（黑边）固定纯黑，不随浅色/深色主题变化。
func TestPhoneLetterboxStaysBlack(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	a.remote.phone.Set(v)
	v.session = &phone.Session{Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	v.viewing.Set(true)
	v.tools.Set(false)
	// 4:3 画面：横屏左右留边，竖屏上下留边。
	img := image.NewRGBA(image.Rect(0, 0, 16, 12))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 200, 210, 220, 255
	}
	v.bitmap.Update(img)
	luma := func(x, y int) uint32 {
		r, g, b, _ := tt.Image().At(x, y).RGBA()
		return ((r*299 + g*587 + b*114) / 1000) >> 8
	}
	for _, tc := range []struct {
		name string
		w, h float32
		x, y int
	}{{"横屏左右黑边", 640, 360, 12, 180}, {"竖屏上下黑边", 360, 740, 180, 8}} {
		tt.Resize(tc.w, tc.h)
		v.bitmap.Update(img)
		for _, mode := range []string{"light", "dark"} {
			a.ThemeMode.Set(mode)
			tt.Frame()
			if l := luma(tc.x, tc.y); l > 16 {
				t.Fatalf("%s在%s主题下应为黑色，实际亮度 %d", tc.name, mode, l)
			}
		}
		if l := luma(int(tc.w/2), int(tc.h/2)); l < 180 {
			t.Fatalf("%s画面未居中渲染，中心亮度 %d", tc.name, l)
		}
	}
}

// 横屏全屏画面下，滑屏应发送相对鼠标移动，虚拟鼠标按键应发送点击。
func TestPhoneTouchAndVirtualMouseInput(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	v.session = &phone.Session{Input: make(chan []byte, 16), Urgent: make(chan []byte, 16), Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	a.remote.phone.Set(v)
	v.front = phone.Frame{Width: 1920, Height: 1080}
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	v.mouseTab.Set("pointer")
	tt.Resize(850, 392)
	tt.Frame()
	drain := func() [][]byte {
		var got [][]byte
		for _, ch := range []chan []byte{v.session.Input, v.session.Urgent} {
			for {
				select {
				case p := <-ch:
					got = append(got, p)
					continue
				default:
				}
				break
			}
		}
		return got
	}
	hasOp := func(pkts [][]byte, op byte) bool {
		for _, p := range pkts {
			if len(p) > 0 && p[0] == op {
				return true
			}
		}
		return false
	}
	tt.Drag(ui.Point{X: 425, Y: 180}, ui.Point{X: 545, Y: 230})
	tt.Frame()
	moved := drain()
	if !hasOp(moved, 1) || hasOp(moved, 9) {
		t.Fatalf("滑屏应发送绝对鼠标移动且不使用相对模式: %v", moved)
	}
	tt.ClickAt(ui.Point{X: 425, Y: 180})
	tt.Frame()
	clicked := drain()
	if !hasOp(clicked, 2) || !hasOp(clicked, 3) {
		t.Fatalf("触摸未发送虚拟鼠标点击: %v", clicked)
	}
	for _, p := range clicked {
		if (p[0] == 2 || p[0] == 3) && p[1]&0x80 != 0 {
			t.Fatalf("鼠标指针模式点击应绝对定位到本地光标: %v", p)
		}
	}
	if err := tt.Click("左键"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	button := drain()
	if !hasOp(button, 2) || !hasOp(button, 3) {
		t.Fatalf("虚拟鼠标左键未发送点击: %v", button)
	}
}

// 默认鼠标指针方式拖屏应发送绝对鼠标移动，并立即产生本地指针反馈。
func TestPhoneDefaultPointerMovesAbsoluteWithEcho(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	if v.mouseTab.Peek() != "pointer" {
		t.Fatalf("默认鼠标方式应为鼠标指针: %q", v.mouseTab.Peek())
	}
	if echo := v.cursorEcho.Peek(); !echo.Visible || echo.X != .5 || echo.Y != .5 {
		t.Fatalf("初始本地光标应显示在画面中央: %+v", echo)
	}
	v.session = &phone.Session{Input: make(chan []byte, 16), Urgent: make(chan []byte, 16), Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	a.remote.phone.Set(v)
	v.front = phone.Frame{Width: 1920, Height: 1080}
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	tt.Resize(850, 392)
	tt.Frame()
	tt.Drag(ui.Point{X: 300, Y: 200}, ui.Point{X: 500, Y: 250})
	tt.Frame()
	saveShot(t, tt, "remote-phone-cursor-echo")
	echo := v.cursorEcho.Peek()
	if !echo.Visible || echo.X < 0.4 || echo.Y <= 0 {
		t.Fatalf("拖屏未显示本地指针反馈: %+v", echo)
	}
	moved := false
	for {
		select {
		case p := <-v.session.Input:
			if len(p) > 0 && p[0] == 1 {
				moved = true
			}
			continue
		default:
		}
		break
	}
	if !moved {
		t.Fatal("默认鼠标指针拖屏未发送绝对鼠标移动")
	}
	// 与 TailRemote 一致：本地光标常驻，不再延时淡出（宿主视频不再嵌入系统光标）。
	time.Sleep(400 * time.Millisecond)
	if later := v.cursorEcho.Peek(); !later.Visible || later.X != echo.X || later.Y != echo.Y {
		t.Fatalf("本地光标不应自动淡出: %+v", later)
	}
	if err := tt.Click("左键"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	clicked := false
	for {
		select {
		case p := <-v.session.Urgent:
			if len(p) > 0 && (p[0] == 2 || p[0] == 3) {
				clicked = true
			}
			continue
		default:
		}
		break
	}
	if !clicked {
		t.Fatal("默认屏幕触摸方式下虚拟鼠标按键未发送点击")
	}
}

// 手指滑动相对鼠标模式：每个触摸移动只应产生一次相对位移，不能重复发送。
func TestPhoneFingerSwipeRelativeNoDuplicate(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	v.mouseTab.Set("pointer")
	v.session = &phone.Session{Input: make(chan []byte, 16), Urgent: make(chan []byte, 16), Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	a.remote.phone.Set(v)
	v.front = phone.Frame{Width: 1920, Height: 1080}
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	tt.Resize(850, 392)
	tt.Frame()
	tt.FingerDown(ui.Point{X: 300, Y: 180})
	tt.FingerMove(ui.Point{X: 350, Y: 200})
	tt.FingerMove(ui.Point{X: 450, Y: 240})
	tt.FingerUp(ui.Point{X: 450, Y: 240})
	tt.Frame()
	var moves [][]byte
	for {
		select {
		case p := <-v.session.Input:
			if len(p) > 0 && p[0] == 1 {
				moves = append(moves, p)
			}
			continue
		default:
		}
		break
	}
	if len(moves) != 3 {
		t.Fatalf("两次触摸移动加松手应只发送三条绝对定位，实际 %d 条", len(moves))
	}
}

// 鼠标指针模式：位移按可见视频区域换算，保持视觉 1:1，且连续等距滑动
// 产生的坐标增量相同（不存在系统指针加速或起始迟滞）。
func TestPhonePointerMovementMatchesVisibleVideo(t *testing.T) {
	v := newPhoneViewer(remote.Peer{}, "", remote.LAN{})
	v.front = phone.Frame{Width: 1920, Height: 1080}
	events := make(chan []byte, 32)
	v.session = &phone.Session{Input: events}
	v.viewing.Set(true)
	v.control.Set(true)
	v.mouseTab.Set("pointer")
	box := ui.Rect{W: 392, H: 850} // 竖屏：视频显示为 392×220.5，上下留黑边
	now := time.Now()
	v.handlePointer(ui.PointerEvent{Kind: ui.PointerPress, X: 150, Y: 600}, box, now)
	v.handlePointer(ui.PointerEvent{Kind: ui.PointerMove, X: 190, Y: 640}, box, now)
	v.handlePointer(ui.PointerEvent{Kind: ui.PointerMove, X: 230, Y: 680}, box, now)
	var moves [][]byte
	for len(moves) < 2 {
		select {
		case p := <-events:
			if len(p) > 0 && p[0] == 1 {
				moves = append(moves, p)
			}
		default:
			t.Fatal("缺少绝对鼠标移动事件")
		}
	}
	x1, y1 := int(binary.LittleEndian.Uint16(moves[0][2:])), int(binary.LittleEndian.Uint16(moves[0][4:]))
	x2, y2 := int(binary.LittleEndian.Uint16(moves[1][2:])), int(binary.LittleEndian.Uint16(moves[1][4:]))
	dx1, dy1 := x1-32768, y1-32768
	dx2, dy2 := x2-x1, y2-y1
	// 40 DIP / 392 px 宽 ≈ 6687；40 DIP / 220.5 px 高 ≈ 11889。
	if dx1 < 6400 || dx1 > 7000 || dy1 < 11200 || dy1 > 12600 {
		t.Fatalf("绝对指针位移未按可见视频区域 1:1 换算: dx=%d dy=%d", dx1, dy1)
	}
	if absInt(dx2-dx1) > 80 || absInt(dy2-dy1) > 120 {
		t.Fatalf("连续等距滑动增量不一致，疑似存在加速缓动: 第一次(%d,%d) 第二次(%d,%d)", dx1, dy1, dx2, dy2)
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// 滚轮向下/向上滚动时中心滑块应下移/上移，并自动弹回居中。
func TestPhoneWheelScrollFeedback(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	v.session = &phone.Session{Input: make(chan []byte, 16), Urgent: make(chan []byte, 16), Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	a.remote.phone.Set(v)
	v.front = phone.Frame{Width: 1920, Height: 1080}
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	tt.Resize(850, 392)
	tt.Frame()
	rect := func(label string) ui.Rect {
		b, ok := tt.Find(label)
		if !ok {
			t.Fatal("找不到滚轮控件: ", label)
		}
		return b
	}
	center := func(r ui.Rect) (float32, float32) { return r.X + r.W/2, r.Y + r.H/2 }
	knob := rect("拖动滚轮")
	upArrow, downArrow := rect("向上滚动"), rect("向下滚动")
	knobX, base := center(knob)
	upX, upY := center(upArrow)
	downX, downY := center(downArrow)
	if math.Abs(float64(upX-downX)) > 1 || math.Abs(float64(upX-knobX)) > 1 {
		t.Fatalf("滚轮上下箭头未左右居中: knob.x=%.1f up.x=%.1f down.x=%.1f", knobX, upX, downX)
	}
	if err := tt.Click("向下滚动"); err != nil {
		t.Fatal(err)
	}
	if v.wheelNudge.Peek() != 1 {
		t.Fatalf("向下滚动后滑块应移向下方箭头: %v", v.wheelNudge.Peek())
	}
	tt.Frame()
	saveShot(t, tt, "remote-phone-wheel-down")
	kx, down := center(rect("拖动滚轮"))
	if math.Abs(float64(down-downY)) > 1 || math.Abs(float64(kx-downX)) > 1 {
		t.Fatalf("向下滚动后中心块未对齐下方箭头: knob=(%.1f,%.1f) arrow=(%.1f,%.1f)", kx, down, downX, downY)
	}
	if err := tt.Click("向上滚动"); err != nil {
		t.Fatal(err)
	}
	if v.wheelNudge.Peek() != -1 {
		t.Fatalf("向上滚动后滑块应移向上方箭头: %v", v.wheelNudge.Peek())
	}
	tt.Frame()
	kx, up := center(rect("拖动滚轮"))
	if math.Abs(float64(up-upY)) > 1 || math.Abs(float64(kx-upX)) > 1 {
		t.Fatalf("向上滚动后中心块未对齐上方箭头: knob=(%.1f,%.1f) arrow=(%.1f,%.1f)", kx, up, upX, upY)
	}
	deadline := time.Now().Add(800 * time.Millisecond)
	for v.wheelNudge.Peek() != 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		tt.Frame()
	}
	if v.wheelNudge.Peek() != 0 {
		t.Fatal("滚轮反馈未自动弹回居中")
	}
	tt.Frame()
	if _, back := center(rect("拖动滚轮")); math.Abs(float64(back-base)) > 1 {
		t.Fatalf("中心块未回到原位: base=%.1f back=%.1f", base, back)
	}
	// 手指按住滚轮拖动并停住时，滑块跟随手指位置，不吸附箭头，也不能定时弹回中间。
	knob = rect("拖动滚轮")
	kx, ky := center(knob)
	travel := downY - base
	if travel <= 0 {
		t.Fatalf("滚轮行程异常: travel=%.1f", travel)
	}
	dragY := ky + travel*0.6
	tt.FingerDown(ui.Point{X: kx, Y: ky})
	tt.FingerMove(ui.Point{X: kx, Y: dragY})
	time.Sleep(350 * time.Millisecond)
	tt.Frame()
	if math.Abs(float64(v.wheelNudge.Peek()-0.6)) > 0.03 {
		t.Fatalf("按住滚轮期间滑块位置应跟随拖动距离: %v", v.wheelNudge.Peek())
	}
	kx, held := center(rect("拖动滚轮"))
	if math.Abs(float64(held-dragY)) > 1 {
		t.Fatalf("按住滚轮期间滑块位置未跟随手指: knob=%.1f finger=%.1f", held, dragY)
	}
	tt.FingerUp(ui.Point{X: kx, Y: dragY})
	tt.Frame()
	if v.wheelNudge.Peek() != 0 {
		t.Fatalf("松开滚轮后应回到中间: %v", v.wheelNudge.Peek())
	}
	if _, back := center(rect("拖动滚轮")); math.Abs(float64(back-base)) > 1 {
		t.Fatalf("松开滚轮后中心块未回位: base=%.1f back=%.1f", base, back)
	}
}

// 按住滚轮拖动时按偏离中心的距离决定滚动速度；未越过中心不换向，
// 越过中心才反向；抬手后立即停止并回到中间。
func TestPhoneWheelDragAutoRepeat(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	v.session = &phone.Session{Input: make(chan []byte, 64), Urgent: make(chan []byte, 64), Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	a.remote.phone.Set(v)
	v.front = phone.Frame{Width: 1920, Height: 1080}
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	tt.Resize(850, 392)
	tt.Frame()
	drain := func() []float32 {
		var deltas []float32
		for {
			select {
			case p := <-v.session.Urgent:
				if len(p) == 15 && p[0] == 4 {
					deltas = append(deltas, math.Float32frombits(binary.LittleEndian.Uint32(p[11:])))
				}
			default:
				return deltas
			}
		}
	}
	centers := func(label string) (float32, float32) {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatal("找不到滚轮控件: ", label)
		}
		return r.X + r.W/2, r.Y + r.H/2
	}
	knob, ok := tt.Find("拖动滚轮")
	if !ok {
		t.Fatal("找不到滚轮滑块")
	}
	kx, ky := knob.Center().X, knob.Center().Y
	_, downY := centers("向下滚动")
	travel := downY - ky
	if travel <= 0 {
		t.Fatalf("滚轮行程异常: travel=%.1f", travel)
	}
	expect := func(name string, got []float32, sign float32, perTick float32) {
		t.Helper()
		if len(got) == 0 {
			t.Fatalf("%s 未发送滚轮事件", name)
		}
		for _, d := range got {
			if sign > 0 && d <= 0 || sign < 0 && d >= 0 {
				t.Fatalf("%s 滚动方向错误: %v", name, got)
			}
			if math.Abs(float64(d-perTick*sign)) > 1.5 {
				t.Fatalf("%s 滚动速度应约为 %.0f，实际 %v", name, perTick, got)
			}
		}
	}
	tt.FingerDown(ui.Point{X: kx, Y: ky})
	tt.FingerMove(ui.Point{X: kx, Y: ky + travel})
	tt.Frame()
	immediate := drain()
	if len(immediate) != 1 || math.Abs(float64(immediate[0]-120)) > 1.5 {
		t.Fatalf("拖到箭头位置应以当前速度立即滚动: %v", immediate)
	}
	time.Sleep(75 * time.Millisecond)
	tt.Frame()
	expect("箭头位置持续滚动", drain(), 1, 120)

	// 回到箭头一半位置：速度减半，方向仍向下（尚未越过中心）。
	tt.FingerMove(ui.Point{X: kx, Y: ky + travel*0.5})
	tt.Frame()
	time.Sleep(75 * time.Millisecond)
	tt.Frame()
	expect("半程位置向下滚动", drain(), 1, 60)

	// 再往上一点但仍在中心下方：不能提前换向，只继续减速。
	tt.FingerMove(ui.Point{X: kx, Y: ky + travel*0.25})
	tt.Frame()
	time.Sleep(75 * time.Millisecond)
	tt.Frame()
	expect("中心下方上移不换向", drain(), 1, 30)

	// 越过中心后才切换为向上滚动。
	tt.FingerMove(ui.Point{X: kx, Y: ky - travel*0.5})
	tt.Frame()
	flip := drain()
	expect("越过中心立即反向", flip, -1, 60)
	time.Sleep(75 * time.Millisecond)
	tt.Frame()
	expect("越过中心后向上滚动", drain(), -1, 60)

	tt.FingerUp(ui.Point{X: kx, Y: ky - travel*0.5})
	tt.Frame()
	drain()
	for range 4 {
		time.Sleep(75 * time.Millisecond)
		tt.Frame()
	}
	if extra := drain(); len(extra) != 0 {
		t.Fatalf("抬手后仍继续滚动: %v", extra)
	}
	if v.wheelNudge.Peek() != 0 {
		t.Fatalf("抬手后滑块应回到中间: %v", v.wheelNudge.Peek())
	}
}

// 被控端有多个屏幕时，远控主页显示带序号的屏幕快捷切换入口：
// 竖屏在顶部居中，横屏在左侧性能面板下方；单屏时不显示。
func TestPhoneQuickScreenSwitch(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	reqs := make(chan remote.Message, 4)
	v.session = &phone.Session{Quality: a.remote.quality.Peek(), Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4), DisplayRequests: reqs}
	a.remote.phone.Set(v)
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	displays := func(screens ...remote.Screen) *remote.DisplayList {
		return &remote.DisplayList{Screens: screens}
	}
	primary := remote.Screen{ID: 2, Name: "主屏 · 显示器 1", Width: 1920, Height: 1080, Primary: true}
	second := remote.Screen{ID: 7, Name: "显示器 2", Width: 2560, Height: 1440}
	v.displays.Set(displays(primary, second))
	v.activeScreen.Set(2)

	tt.Resize(360, 740)
	tt.Frame()
	one, ok1 := tt.Find("切换屏幕 1")
	two, ok2 := tt.Find("切换屏幕 2")
	if !ok1 || !ok2 {
		t.Fatalf("多屏时缺少快捷切屏入口: %v", tt.Texts())
	}
	if one.Y > 90 && two.Y > 90 {
		t.Fatalf("竖屏快捷切屏应在顶部: one=%+v two=%+v", one, two)
	}
	left := min(one.X, two.X)
	right := max(one.X+one.W, two.X+two.W)
	if math.Abs(float64((left+right)/2-180)) > 3 {
		t.Fatalf("竖屏快捷切屏应水平居中: left=%.1f right=%.1f", left, right)
	}
	if err := tt.Click("切换屏幕 2"); err != nil {
		t.Fatal(err)
	}
	select {
	case msg := <-reqs:
		if msg.Type != "screen-switch" || msg.ScreenID != 7 {
			t.Fatalf("快捷切屏请求错误: %+v", msg)
		}
	default:
		t.Fatal("点击快捷切屏未发送切换请求")
	}
	v.desktopBusy.Set(false)
	v.activeScreen.Set(7)
	tt.Frame()

	tt.Resize(1068, 600)
	tt.Frame()
	panel, ok := tt.Find("性能面板")
	if !ok {
		t.Fatal("缺少左侧性能面板")
	}
	switchBox, ok := tt.Find("屏幕快捷切换")
	if !ok {
		t.Fatalf("横屏缺少快捷切屏入口: %v", tt.Texts())
	}
	if switchBox.Y < panel.Y+panel.H-1 {
		t.Fatalf("横屏快捷切屏应在性能面板下方: panel=%+v switch=%+v", panel, switchBox)
	}
	if switchBox.X > 140 {
		t.Fatalf("横屏快捷切屏应在左侧性能面板下方: switch=%+v", switchBox)
	}
	if err := tt.Click("切换屏幕 1"); err != nil {
		t.Fatal(err)
	}
	select {
	case msg := <-reqs:
		if msg.Type != "screen-switch" || msg.ScreenID != 2 {
			t.Fatalf("横屏快捷切屏请求错误: %+v", msg)
		}
	default:
		t.Fatal("横屏点击快捷切屏未发送切换请求")
	}

	v.desktopBusy.Set(false)
	v.activeScreen.Set(2)
	v.displays.Set(displays(primary))
	tt.Resize(360, 740)
	tt.Frame()
	if _, ok := tt.Find("切换屏幕 1"); ok {
		t.Fatal("单屏时不应显示快捷切屏入口")
	}
}

// 安卓远控默认使用鼠标指针模式，用户选择会写入 ui.json，并在停止会话后保留。
func TestPhoneMouseModeRemembered(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	if core.LoadUiPrefs(t.TempDir()).PhoneMouse != "pointer" {
		t.Fatal("新配置应默认使用鼠标指针模式")
	}
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	if v.mouseTab.Peek() != "pointer" {
		t.Fatalf("新查看器应默认选中鼠标指针: %q", v.mouseTab.Peek())
	}
	v.session = &phone.Session{Input: make(chan []byte, 16), Urgent: make(chan []byte, 16), Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	a.remote.phone.Set(v)
	v.front = phone.Frame{Width: 1920, Height: 1080}
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	tt.Resize(850, 392)
	tt.Frame()
	if err := tt.Click("操作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("鼠标"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("屏幕触摸"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if v.mouseTab.Peek() != "touch" || a.Prefs.PhoneMouse != "touch" {
		t.Fatalf("选择屏幕触摸后未记录: tab=%q pref=%q", v.mouseTab.Peek(), a.Prefs.PhoneMouse)
	}
	if got := core.LoadUiPrefs(a.DataDir).PhoneMouse; got != "touch" {
		t.Fatalf("鼠标方式未写入 ui.json: %q", got)
	}
	if err := tt.Click("鼠标指针"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := core.LoadUiPrefs(a.DataDir).PhoneMouse; got != "pointer" {
		t.Fatalf("切回鼠标指针后未保存: %q", got)
	}
	if err := tt.Click("屏幕触摸"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	v.stop()
	if v.mouseTab.Peek() != "touch" {
		t.Fatalf("停止会话后不应重置鼠标方式: %q", v.mouseTab.Peek())
	}
	next := newPhoneViewer(remote.Peer{}, "", remote.LAN{})
	a.applyPhoneMouseMode(next)
	if next.mouseTab.Peek() != "touch" {
		t.Fatalf("新会话未沿用已保存的鼠标方式: %q", next.mouseTab.Peek())
	}
}

// 本地光标应随宿主上报的形状切换，视频已嵌入光标时隐藏本地光标。
func TestPhoneCursorShapesAndEmbedded(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	v.session = &phone.Session{Input: make(chan []byte, 16), Urgent: make(chan []byte, 16), Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	a.remote.phone.Set(v)
	v.front = phone.Frame{Width: 1920, Height: 1080}
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	tt.Resize(850, 392)
	tt.Frame()
	saveShot(t, tt, "remote-phone-cursor-default")
	for _, shape := range []string{"pointer", "text", "ew-resize", "move", "not-allowed"} {
		v.cursorShape.Set(shape)
		tt.Frame()
		saveShot(t, tt, "remote-phone-cursor-"+shape)
	}
	v.cursorShape.Set("default")
	tt.Frame()
	painted := func() int {
		img := tt.Image()
		sum := 0
		for y := 185; y < 230; y++ {
			for x := 410; x < 455; x++ {
				r, g, b, _ := img.At(x, y).RGBA()
				sum += int(((r*299 + g*587 + b*114) / 1000) >> 8)
			}
		}
		return sum
	}
	if painted() == 0 {
		t.Fatal("默认本地光标未绘制")
	}
	v.cursorEmbedded.Set(true)
	tt.Frame()
	if painted() != 0 {
		t.Fatal("宿主视频已嵌入光标时仍绘制了本地光标")
	}
	v.cursorEmbedded.Set(false)
	tt.Frame()
	if painted() == 0 {
		t.Fatal("关闭嵌入标志后本地光标未恢复")
	}
}

// 操作栏按钮按下时应出现明显的背景/透明度反馈，松手取消后恢复。
func TestPhoneRailButtonPressFeedback(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	v := newPhoneViewer(remote.Peer{IP: "192.168.0.21", Name: "测试电脑"}, "192.168.0.22", remote.LAN{})
	v.session = &phone.Session{Input: make(chan []byte, 16), Urgent: make(chan []byte, 16), Change: make(chan remote.Quality, 1), Prefs: make(chan phone.Prefs, 4)}
	a.remote.phone.Set(v)
	v.front = phone.Frame{Width: 1920, Height: 1080}
	v.viewing.Set(true)
	v.control.Set(true)
	v.tools.Set(true)
	tt.Resize(850, 392)
	tt.Frame()
	rect, ok := tt.Find("操作")
	if !ok {
		t.Fatal("找不到操作栏按钮")
	}
	x, y := int(rect.X+rect.W-7), int(rect.Y+rect.H/2)
	sample := func() (uint32, uint32, uint32) {
		r, g, b, _ := tt.Image().At(x, y).RGBA()
		return r, g, b
	}
	r0, g0, b0 := sample()
	tt.FingerDown(rect.Center())
	tt.Frame()
	r1, g1, b1 := sample()
	tt.FingerCancel()
	tt.Frame()
	r2, g2, b2 := sample()
	diff := func(a, b uint32) uint32 {
		if a > b {
			return a - b
		}
		return b - a
	}
	if diff(r0, r1) < 0x0800 && diff(g0, g1) < 0x0800 && diff(b0, b1) < 0x0800 {
		t.Fatalf("操作栏按钮按下无视觉反馈: before=(%d,%d,%d) pressed=(%d,%d,%d)", r0, g0, b0, r1, g1, b1)
	}
	if diff(r0, r2) > 0x0400 || diff(g0, g2) > 0x0400 || diff(b0, b2) > 0x0400 {
		t.Fatalf("操作栏按钮取消后未恢复: before=(%d,%d,%d) after=(%d,%d,%d)", r0, g0, b0, r2, g2, b2)
	}
}

type orientationProbe struct {
	calls chan string
}

func (p *orientationProbe) ReceiverPath() (string, error)  { return "", nil }
func (p *orientationProbe) LocalNetworks() (string, error) { return "[]", nil }
func (p *orientationProbe) OpenVideo(int, int, int, int) (androidbridge.VideoDecoder, error) {
	return nil, nil
}
func (p *orientationProbe) OpenAudio(int, int) (androidbridge.AudioPlayer, error) {
	return nil, nil
}
func (p *orientationProbe) KeepScreen(bool) error { return nil }
func (p *orientationProbe) SetOrientation(mode string) error {
	p.calls <- mode
	return nil
}

func TestPhoneOrientationOnlyWhileViewing(t *testing.T) {
	wait := func(p *orientationProbe, want string) {
		t.Helper()
		select {
		case got := <-p.calls:
			if got != want {
				t.Fatalf("方向调用错误: got=%q want=%q", got, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("未调用 SetOrientation(%q)", want)
		}
	}
	probe := &orientationProbe{calls: make(chan string, 4)}
	v := newPhoneViewer(remote.Peer{}, "", remote.LAN{})
	v.platform = probe
	v.viewing.Set(false)
	v.setOrientation("auto")
	if v.orientation.Peek() != "auto" {
		t.Fatal("非远控状态应保存方向选择")
	}
	select {
	case mode := <-probe.calls:
		t.Fatalf("非远控状态不应切换 Activity 方向: %q", mode)
	default:
	}
	v.viewing.Set(true)
	v.setOrientation("auto")
	wait(probe, "auto")
	v.stop()
	wait(probe, "portrait")
	if v.viewing.Peek() {
		t.Fatal("停止远控后应回到非 viewing 状态")
	}
}
