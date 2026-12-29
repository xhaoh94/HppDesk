package app

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
	"hppet/internal/remote/qualityui"
)

type deviceTab int

const (
	networkDevices deviceTab = iota
	recentDevices
	localAccess
)

var remotePanel = s.Of(s.Width(s.Fill), s.Radius(16), s.Background(s.Palette.Surface),
	s.BorderWidth(1), s.BorderColor(remoteLine), s.Overflow(s.Clip))

// 只在进入远程页或退出手机查看器时选默认页签。刷新、调整窗口和更新记录不改变用户的选择。
func (a *App) watchRemotePage() {
	r := a.remote
	ui.Watch(func() bool { return a.Tab.Get() == remoteTab && r.phone.Get() == nil }, func(visible, _ bool) {
		if !visible {
			r.checkAfterFetch = false
			return
		}
		if len(recentVisits(r.recent.Peek())) > 0 {
			r.deviceTab.Set(recentDevices)
		} else if !a.Running.Peek() {
			r.deviceTab.Set(localAccess)
		} else {
			r.deviceTab.Set(networkDevices)
		}
		a.refreshLAN()
		a.checkRemote(true)
	})
}

func (a *App) remotePage() {
	c := ui.Current()
	winW := c.Size().Get().Width
	// 桌面端布局固定，不因窗口宽高切换到移动端布局；仅 Android 使用移动端布局。
	mobile := a.isAndroid() && winW < Breakpoint
	pad := float32(24)
	if mobile {
		pad = 16
	}
	width := winW - pad*2
	if !mobile {
		width -= 196
	}
	width = max(width, 0)
	ui.ScrollView().TrackScroll(a.remote.scroll).Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(remoteCanvas)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(16, pad, 28, pad), s.Gap(12)).Children(func() {
			if mobile {
				a.mobileRemoteBody(width)
			} else {
				a.desktopRemoteBody(width)
			}
		})
	})
}

// mobileRemoteBody 对应移动端设计稿：页头、IP 直连卡片、分段页签、设备列表依次纵向排列。
func (a *App) mobileRemoteBody(width float32) {
	a.remoteHeader(width, true)
	a.sessionBar()
	ui.Show(func() bool { return a.VPNService.Get().UpdateAvailable }, func() {
		ui.Text("请在设置中更新 VPN 服务组件并重新组网，以使用组网远程。").Style(metaStyle)
	})
	a.mobileIPCard()
	a.remoteTabs(width, true, false)
	ui.Dynamic(func() { a.deviceContent(width, true) })
}

// desktopRemoteBody 对应桌面端设计稿：只要侧边栏在左侧，页签与设备列表在左、
// IP 直连卡片固定在右列且与设备列表顶端对齐；窗口再窄也保持两列，仅收窄卡片。
// 只有底部页签（移动端）才把 IP 直连卡片放在顶部。
func (a *App) desktopRemoteBody(width float32) {
	a.remoteHeader(width, false)
	a.sessionBar()
	const gap = float32(16)
	ipWidth := min(float32(360), max(float32(224), width*.38))
	if listWidth := width - ipWidth - gap; listWidth < 250 {
		ipWidth = max(width-gap-250, 180)
	}
	listWidth := width - ipWidth - gap
	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Box().Style(s.Width(listWidth)).Children(func() {
			a.remoteTabs(listWidth, false, true)
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(gap)).Children(func() {
			ui.Column().Style(s.Width(listWidth), s.Shrink(0), s.Gap(12)).Children(func() {
				ui.Dynamic(func() { a.deviceContent(listWidth, false) })
			})
			ui.Column().Style(s.Width(ipWidth), s.Shrink(0), s.Gap(12)).Children(func() {
				a.hostAddressCard(ipWidth)
				a.desktopIPCard(ipWidth)
			})
		})
	})
}

// deviceContent 根据当前页签渲染最近访问、组网设备或本机访问内容。
func (a *App) deviceContent(width float32, mobile bool) {
	switch a.remote.deviceTab.Get() {
	case recentDevices:
		a.recentPanel(width, mobile)
	case localAccess:
		a.hostOverview()
	default:
		a.remoteDevicesPanel(width, mobile)
	}
}

// remoteHeader 渲染「我的设备」标题区：移动端标题旁带连接状态胶囊且工具按钮收成
// 图标；桌面端标题与副标题在左、工具按钮在右。
func (a *App) remoteHeader(width float32, mobile bool) {
	if mobile {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(8), s.MinWidth(0)).Children(func() {
					ui.Text("我的设备").Style(s.FontSize(22), s.FontWeight(s.Bold), s.TextColor(remoteInk), s.MaxLines(1))
					a.connectionPill()
				})
				ui.Text("管理你的远程设备与组网信息").Style(s.FontSize(12.5), s.TextColor(remoteMuted), s.MaxLines(1))
			})
			a.remoteTools(true)
		})
		return
	}
	title := func() {
		ui.Text("我的设备").Style(s.FontSize(22), s.FontWeight(s.Bold), s.TextColor(remoteInk))
		ui.Text("管理你的远程设备与组网信息").Style(s.FontSize(13), s.TextColor(remoteMuted))
	}
	if width < 380 {
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(title)
			a.remoteTools(false)
		})
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(title)
		a.remoteTools(false)
	})
}

var (
	remoteToolStyle = s.Of(btnOutlineStyle, s.Height(34), s.Radius(10), s.Padding(0, 12), s.FontSize(13), s.Gap(7),
		s.Background(s.Palette.Surface), s.TextColor(remoteInk), s.BorderColor(remoteLine),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 4, Color: remoteShadow}))
	remoteIconBtnStyle = s.Of(remoteToolStyle, s.Width(36), s.Height(36), s.Padding(0), s.Radius(11))
)

func (a *App) remoteTools(compact bool) {
	refresh := func() {
		a.refreshLAN()
		a.refreshPeersNow()
		a.checkRemote(true)
	}
	ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Shrink(0)).Children(func() {
		a.qualityPicker(compact)
		if compact {
			iconBtn(iconRefresh, "刷新设备", remoteIconBtnStyle, refresh).Disabled(a.remote.checking)
		} else {
			btn("刷新设备", iconRefresh, remoteToolStyle).OnClick(refresh).Disabled(a.remote.checking)
		}
	})
}

// qualityPicker 是「默认画质」按钮及弹出面板；移动端只保留图标，标签仍用于可达性。
func (a *App) qualityPicker(compact bool) {
	open := ui.NewSignal(false)
	style := remoteToolStyle
	if compact {
		style = remoteIconBtnStyle
	}
	trigger := ui.ButtonBase().Style(style).Label("连接画质").OnClick(func() { open.Set(!open.Peek()) })
	if compact {
		trigger = trigger.Tooltip("默认画质")
	}
	trigger.Children(func() {
		ui.Icon(iconSliders).Style(s.FontSize(15))
		if !compact {
			ui.Text("默认画质")
		}
	})
	// 桌面端与移动端都使用界面居中的弹窗。
	if compact {
		ui.DialogBase(open, func(backdrop, panel ui.Element) {
			backdrop.Style(s.Background(s.RGBA(15, 23, 42, .42)))
			panel.Style(s.Padding(0), s.Background(s.RGBA(0, 0, 0, 0)), s.BorderWidth(0), s.MinWidth(0), s.Align(s.Center), s.Justify(s.Center))
			qualityui.Panel{Quality: a.remote.quality.Get, Apply: a.setDefaultQuality}.BuildMobile(panel, func() { open.Set(false) })
		})
		return
	}
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(15, 23, 42, .42)))
		panel.Style(s.Padding(0), s.Background(s.RGBA(0, 0, 0, 0)), s.BorderWidth(0), s.MinWidth(0))
		qualityui.Panel{Quality: a.remote.quality.Get, Apply: a.setDefaultQuality}.Build(panel)
	})
}

type deviceCounts struct{ online, total int }

// remoteTabs 渲染分段式设备页签：最近（带记录数）、组网（带节点数）、本机。
// 移动端铺满整行并等宽；桌面端贴左，可在右侧显示在线节点统计。
func (a *App) remoteTabs(width float32, mobile, stats bool) {
	r := a.remote
	counts := ui.NewMemoFunc(func() deviceCounts {
		items := a.peerItems()
		avail := r.availability.Get()
		var c deviceCounts
		for _, it := range items {
			if isLocalPeer(it.peer) {
				continue
			}
			ip := remotePeer(it.peer).IP
			if ip == "" {
				continue
			}
			c.total++
			switch avail[ip] {
			case "可连接", "可解锁", "使用中":
				c.online++
			}
		}
		return c
	}, func(x, y deviceCounts) bool { return x == y })
	tab := func(page deviceTab, title, label string, glyph *ui.SVG, badge func() int) {
		selected := func() bool { return r.deviceTab.Get() == page }
		style := s.Of(
			s.Height(28), s.Padding(0, 12), s.Radius(9), s.Gap(6), s.Align(s.Center), s.Justify(s.Center),
			s.FontSize(13), s.FontWeight(s.Medium), s.Cursor(s.CursorPointer),
			s.TextColor(remoteBody), s.Background(s.Transparent), s.Hover(s.TextColor(remoteBlue)),
			s.Checked(s.Background(s.Palette.Surface), s.TextColor(remoteBlue), s.FontWeight(s.Semibold),
				s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(15, 23, 42, .10)})),
		)
		if mobile {
			style = s.Of(style, s.Grow(1), s.MinWidth(0), s.Height(30), s.Padding(0, 4))
		}
		ui.ButtonBase().Label(label).Checked(selected).Style(style).OnClick(func() { r.deviceTab.Set(page) }).Children(func() {
			ui.Icon(glyph).Style(s.FontSize(15), s.NoShrink(true))
			ui.Text(title).Style(s.NoShrink(true))
			if badge != nil {
				ui.Text(func() string { return strconv.Itoa(badge()) }).Style(
					s.MinWidth(18), s.Height(18), s.Padding(0, 5), s.Radius(9), s.FontSize(11), s.FontWeight(s.Medium),
					s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
					s.Dynamic(func() s.Attr {
						if selected() {
							return s.Of(s.Background(remoteBlue.Alpha(.12)), s.TextColor(remoteBlue))
						}
						return s.Of(s.Background(remoteMuted.Alpha(.14)), s.TextColor(remoteBody))
					}),
				)
			}
		})
	}
	recentCount := func() int { return len(recentVisits(r.recent.Get())) }
	networkCount := func() int { return counts.Get().total }
	track := s.Of(s.Padding(4), s.Gap(2), s.Radius(12), s.Background(remoteTrack), s.Shrink(0))
	if mobile {
		track = s.Of(track, s.Width(s.Fill))
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Row().Style(track).Children(func() {
			tab(recentDevices, "最近", "最近访问", iconClock, recentCount)
			tab(networkDevices, "组网", "组网内设备", iconNetwork, networkCount)
			tab(localAccess, "本机", "本机访问", iconMonitor, nil)
		})
		if stats {
			ui.Spacer()
			ui.Show(func() bool { return r.deviceTab.Get() == networkDevices }, func() {
				ui.Dynamic(func() {
					c := counts.Get()
					ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Shrink(0)).Children(func() {
						ui.Text(fmt.Sprintf("%d 在线", c.online)).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(remoteGreenFg), s.NoShrink(true))
						ui.Text("·").Style(s.FontSize(13), s.TextColor(remoteFaint))
						ui.Text(fmt.Sprintf("共 %d 个节点", c.total)).Style(s.FontSize(13), s.TextColor(remoteMuted), s.MaxLines(1), s.NoShrink(true))
					})
				})
			})
		}
	})
}

func (a *App) sessionBar() {
	r := a.remote
	bar := func(label string, focus, close func()) {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9), s.Padding(8, 12), s.Radius(11), s.Background(remoteTint)).Children(func() {
			ui.Icon(iconMonitor).Style(s.TextColor(remoteBlue), s.FontSize(16))
			ui.Text(label).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.FontSize(13), s.TextColor(remoteInk)).Tooltip(label)
			if focus != nil {
				btn("切换", nil, s.Of(btnGhostStyle, btnSmallStyle)).OnClick(focus)
			}
			btn("断开", iconPower, s.Of(btnOutlineStyle, btnSmallStyle)).OnClick(close)
		})
	}
	ui.Dynamic(func() {
		ev := r.status.Get()
		if ev.State == "sharing" {
			label := "共享中 · 仅观看"
			if ev.Control {
				label = "共享中 · 允许控制"
			}
			bar(label+"  ·  "+ev.Peer.IP, nil, func() { a.stopSharing(ev.Request) })
		}
		for _, v := range r.views.Get() {
			ev := v.status.Get()
			label := "正在连接"
			switch ev.State {
			case "password":
				label = "等待验证"
			case "viewing":
				label = "已连接"
			}
			bar(label+"  ·  "+v.target.Name+"  ·  "+v.target.IP,
				func() { v.worker.Send(remote.Command{Op: "focus"}) }, func() { a.closeRemoteView(v) })
		}
	})
}

// 在本次打开列表时确定可连接设备的优先级。连接状态变化只修改状态和操作，避免移动正在点击的条目。
func (a *App) remoteDevicesPanel(width float32, mobile bool) {
	r := a.remote
	initial := r.availability.Peek()
	last := r.recent.Peek()
	search := ui.NewSignal("")
	devices := ui.NewMemoFunc(func() []cardData {
		_ = a.Running.Get()
		_ = a.Status.Get()
		items := a.peerItems()
		local, _ := a.remoteDevices()
		ev := r.status.Get()
		var list []cardData
		for _, it := range items {
			peer := remotePeer(it.peer)
			if isLocalPeer(it.peer) || peer.IP == "" {
				continue
			}
			key := a.recentKey(peer)
			d := cardData{key: key, name: peer.Name, ip: peer.IP, peer: peer, action: "连接", source: remoteRoute(it.peer),
				at: r.recent.Get()[key], current: true, disabled: local == ""}
			if local == "" {
				d.state = "不可用"
			}
			list = append(list, a.cardState(d, ev))
		}
		sort.SliceStable(list, func(i, j int) bool {
			x, y := list[i], list[j]
			if (initial[x.ip] == "可连接") != (initial[y.ip] == "可连接") {
				return initial[x.ip] == "可连接"
			}
			return last[x.key] > last[y.key]
		})
		for i := range list {
			list[i].first = i == 0
		}
		return list
	}, slices.Equal[[]cardData])
	shown := ui.NewMemoFunc(func() []cardData {
		query := strings.ToLower(strings.TrimSpace(search.Get()))
		if query == "" {
			return devices.Get()
		}
		var result []cardData
		for _, d := range devices.Get() {
			if strings.Contains(strings.ToLower(d.name), query) || strings.Contains(d.ip, query) {
				result = append(result, d)
			}
		}
		for i := range result {
			result[i].first = i == 0
		}
		return result
	}, slices.Equal[[]cardData])
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		ui.Show(func() bool { return len(devices.Get()) > 5 || search.Get() != "" }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(36), s.Padding(0, 10), s.Radius(10), s.Gap(8), s.Align(s.Center),
				s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(remoteLine)).Children(func() {
				ui.Icon(iconSearch).Style(s.TextColor(remoteFaint), s.FontSize(15))
				ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					field := inputSignal(search, "搜索设备名称或 IP")
					field.Style(s.Width(s.Fill), s.Padding(0), s.MinHeight(0), s.BorderWidth(0), s.Background(s.Transparent), s.FontSize(13))
				})
				ui.Show(func() bool { return search.Get() != "" }, func() {
					iconBtn(iconClose, "清空搜索", s.Of(btnGhostStyle, btnIconOnly), func() { search.Set("") })
				})
			})
		})
		ui.Show(func() bool { return len(shown.Get()) == 0 }, func() {
			ui.Column().Style(remotePanel).Children(func() { ui.Dynamic(func() { a.remoteEmpty(strings.TrimSpace(search.Get()) != "") }) })
		})
		ui.Show(func() bool { return len(shown.Get()) > 0 }, func() {
			a.deviceList(width, shown, mobile)
		})
		ui.Dynamic(func() {
			if len(shown.Get()) == 0 {
				return
			}
			if local, _ := a.remoteDevices(); local == "" {
				remoteDeviceHint("组网远程需要启用加密和虚拟网卡，并等待本机获得组网 IP。")
			} else if slices.ContainsFunc(shown.Get(), func(d cardData) bool { return d.state == "握手失败" }) {
				remoteDeviceHint("握手失败时请核对双方版本和设备列表。若启用了 QUIC 或 KCP 代理，可在被控端「配置 → 连接代理」中禁用对应输入，重新组网后刷新。")
			}
		})
	})
}

func remoteDeviceHint(text string) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Icon(iconInfo).Style(s.FontSize(14), s.TextColor(remoteBlue), s.NoShrink(true))
		ui.Text(text).Style(metaStyle, s.MinWidth(0), s.Grow(1))
	})
}

func (a *App) remoteEmpty(filtered bool) {
	title, hint := "暂无可连接设备", "在另一台电脑加入同一组网，并在设置中开启组网远程。"
	switch {
	case filtered:
		title, hint = "未找到设备", "请检查设备名称或 IP。"
	case !a.Running.Get():
		hint = "连接组网后可查看其他设备，也可以直接输入局域网 IP。"
	case a.PeersErr.Get() != "":
		title, hint = "设备列表更新失败", a.PeersErr.Get()
	case a.remote.checking.Get():
		title, hint = "正在查找设备", "正在更新组网设备列表。"
	}
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(20, 16), s.Gap(8)).Children(func() {
		deviceIcon(true)
		ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(remoteInk))
		ui.Text(hint).Style(metaStyle, s.Width(s.Fill), s.TextAlign(s.Center))
		if !filtered && !a.Running.Get() {
			btn("前往组网", iconArrowRight, btnOutlineStyle).OnClick(func() { a.switchTab(overviewTab) })
		}
	})
}

func deviceIcon(active bool) {
	fg, bg := remoteFaint, remoteTrack
	if active {
		fg, bg = remoteBlue, remoteBlue.Alpha(0.11)
	}
	ui.Box().Style(s.Width(40), s.Height(40), s.Radius(12), s.Background(bg), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
		ui.Icon(iconMonitor).Style(s.FontSize(20), s.TextColor(fg))
	})
}
