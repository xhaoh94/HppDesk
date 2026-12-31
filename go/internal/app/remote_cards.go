package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/core"
	"hppet/internal/remote"
)

type cardData struct {
	key, name, ip, source, state, action, platform string
	at                                             int64
	current, disabled                              bool
	first                                          bool
	peer                                           remote.Peer
	visit                                          recentVisit
}

func sessionBusy(ev remote.Event) bool { return ev.State != "" && ev.State != "listening" }

func routeName(cost string) string {
	cost = strings.ToLower(strings.TrimSpace(cost))
	switch {
	case strings.Contains(cost, "relay"):
		return "中继"
	case cost == "p2p":
		return "直连"
	default:
		return "组网"
	}
}

func sessionRoute(peers []core.PeerInfo, target remote.Peer, lan remote.LAN) string {
	if lan.Prefix.IsValid() {
		return "局域网直连"
	}
	for _, p := range peers {
		if p.ID == target.ID && remote.IPv4(p.IPv4) == target.IP {
			if name := routeName(p.Cost); name != "组网" {
				return name
			}
		}
	}
	return "路径未知"
}

func remoteRoute(p core.PeerInfo) string {
	route := routeName(p.Cost)
	if latency := remote.FormatLatencyValue(p.LatMs); latency != "" {
		route += " · " + latency
	}
	return route
}

func (a *App) cardState(d cardData, ev remote.Event) cardData {
	r := a.remote
	d.platform = r.devices.Get()[d.key].Platform
	if d.current {
		if platform := r.platforms.Get()[d.ip]; platform != "" {
			d.platform = platform
		}
		if d.state == "" {
			d.state = r.availability.Get()[d.ip]
		}
	}
	if d.state == "" {
		d.state = "待检测"
		if r.checking.Get() {
			d.state = "检测中"
		}
	}
	switch d.state {
	case "可解锁":
		d.state = "桌面已锁"
		// 安卓控制端也支持锁屏解锁：连接后弹出系统账户密码表单，
		// 解锁成功再自动继续建立远程会话。
		if !d.disabled {
			d.action = "解锁"
		}
	case "使用中", "桌面已锁":
		d.disabled = true
	}
	if view := viewFor(r.views.Get(), d.key); view != nil {
		d.action = "切换"
		d.disabled = false
		switch view.status.Get().State {
		case "viewing":
			d.state = "已连接"
		case "password":
			d.state = "待验证"
		default:
			d.state = "连接中"
		}
		return d
	}
	if sessionBusy(ev) {
		d.disabled = true
		if ev.Peer.IP == d.ip && (d.current || r.deviceKey == d.key) {
			switch ev.State {
			case "viewing":
				d.state = "已连接"
			case "sharing":
				d.state = "共享中"
			case "password":
				d.state = "待验证"
			default:
				d.state = "连接中"
			}
		}
	}
	return d
}

func (a *App) connectCard(d cardData) {
	if d.disabled {
		return
	}
	if v := viewFor(a.remote.views.Peek(), d.key); v != nil {
		v.worker.Send(remote.Command{Op: "focus"})
		return
	}
	if d.visit.at > 0 {
		a.connectRemoteIP(d.ip, &d.visit)
	} else {
		a.startRemote(d.peer)
	}
}

var (
	devicePanelStyle = s.Of(remotePanel, s.Radius(16), s.BorderColor(remoteLine), s.Shadow(s.BoxShadow{Y: 4, Blur: 16, Color: remoteShadow}))
	// 右侧“...”按钮本身有 20 DIP 的点击区、可见点阵比盒边内缩约 4 DIP，
	// 因此右内边距比左侧图标边距小 4 DIP，视觉上左右留白对称。
	desktopRowStyle = s.Of(s.Width(s.Fill), s.Height(62), s.Position(s.Relative), s.Align(s.Center), s.Padding(0, 10, 0, 14), s.Gap(6),
		s.Hover(s.Background(remoteBlue.Alpha(.03))))
	mobileDeviceRowStyle = s.Of(s.Width(s.Fill), s.Height(64), s.Position(s.Relative), s.Align(s.Center), s.Padding(0, 10, 0, 14), s.Gap(6),
		s.Hover(s.Background(remoteBlue.Alpha(.03))))
	connectStyle = s.Of(btnBaseStyle, s.Height(30), s.Width(58), s.Padding(0), s.Radius(9), s.FontSize(12.5), s.FontWeight(s.Semibold),
		s.Background(remoteBlue), s.TextColor(s.Hex("#ffffff")), s.Hover(s.Background(remoteBlueHover)), s.Disabled(s.Background(remoteBlue.Alpha(.42))))
	desktopConnectStyle = s.Of(btnBaseStyle, s.Height(32), s.Width(60), s.Padding(0), s.Radius(10), s.FontSize(13), s.FontWeight(s.Semibold),
		s.Background(remoteBlue), s.TextColor(s.Hex("#ffffff")), s.Hover(s.Background(remoteBlueHover)), s.Disabled(s.Background(remoteBlue.Alpha(.42))))
	deviceMenuTriggerStyle = s.Of(s.Width(20), s.Height(30), s.Radius(7), s.Align(s.Center), s.Justify(s.Center),
		s.Cursor(s.CursorPointer), s.TextColor(remoteMuted), s.Shrink(0),
		s.Hover(s.Background(remoteBlue.Alpha(.10)), s.TextColor(remoteBlue)))
	iconMore = icon(`<path d="M5 12h.01M12 12h.01M19 12h.01" stroke-width="3.2"/>`)
)

// deviceList 把设备行收在一张白底列表卡片里，行间用分割线隔开（首行除外）。
// 桌面端是横向信息行，移动端是设计稿中的单行紧凑卡片。
func (a *App) deviceList(width float32, cards *ui.Memo[[]cardData], mobile bool) {
	ui.Column().Style(devicePanelStyle).Children(func() {
		ui.ForStore(cards, func(d cardData) string { return d.key }, func(item *ui.Store[cardData]) {
			ui.Show(func() bool { return !item.Get().first }, func() {
				ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(remoteLine))
			})
			switch {
			case mobile:
				a.mobileDeviceRow(item)
			case width >= 400:
				a.desktopDeviceRow(item, 0)
			case width >= 320:
				a.desktopDeviceRow(item, 1)
			default:
				// 极窄桌面列：收起路由列，把宽度留给设备名与地址。
				a.desktopDeviceRow(item, 2)
			}
		})
	})
}

// desktopDeviceRow 是桌面端设备行：平台图标、名称与状态点、平台名与 IP、
// 路由与延迟、连接按钮及悬浮显示的操作菜单。density 用于收窄桌面列：
// 1 收紧间距与字号，2 进一步隐藏路由列。
func (a *App) desktopDeviceRow(item *ui.Store[cardData], density int) {
	d := item.Peek()
	platform := item.Select(func(v *cardData) string { return v.platform })
	state := item.Select(func(v *cardData) string { return v.state })
	disabled := item.Select(func(v *cardData) bool { return v.disabled })
	action := item.Select(func(v *cardData) string { return v.action })
	source := item.Select(func(v *cardData) string { return v.source })
	connect := func() { a.connectCard(item.Peek()) }
	rowStyle := desktopRowStyle
	if density > 0 {
		rowStyle = s.Of(desktopRowStyle, s.Padding(0, 8, 0, 12), s.Gap(4))
	}
	iconSize := float32(40)
	mainGap := float32(12)
	nameSize := float32(15.5)
	subGap := float32(7)
	subSize := float32(13)
	routeWidth := float32(96)
	routeSize, latencySize := float32(13), float32(13.5)
	buttonStyle := desktopConnectStyle
	switch density {
	case 1:
		iconSize, mainGap, nameSize = 36, 8, 15
		subGap, subSize = 5, 12.5
		routeWidth, routeSize, latencySize = 80, 12, 12.5
		buttonStyle = s.Of(desktopConnectStyle, s.Width(54), s.Height(30), s.FontSize(12.5))
	case 2:
		iconSize, mainGap, nameSize = 36, 8, 15
		subGap, subSize = 5, 12.5
		buttonStyle = s.Of(desktopConnectStyle, s.Width(52), s.Height(30), s.FontSize(12.5))
	}
	ui.Row().Group().Style(rowStyle).Children(func() {
		main := ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(mainGap), s.Dynamic(func() s.Attr {
			if disabled.Get() {
				return s.Cursor(s.CursorDefault)
			}
			return s.Cursor(s.CursorPointer)
		})).OnClick(connect)
		main.Children(func() {
			ui.Dynamic(func() { platformTile(platform.Get(), iconSize) })
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Row().Style(s.Gap(5), s.Align(s.Center), s.MinWidth(0)).Children(func() {
					ui.Text(d.name).Style(s.MaxLines(1), s.Shrink(1), s.FontSize(nameSize), s.FontWeight(s.Bold), s.TextColor(remoteInk)).Tooltip(d.name)
					ui.Dynamic(func() { stateDot(state.Get()) })
					ui.Dynamic(func() {
						if text := desktopStateText(state.Get()); text != "" {
							ui.Text(text).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(deviceStateColor(state.Get())), s.MaxLines(1), s.NoShrink(true))
						}
					})
				})
				ui.Row().Style(s.Gap(subGap), s.Align(s.Center), s.MinWidth(0)).Children(func() {
					ui.Text(func() string { name, _, _, _ := devicePlatform(platform.Get()); return name }).Style(s.FontSize(subSize), s.TextColor(remoteMuted), s.NoShrink(true))
					ui.Box().Style(s.Width(1), s.Height(11), s.Background(remoteLine), s.NoShrink(true))
					ui.Text(d.ip).Style(s.FontSize(subSize), s.TextColor(remoteBody), s.FontWeight(s.Medium), s.MaxLines(1), s.Shrink(1))
				})
			})
		})
		if density < 2 {
			ui.Dynamic(func() {
				route, latency := routeLatency(source.Get())
				if route == "" {
					return
				}
				ui.Row().Style(s.Width(routeWidth), s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.Text(route).Style(s.FontSize(routeSize), s.TextColor(remoteMuted), s.MaxLines(1), s.Shrink(1))
					if latency != "" {
						ui.Text(latency).Style(s.FontSize(latencySize), s.FontWeight(s.Bold), s.TextColor(remoteInk), s.MaxLines(1), s.NoShrink(true))
					}
				})
			})
		}
		ui.ButtonBase().Label(func() string { return action.Get() + " " + d.name }).Style(buttonStyle).Disabled(disabled).OnClick(connect).Children(func() {
			ui.Text(action)
		})
		a.deviceMenu(item)
	})
}

// mobileDeviceRow 是移动端设备卡片行：第一行放名称、状态点、路由与延迟，
// 第二行放平台与地址，右侧为连接按钮与设备操作菜单。
func (a *App) mobileDeviceRow(item *ui.Store[cardData]) {
	d := item.Peek()
	platform := item.Select(func(v *cardData) string { return v.platform })
	state := item.Select(func(v *cardData) string { return v.state })
	disabled := item.Select(func(v *cardData) bool { return v.disabled })
	action := item.Select(func(v *cardData) string { return v.action })
	source := item.Select(func(v *cardData) string { return v.source })
	connect := func() { a.connectCard(item.Peek()) }
	ui.Row().Group().Style(mobileDeviceRowStyle).Children(func() {
		main := ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(10), s.Dynamic(func() s.Attr {
			if disabled.Get() {
				return s.Cursor(s.CursorDefault)
			}
			return s.Cursor(s.CursorPointer)
		})).OnClick(connect)
		main.Children(func() {
			ui.Dynamic(func() { platformTile(platform.Get(), 40) })
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(5), s.Align(s.Center), s.MinWidth(0)).Children(func() {
					ui.Text(d.name).Style(s.MaxLines(1), s.Shrink(1), s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(remoteInk)).Tooltip(d.name)
					ui.Dynamic(func() { stateDot(state.Get()) })
					ui.Dynamic(func() {
						route, latency := routeLatency(source.Get())
						if route == "" {
							return
						}
						ui.Text(route).Style(s.FontSize(11.5), s.TextColor(remoteMuted), s.NoShrink(true))
						if latency != "" {
							ui.Text(latency).Style(s.FontSize(11.5), s.FontWeight(s.Bold), s.TextColor(remoteInk), s.NoShrink(true))
						}
					})
				})
				ui.Row().Style(s.Width(s.Fill), s.Gap(5), s.Align(s.Center), s.MinWidth(0)).Children(func() {
					ui.Text(func() string { name, _, _, _ := devicePlatform(platform.Get()); return name }).Style(s.FontSize(11.5), s.TextColor(remoteMuted), s.NoShrink(true))
					ui.Box().Style(s.Width(1), s.Height(10), s.Background(remoteLine), s.NoShrink(true))
					ui.Text(d.ip).Style(s.FontSize(11.5), s.TextColor(remoteBody), s.FontWeight(s.Medium), s.MaxLines(1), s.Shrink(1))
				})
			})
		})
		ui.ButtonBase().Label(func() string { return action.Get() + " " + d.name }).Style(connectStyle).Disabled(disabled).OnClick(connect).Children(func() {
			ui.Text(action)
		})
		a.deviceMenu(item)
	})
}

func isLatencyText(value string) bool {
	return value == "<1ms" || strings.HasSuffix(value, " ms")
}

// routeLatency 把卡片来源（如「直连 · 12 ms」或「配置名 · 直连 · 8 ms」）
// 拆成路由名称与延迟。
func routeLatency(source string) (route, latency string) {
	if source == "" {
		return "", ""
	}
	parts := strings.Split(source, " · ")
	if n := len(parts); n > 1 && isLatencyText(parts[n-1]) {
		latency = parts[n-1]
		parts = parts[:n-1]
	}
	return parts[len(parts)-1], latency
}

func deviceStateColor(state string) s.Color {
	switch state {
	case "可连接", "已连接", "局域网":
		return remoteGreen
	case "不可用", "未在线", "不在局域网", "未连接组网":
		return remoteRed
	case "使用中", "握手失败", "桌面已锁", "共享中":
		return remoteAmber
	case "检测中", "连接中", "待验证":
		return remoteBlue
	}
	return remoteFaint
}

// stateDot 是带浅色光晕的状态圆点，正常在线显示绿点、不可用显示红点。
func stateDot(state string) {
	color := deviceStateColor(state)
	ui.Box().Style(s.Width(12), s.Height(12), s.Radius(6), s.Background(color.Alpha(.22)), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).
		Tooltip(state).Children(func() {
		ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(color))
	})
}

func desktopStateText(state string) string {
	switch state {
	case "可连接", "不可用", "未在线", "局域网":
		return ""
	default:
		return state
	}
}

func (a *App) deviceMenu(item *ui.Store[cardData]) {
	open := ui.NewSignal(false)
	d := item.Peek()
	trigger := ui.ButtonBase().Label("设备操作 " + d.name).Style(deviceMenuTriggerStyle).OnClick(func() { open.Set(!open.Peek()) })
	trigger.Children(func() { ui.Icon(iconMore).Style(s.FontSize(16)) })
	ui.Popover(trigger, open, func(panel ui.Element) {
		panel.Style(s.Width(196), s.Padding(4, 6), s.Gap(1), s.Radius(11), s.Background(cPanel), s.BorderColor(remoteLine))
		itemStyle := s.Of(btnGhostStyle, s.Width(s.Fill), s.Height(28), s.Padding(0, 6), s.Gap(7), s.Justify(s.Start), s.FontSize(12.5))
		sep := func() {
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Margin(2, 0), s.Background(remoteLine))
		}
		btn("复制 IP", iconCopy, itemStyle).OnClick(func() { ui.Current().Clipboard().SetText(d.ip); open.Set(false); a.notify("地址已复制") })
		ui.Show(func() bool { return !a.isAndroid() && item.Get().platform != "android" }, func() {
			btn("传输文件", iconFolderOpen, itemStyle).OnClick(func() {
				cur := item.Get()
				open.Set(false)
				a.startFileTransfer(cur)
			})
		})
		sep()
		btn("修改画质", iconSliders, itemStyle).OnClick(func() {
			cur := item.Get()
			open.Set(false)
			a.openDeviceQualityDialog(cur.key, cur.name, cur.platform)
		})
		btn("修改远程密码", iconEdit, itemStyle).OnClick(func() {
			cur := item.Get()
			open.Set(false)
			a.openDevicePasswordDialog(cur.key, cur.name)
		})
		ui.Dynamic(func() {
			cur := item.Get()
			a.systemLoginActions(cur, open, itemStyle)
		})
		ui.Show(func() bool { return item.Get().visit.at > 0 }, func() {
			sep()
			btn("删除最近访问", iconTrash, s.Of(itemStyle, s.TextColor(s.Palette.Danger))).OnClick(func() {
				a.removeRecent(item.Get().key)
				open.Set(false)
			})
		})
	})
}
