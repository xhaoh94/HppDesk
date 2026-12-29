// Package qualityui renders the shared default and in-session video controls.
package qualityui

import (
	"fmt"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
)

// 弹窗配色跟随主应用主题（浅色/深色与主题强调色），与 app 的主题令牌保持一致。
var (
	panelSurface   = s.Palette.Surface
	panelTrack     = s.Palette.Background
	panelLine      = s.Palette.Border
	panelInk       = s.Palette.Text
	panelMuted     = s.Palette.TextMuted
	panelAccent    = s.Palette.Accent
	panelAccentInk = s.Palette.AccentText
	panelShadow    = s.LightDark(s.RGBA(15, 23, 42, .18), s.RGBA(0, 0, 0, .46))
)

var (
	controlIcon = func() *ui.SVG {
		v, err := ui.ParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"><path d="M3 6h3m5 0h10M3 12h10m5 0h3M3 18h5m5 0h8"/><circle cx="8.5" cy="6" r="2.3"/><circle cx="15.5" cy="12" r="2.3"/><circle cx="10.5" cy="18" r="2.3"/></svg>`))
		if err != nil {
			panic(err)
		}
		return v
	}()
)

// CompactPanelHeight 是手机端居中弹窗的统一高度。操作、屏幕方向和显示（画质）
// 三个弹窗共用它，切换时不会跳高度。
const CompactPanelHeight = 296

type Panel struct {
	Quality func() remote.Quality
	Apply   func(remote.Quality)
	Session bool
	Active  remote.Codec
	Light   bool
	// OnBack 非空时在手机端紧凑面板顶部显示返回按钮与“显示”标题，
	// 用于从操作面板滑入画质设置。
	OnBack func()
}

// BuildCompact 用于手机控制端的悬浮操作菜单。它压缩标题、标签和间距，
// 避免把桌面端的大型画质面板直接铺到手机画面上。
func (c Panel) BuildCompact(panel ui.Element) {
	// 面板跟随主应用主题：浅色为白底深字，深色为深底浅字，强调色取主题色。
	surface := panelSurface
	track := panelTrack
	line := panelLine
	ink := panelInk
	muted := panelMuted
	accent := panelAccent
	accentInk := panelAccentInk
	width := min(float32(344), ui.Current().Size().Peek().Width-24)
	if width < 250 {
		width = 250
	}
	panel.Style(s.Width(width), s.MinHeight(CompactPanelHeight), s.Padding(13), s.Gap(9), s.Radius(16), s.Background(surface),
		s.BorderWidth(1), s.BorderColor(line), s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: panelShadow}))
	q := ui.NewMemo(c.Quality)
	if c.OnBack != nil {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9)).Children(func() {
			ui.ButtonBase().Label("返回操作").Style(s.Width(32), s.Height(32), s.Radius(9), s.Align(s.Center), s.Justify(s.Center),
				s.Cursor(s.CursorPointer), s.Background(track), s.Hover(s.Background(accent.Alpha(.16)))).
				OnClick(c.OnBack).Children(func() {
				ui.Text("‹").Style(s.FontSize(24), s.FontWeight(s.Semibold), s.TextColor(ink))
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				ui.Text("显示").Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(ink))
				ui.Text("帧率与画面").Style(s.FontSize(10.5), s.TextColor(muted), s.MaxLines(1))
			})
			ui.Icon(controlIcon).Style(s.FontSize(18), s.TextColor(accent))
		})
	} else {
		title := "画质"
		if c.Session {
			title = "会话画质"
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(7)).Children(func() {
			ui.Icon(controlIcon).Style(s.FontSize(18), s.TextColor(accent))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				ui.Text(title).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(ink))
				ui.Text(func() string {
					if !c.Session {
						return "下次连接生效"
					}
					return "当前设备"
				}()).Style(s.FontSize(10.5), s.TextColor(muted), s.MaxLines(1))
			})
		})
	}
	group := func(label string, body func()) {
		ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
			ui.Text(label).Style(s.FontSize(10.5), s.FontWeight(s.Medium), s.TextColor(muted))
			ui.Row().Style(s.Width(s.Fill), s.Gap(3), s.Padding(3), s.Radius(10), s.Background(track)).Children(body)
		})
	}
	button := func(text string, match func(remote.Quality) bool, update func(*remote.Quality)) {
		ui.ButtonBase().Label(text).Checked(func() bool { return match(q.Get()) }).Style(s.Grow(1), s.Width(0), s.Height(32),
			s.MinWidth(38), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.FontSize(12),
			s.FontWeight(s.Medium), s.TextColor(ink), s.Hover(s.Background(accent.Alpha(.10))),
			s.Checked(s.Background(accent), s.TextColor(accentInk))).OnClick(func() {
			next := q.Peek()
			if !match(next) {
				update(&next)
				c.Apply(next)
			}
		}).Children(func() { ui.Text(text).Style(s.MaxLines(1)) })
	}
	group("帧率", func() {
		for _, fps := range remote.FrameRates {
			button(fmt.Sprintf("%d", fps), func(q remote.Quality) bool { return q.FPS == fps }, func(q *remote.Quality) { q.FPS = fps })
		}
	})
	group("分辨率", func() {
		for _, size := range remote.Resolutions {
			button(size.Label, func(q remote.Quality) bool { return q.Height == size.Height }, func(q *remote.Quality) { q.Width, q.Height = size.Width, size.Height })
		}
	})
	group("编码", func() {
		for _, codec := range remote.Codecs {
			button(codec.String(), func(q remote.Quality) bool { return q.Codec == codec }, func(q *remote.Quality) { q.Codec = codec })
		}
	})
	mbps := ui.NewSignal(float64(q.Peek().Mbps))
	ui.Watch(func() int { return q.Get().Mbps }, func(v, _ int) { mbps.Set(float64(v)) })
	set := func(n int) {
		next := q.Peek()
		if n >= 1 && n <= 50 && n != next.Mbps {
			next.Mbps = n
			c.Apply(next)
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(5)).Children(func() {
		ui.Text("码率").Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(muted))
		step := func(delta int, label, sign string) {
			ui.ButtonBase().Label(label).Disabled(func() bool { n := int(mbps.Get()) + delta; return n < 1 || n > 50 }).
				Style(s.Width(28), s.Height(30), s.Radius(8), s.Background(track), s.Hover(s.Background(accent.Alpha(.16))),
					s.TextColor(accent), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).
				OnClick(func() { set(int(mbps.Peek()) + delta) }).Children(func() { ui.Text(sign).Style(s.FontSize(16)) })
		}
		step(-1, "降低码率", "−")
		ui.Text(func() string { return fmt.Sprintf("%d Mbps", int(mbps.Get())) }).Style(s.Grow(1), s.TextAlign(s.Center), s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(accent))
		step(1, "提高码率", "＋")
	})
}

func (c Panel) Build(panel ui.Element) {
	surface := panelSurface
	track := panelTrack
	line := panelLine
	ink := panelInk
	muted := panelMuted
	accent := panelAccent
	accentInk := panelAccentInk
	width := min(float32(384), ui.Current().Size().Peek().Width-20)
	pad := float32(16)
	if width < 340 {
		pad = 11
	}
	panel.Style(s.Width(width), s.Padding(pad), s.Gap(12), s.Radius(16), s.Background(surface), s.BorderWidth(1), s.BorderColor(line),
		s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: panelShadow}))
	q := ui.NewMemo(c.Quality)
	title := "默认画质"
	if c.Session {
		title = "会话画质"
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(11)).Children(func() {
		ui.Box().Style(s.Width(35), s.Height(35), s.Align(s.Center), s.Justify(s.Center), s.Radius(11), s.Background(track)).Children(func() {
			ui.Icon(controlIcon).Style(s.FontSize(20), s.TextColor(accent))
		})
		ui.Column().Style(s.Gap(3), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(ink))
			ui.Text(func() string {
				if !c.Session {
					return "未单独调整画质的设备使用此设置"
				}
				if codec := q.Get().Codec; codec != c.Active {
					return "当前使用 " + c.Active.String() + "，下次连接使用 " + codec.String()
				}
				return "仅保存到当前设备，编码下次连接生效"
			}).Style(s.FontSize(11.5), s.TextColor(muted), s.MaxLines(1))
		})
	})
	divider := func() { ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(line)) }
	divider()
	label := s.Of(s.Width(65), s.TextColor(muted), s.FontSize(12.5), s.FontWeight(s.Medium))
	group := func(text string, body func()) {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text(text).Style(label)
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(2), s.Background(track), s.Padding(3), s.Radius(10)).Children(body)
		})
	}
	button := func(text string, match func(remote.Quality) bool, update func(*remote.Quality)) {
		ui.ButtonBase().Label(text).Checked(func() bool { return match(q.Get()) }).Style(s.Grow(1), s.Width(0), s.Height(30),
			s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.FontSize(12.5),
			s.FontWeight(s.Medium), s.TextColor(ink), s.Hover(s.Background(accent.Alpha(.10))), s.Checked(s.Background(accent), s.TextColor(accentInk))).
			OnClick(func() {
				next := q.Peek()
				if !match(next) {
					update(&next)
					c.Apply(next)
				}
			}).Children(func() { ui.Text(text).Style(s.MaxLines(1)) })
	}
	group("视频编码", func() {
		for _, codec := range remote.Codecs {
			button(codec.String(), func(q remote.Quality) bool { return q.Codec == codec }, func(q *remote.Quality) { q.Codec = codec })
		}
	})
	group("分辨率上限", func() {
		for _, size := range remote.Resolutions {
			button(size.Label, func(q remote.Quality) bool { return q.Height == size.Height }, func(q *remote.Quality) { q.Width, q.Height = size.Width, size.Height })
		}
	})
	group("帧率 FPS", func() {
		for _, fps := range remote.FrameRates {
			button(strconv.Itoa(fps), func(q remote.Quality) bool { return q.FPS == fps }, func(q *remote.Quality) { q.FPS = fps })
		}
	})
	divider()
	mbps := ui.NewSignal(float64(q.Peek().Mbps))
	ui.Watch(func() int { return q.Get().Mbps }, func(v, _ int) { mbps.Set(float64(v)) })
	set := func(n int) {
		next := q.Peek()
		if n >= 1 && n <= 50 && n != next.Mbps {
			next.Mbps = n
			c.Apply(next)
		}
	}
	step := func(delta int, label, sign string) {
		ui.ButtonBase().Label(label).Disabled(func() bool { n := int(mbps.Get()) + delta; return n < 1 || n > 50 }).
			Style(s.Width(28), s.Height(28), s.Radius(8), s.Background(track), s.Hover(s.Background(accent.Alpha(.16))),
				s.TextColor(accent), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer)).
			OnClick(func() { set(int(mbps.Peek()) + delta) }).Children(func() { ui.Text(sign).Style(s.FontSize(16)) })
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text("码率上限").Style(label)
		step(-1, "降低码率", "−")
		dragging := false
		slider := ui.SliderBase(mbps, 1., 50., ui.SliderOptions{Step: 1}).Label("码率滑块").Style(s.Height(30), s.Grow(1), s.MinWidth(0), s.Padding(0, 7), s.Cursor(s.CursorPointer))
		slider.Draw(func(p *ui.Painter, r ui.Rect) {
			x := r.X + 7 + (r.W-14)*float32((mbps.Peek()-1)/49)
			y := r.Y + r.H/2
			p.Fill(ui.Rect{X: r.X + 4, Y: y - 2.5, W: r.W - 8, H: 5}, line, 3)
			p.Fill(ui.Rect{X: r.X + 4, Y: y - 2.5, W: x - r.X - 4, H: 5}, accent, 3)
			p.Fill(ui.Rect{X: x - 7, Y: y - 7, W: 14, H: 14}, accent, 7)
			p.Fill(ui.Rect{X: x - 4, Y: y - 4, W: 8, H: 8}, accentInk, 4)
		})
		ui.Effect(func() { mbps.Get(); slider.Repaint() })
		// 拖动时只更新读数，松手后再写配置、调整编码器。键盘步进立即生效。
		slider.ObserveInput(func(ev ui.InputEvent) {
			switch ev.Kind {
			case ui.InputPointerDown:
				dragging = true
			case ui.InputPointerUp:
				dragging = false
				if ev.Canceled {
					mbps.Set(float64(q.Peek().Mbps))
				} else {
					set(int(mbps.Peek()))
				}
			}
		}).OnChange(func() {
			if !dragging {
				set(int(mbps.Peek()))
			}
		})
		step(1, "提高码率", "＋")
		ui.Text(func() string { return fmt.Sprintf("%d Mbps", int(mbps.Get())) }).Style(s.Width(60), s.FontWeight(s.Semibold), s.FontSize(12.5), s.TextColor(accent), s.TextAlign(s.End))
	})
}

// BuildMobile 是手机端居中的画质弹窗：窄卡片、标题在上、选项铺满整行，
// 适合拇指点按；宽度占屏约八成，不再铺满屏幕。
func (c Panel) BuildMobile(panel ui.Element, close func()) {
	surface := panelSurface
	track := panelTrack
	line := panelLine
	ink := panelInk
	muted := panelMuted
	accent := panelAccent
	accentInk := panelAccentInk
	winW := ui.Current().Size().Peek().Width
	width := min(float32(300), winW-40)
	if width < 200 {
		width = max(winW-24, 180)
	}
	panel.Style(s.Width(width), s.Padding(16), s.Gap(11), s.Radius(18), s.Background(surface), s.BorderWidth(1), s.BorderColor(line),
		s.Shadow(s.BoxShadow{Y: 14, Blur: 36, Color: panelShadow}))
	q := ui.NewMemo(c.Quality)
	title := "默认画质"
	if c.Session {
		title = "会话画质"
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9)).Children(func() {
		ui.Box().Style(s.Width(32), s.Height(32), s.Align(s.Center), s.Justify(s.Center), s.Radius(10), s.Background(track), s.NoShrink(true)).Children(func() {
			ui.Icon(controlIcon).Style(s.FontSize(18), s.TextColor(accent))
		})
		ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(ink))
			ui.Text(func() string {
				if !c.Session {
					return "未单独调整画质时使用"
				}
				if codec := q.Get().Codec; codec != c.Active {
					return "下次连接使用 " + codec.String()
				}
				return "仅保存到当前设备，下次生效"
			}).Style(s.FontSize(11.5), s.TextColor(muted), s.MaxLines(1))
		})
		ui.ButtonBase().Label("关闭画质").Style(s.Width(28), s.Height(28), s.Radius(9), s.Align(s.Center), s.Justify(s.Center),
			s.Background(track), s.TextColor(muted), s.Cursor(s.CursorPointer), s.Hover(s.Background(accent.Alpha(.12)), s.TextColor(accent))).
			OnClick(close).Children(func() {
			ui.Text("✕").Style(s.FontSize(12), s.FontWeight(s.Semibold))
		})
	})
	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(line))
	group := func(label string, body func()) {
		ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
			ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(muted))
			ui.Row().Style(s.Width(s.Fill), s.Gap(3), s.Padding(3), s.Radius(11), s.Background(track)).Children(body)
		})
	}
	button := func(text string, match func(remote.Quality) bool, update func(*remote.Quality)) {
		ui.ButtonBase().Label(text).Checked(func() bool { return match(q.Get()) }).Style(s.Grow(1), s.Width(0), s.Height(36),
			s.MinWidth(34), s.Radius(8), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.FontSize(13),
			s.FontWeight(s.Medium), s.TextColor(ink), s.Hover(s.Background(accent.Alpha(.10))),
			s.Checked(s.Background(accent), s.TextColor(accentInk), s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: accent.Alpha(.35)}))).
			OnClick(func() {
				next := q.Peek()
				if !match(next) {
					update(&next)
					c.Apply(next)
				}
			}).Children(func() { ui.Text(text).Style(s.MaxLines(1)) })
	}
	group("视频编码", func() {
		for _, codec := range remote.Codecs {
			button(codec.String(), func(q remote.Quality) bool { return q.Codec == codec }, func(q *remote.Quality) { q.Codec = codec })
		}
	})
	group("分辨率上限", func() {
		for _, size := range remote.Resolutions {
			button(size.Label, func(q remote.Quality) bool { return q.Height == size.Height }, func(q *remote.Quality) { q.Width, q.Height = size.Width, size.Height })
		}
	})
	group("帧率 FPS", func() {
		for _, fps := range remote.FrameRates {
			button(strconv.Itoa(fps), func(q remote.Quality) bool { return q.FPS == fps }, func(q *remote.Quality) { q.FPS = fps })
		}
	})
	mbps := ui.NewSignal(float64(q.Peek().Mbps))
	ui.Watch(func() int { return q.Get().Mbps }, func(v, _ int) { mbps.Set(float64(v)) })
	set := func(n int) {
		next := q.Peek()
		if n >= 1 && n <= 50 && n != next.Mbps {
			next.Mbps = n
			c.Apply(next)
		}
	}
	step := func(delta int, label, sign string) {
		ui.ButtonBase().Label(label).Disabled(func() bool { n := int(mbps.Get()) + delta; return n < 1 || n > 50 }).
			Style(s.Width(34), s.Height(34), s.Radius(9), s.Background(track), s.Hover(s.Background(accent.Alpha(.16))),
				s.TextColor(accent), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true)).
			OnClick(func() { set(int(mbps.Peek()) + delta) }).Children(func() { ui.Text(sign).Style(s.FontSize(16)) })
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text("码率上限").Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(muted))
			ui.Spacer()
			ui.Text(func() string { return fmt.Sprintf("%d Mbps", int(mbps.Get())) }).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(accent))
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			step(-1, "降低码率", "−")
			dragging := false
			slider := ui.SliderBase(mbps, 1., 50., ui.SliderOptions{Step: 1}).Label("码率滑块").Style(s.Height(32), s.Grow(1), s.MinWidth(0), s.Padding(0, 7), s.Cursor(s.CursorPointer))
			slider.Draw(func(p *ui.Painter, r ui.Rect) {
				x := r.X + 7 + (r.W-14)*float32((mbps.Peek()-1)/49)
				y := r.Y + r.H/2
				p.Fill(ui.Rect{X: r.X + 4, Y: y - 2.5, W: r.W - 8, H: 5}, line, 3)
				p.Fill(ui.Rect{X: r.X + 4, Y: y - 2.5, W: x - r.X - 4, H: 5}, accent, 3)
				p.Fill(ui.Rect{X: x - 7, Y: y - 7, W: 14, H: 14}, accent, 7)
				p.Fill(ui.Rect{X: x - 4, Y: y - 4, W: 8, H: 8}, accentInk, 4)
			})
			ui.Effect(func() { mbps.Get(); slider.Repaint() })
			slider.ObserveInput(func(ev ui.InputEvent) {
				switch ev.Kind {
				case ui.InputPointerDown:
					dragging = true
				case ui.InputPointerUp:
					dragging = false
					if ev.Canceled {
						mbps.Set(float64(q.Peek().Mbps))
					} else {
						set(int(mbps.Peek()))
					}
				}
			}).OnChange(func() {
				if !dragging {
					set(int(mbps.Peek()))
				}
			})
			step(1, "提高码率", "＋")
		})
	})
}
