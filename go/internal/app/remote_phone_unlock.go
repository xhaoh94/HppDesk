package app

import (
	"bytes"
	"context"
	"strings"
	"time"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
)

// phoneUnlockPrompt 承载安卓控制端在登录阶段收到的系统解锁请求。
type phoneUnlockPrompt struct {
	name           string
	input, message *ui.Signal[string]
	remember       *ui.Signal[bool]
	saved          *ui.Signal[bool]
	busy           *ui.Signal[bool]
	stored         []byte
	choice         chan phoneUnlockChoice
}

type phoneUnlockChoice struct {
	value    []byte
	remember bool
}

func (p *phoneUnlockPrompt) submit(value []byte, remember bool) {
	if p.busy.Peek() {
		return
	}
	if len(value) == 0 {
		p.message.Set("请输入该设备的系统账户密码")
		return
	}
	p.input.Set("")
	p.busy.Set(true)
	p.message.Set("正在等待系统确认解锁…")
	select {
	case p.choice <- phoneUnlockChoice{value: value, remember: remember}:
	default:
		p.busy.Set(false)
	}
}

// phoneUnlock 在已锁定会话的登录阶段向手机界面请求系统账户密码。
// 与桌面控制端相同：先验证访问密码，再验证对方当前桌面的系统账户密码。
func (a *App) phoneUnlock(ctx context.Context, v *phoneViewer, current func() bool, info remote.LoginInfo, post func(func())) ([]byte, bool, bool) {
	if (info.Platform != "linux" && info.Platform != "windows") || info.Account == "" || len(info.Account) > 128 ||
		strings.IndexFunc(info.Account, unicode.IsControl) >= 0 {
		return nil, false, false
	}
	key := a.remote.deviceKey
	stored := info.SystemPassword(key)
	defer clear(stored)
	name := "Linux · " + info.Account
	if info.Platform == "windows" {
		name = "Windows · " + info.Account
	}
	prompt := &phoneUnlockPrompt{
		name: name, input: ui.NewSignal(""),
		message:  ui.NewSignal("桌面已锁定，请输入对方的系统账户密码"),
		remember: ui.NewSignal(false), saved: ui.NewSignal(len(stored) > 0), busy: ui.NewSignal(false),
		stored: stored, choice: make(chan phoneUnlockChoice, 1),
	}
	post(func() {
		if current() {
			v.unlock.Set(prompt)
			v.message.Set("桌面已锁定，请验证对方的系统账户")
		}
	})
	defer func() {
		post(func() {
			prompt.stored = nil
			prompt.input.Set("")
			if v.unlock.Peek() == prompt {
				v.unlock.Set(nil)
			}
		})
	}()
	var choice phoneUnlockChoice
	select {
	case <-ctx.Done():
		return nil, false, false
	case <-time.After(85 * time.Second):
		post(func() { prompt.message.Set("等待系统解锁超时，请重新连接") })
		return nil, false, false
	case choice = <-prompt.choice:
	}
	if len(choice.value) == 0 || len(choice.value) > 512 {
		clear(choice.value)
		return nil, false, false
	}
	return choice.value, choice.remember, true
}

// phoneUnlockForm 显示在手机连接页的密码表单位置。
func (a *App) phoneUnlockForm(p *phoneUnlockPrompt) {
	ui.Text("验证系统账户").Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(phoneLoginInk))
	ui.Text(p.name).Style(s.FontSize(12.5), s.TextColor(phoneLoginMuted), s.MarginTop(4), s.MaxLines(1)).Tooltip(p.name)
	ui.Dynamic(func() {
		ui.Text(p.message.Get()).Style(s.FontSize(12.5), s.TextColor(phoneLoginMuted), s.MarginTop(4), s.MaxLines(2))
	})
	ui.Dynamic(func() {
		if p.busy.Get() {
			ui.Text("正在等待系统确认解锁…").Style(s.FontSize(12.5), s.TextColor(phoneLoginAccent), s.MarginTop(12))
			return
		}
		if p.saved.Get() {
			btn("一键解锁系统", nil, s.Of(
				btnPrimaryStyle, s.Width(s.Fill), s.Height(52), s.MarginTop(12), s.Radius(14),
			)).OnClick(func() { p.submit(bytes.Clone(p.stored), false) })
			btn("改用其他密码", nil, s.Of(
				btnOutlineStyle, s.Width(s.Fill), s.Height(44), s.MarginTop(8), s.Radius(14),
			)).OnClick(func() {
				p.saved.Set(false)
				p.message.Set("请输入该设备的系统账户密码")
			})
			return
		}
		ui.Row().Style(
			s.Width(s.Fill), s.Height(52), s.Radius(14), s.Align(s.Center), s.Gap(10),
			s.Padding(0, 8, 0, 14), s.MarginTop(12),
			s.Background(phoneLoginFieldBg), s.BorderWidth(1), s.BorderColor(phoneLoginFieldLine),
			s.FocusWithin(s.BorderColor(phoneLoginAccent), s.Background(s.Palette.Surface)),
		).Children(func() {
			ui.Icon(iconLock).Style(s.FontSize(19), s.TextColor(phoneLoginMuted), s.NoShrink(true))
			field := inputSignal(p.input, "该设备的系统账户密码")
			field.Password(func() bool { return true })
			field.OnSubmit(func() { p.submit([]byte(p.input.Peek()), p.remember.Peek()) })
			field.Style(
				s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Height(46), s.Padding(0),
				s.FontSize(14.5), s.TextColor(phoneLoginInk), s.PlaceholderColor(phoneLoginMuted),
				s.BorderWidth(0), s.Background(s.Transparent),
			)
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.MarginTop(10)).Children(func() {
			ui.Switch(p.remember, "").Label("在本机保存系统密码")
			ui.Text("在本机保存系统密码").Style(s.FontSize(12.5), s.TextColor(phoneLoginMuted))
		})
		btn("验证并解锁系统", nil, s.Of(
			btnPrimaryStyle, s.Width(s.Fill), s.Height(52), s.MarginTop(12), s.Radius(14),
		)).OnClick(func() { p.submit([]byte(p.input.Peek()), p.remember.Peek()) })
	})
	btn("取消连接", nil, s.Of(
		btnOutlineStyle, s.Width(s.Fill), s.Height(46), s.MarginTop(10), s.Radius(14),
	)).OnClick(a.resetRemote)
}
