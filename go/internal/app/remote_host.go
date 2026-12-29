package app

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
)

// hostOverview 渲染本机访问页签。本机信息卡片已移除，远程访问开关作为
// 第一项设置放在远程访问卡片内。
func (a *App) hostOverview() {
	a.remoteSettings()
}

// hostAddressCard 是桌面端右列固定在本机 IP 直连卡片上方的独立卡片：
// 显示当前被控监听地址，位置与左侧设备/设置列表顶端对齐。
// width 是右列宽度，用于按可用空间自适应地址字号，保证完整显示。
func (a *App) hostAddressCard(width float32) {
	r := a.remote
	ui.Dynamic(func() {
		state := r.status.Get().State
		if state != "listening" && state != "sharing" {
			return
		}
		shared := r.selected.Get()
		mode, ip := "组网地址", r.local
		var lans []remote.LAN
		options := make([]string, 0, 8)
		groupIP := ""
		for _, p := range a.Peers.Peek() {
			if isLocalPeer(p) {
				groupIP = remote.IPv4(p.IPv4)
				break
			}
		}
		selectable := false
		if r.lan.Enabled() {
			mode = "本机地址"
			if r.lan.All {
				lans = r.adapters.Get()
				if len(lans) == 0 {
					lans = a.localLANs()
				}
				if groupIP != "" {
					options = append(options, groupIP)
				}
				for _, l := range lans {
					if v := l.IP(); v != "" && !slices.Contains(options, v) {
						options = append(options, v)
					}
				}
				if shared != "" && !slices.Contains(options, shared) {
					options = append(options, shared)
				}
				if slices.Contains(options, shared) {
					ip, selectable = shared, true
					if groupIP != "" && shared == groupIP {
						mode = "组网地址"
					}
				} else if len(options) > 0 {
					ip = options[0]
				}
			}
		}
		if ip == "" {
			return
		}
		// 本机地址文本框宽度：右列宽度减卡片内边距、复制按钮与间距。
		fieldWidth := width - 16*2 - 38 - 8
		fit := func(value string, reserve float32) float32 {
			const base, minimum = float32(16.5), float32(10.5)
			if fieldWidth <= 0 {
				return base
			}
			avail := fieldWidth - reserve
			if avail <= 0 {
				return minimum
			}
			measured := ui.ShapeText(value, s.Of(s.FontSize(base), s.FontWeight(s.Semibold)), 0).Width
			if measured <= avail || measured <= 0 {
				return base
			}
			return max(minimum, base*avail/measured)
		}
		ui.Column().Style(devicePanelStyle, s.Padding(16), s.Gap(10)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Box().Style(ipTileStyle).Children(func() {
					ui.Icon(iconNetwork).Style(s.FontSize(18), s.TextColor(remoteBlue))
				})
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
					ui.Text(mode).Style(s.FontSize(15.5), s.FontWeight(s.Bold), s.TextColor(remoteInk))
					ui.Text("其他设备可通过此地址远程访问").Style(s.FontSize(12), s.TextColor(remoteMuted), s.MaxLines(1))
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				if selectable {
					ui.SelectNamed(r.selected, func() []string { return options }, func(v string) string { return v }).Label("选择本机地址").Style(s.Of(
						s.Grow(1), s.MinWidth(0), s.Height(38), s.Padding(0, 12), s.Radius(10),
						s.Background(remoteField), s.BorderWidth(1), s.BorderColor(remoteLine),
						s.TextColor(remoteInk), s.FontWeight(s.Semibold),
						s.FontSize(func() float32 {
							v := r.selected.Get()
							if !slices.Contains(options, v) {
								v = ip
							}
							return fit(v, 46)
						}),
					))
				} else {
					ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(38), s.Padding(0, 12), s.Radius(10), s.Align(s.Center), s.Justify(s.Start),
						s.Background(remoteField), s.BorderWidth(1), s.BorderColor(remoteLine)).Children(func() {
						ui.Text(ip).Style(s.Width(s.Fill), s.FontSize(fit(ip, 24)), s.FontWeight(s.Semibold), s.TextColor(remoteInk), s.MaxLines(1), s.Shrink(1))
					})
				}
				iconBtn(iconCopy, "复制地址", s.Of(btnOutlineStyle, s.Width(38), s.Height(38), s.Padding(0), s.Radius(10), s.BorderColor(remoteLine)), func() {
					ui.Current().Clipboard().SetText(ip)
					a.notify("地址已复制")
				})
			})
		})
	})
}
