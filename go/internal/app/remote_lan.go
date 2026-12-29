package app

import (
	"errors"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
)

func (a *App) localLANs() []remote.LAN {
	local := ""
	for _, p := range a.Peers.Peek() {
		if isLocalPeer(p) {
			local = remote.IPv4(p.IPv4)
			break
		}
	}
	if a.isAndroid() {
		return phoneLANs()
	}
	return remote.LANs(local)
}

func (a *App) refreshLAN() {
	r := a.remote
	list := a.localLANs()
	if len(list) > 0 && !slices.ContainsFunc(list, func(l remote.LAN) bool { return l.IP() == r.selected.Peek() }) {
		r.selected.Set(list[0].IP())
	}
	r.adapters.Set(list)
}

// primaryLANIP 返回当前首选局域网网卡地址，用于监听全部局域网时展示地址。
func (a *App) primaryLANIP() string {
	if list := a.localLANs(); len(list) > 0 {
		return list[0].IP()
	}
	return ""
}

// 手动输入先匹配组网成员。重连时还要核对访问记录，避免相同地址指向另一个网络。
func (a *App) resolveRemoteIP(ip string, visit *recentVisit) (remote.Peer, remote.LAN, error) {
	if ip == "" || remote.IPv4(ip) != ip {
		return remote.Peer{}, remote.LAN{}, errors.New("请输入有效的 IPv4 地址")
	}
	if visit != nil && visit.profile != "" && a.runningProfileID() != visit.profile {
		return remote.Peer{}, remote.LAN{}, errors.New("请先连接原组网")
	}
	for _, p := range a.Peers.Peek() {
		if remote.IPv4(p.IPv4) != ip {
			continue
		}
		if isLocalPeer(p) {
			return remote.Peer{}, remote.LAN{}, errors.New("不能连接本机")
		}
		if visit != nil && visit.profile == "" {
			break // 局域网记录只使用原来的访问方式。
		}
		peer := remotePeer(p)
		if visit != nil && visit.name != peer.Name {
			continue
		}
		if local, _ := a.remoteDevices(); local == "" {
			return remote.Peer{}, remote.LAN{}, errors.New("请先连接启用加密和虚拟网卡的组网")
		}
		return peer, remote.LAN{}, nil
	}
	if visit != nil && visit.profile != "" {
		return remote.Peer{}, remote.LAN{}, errors.New("设备未在线")
	}
	r := a.remote
	list := r.adapters.Peek()
	l, ok := remote.MatchLAN(list, ip)
	if !ok {
		return remote.Peer{}, remote.LAN{}, errors.New("地址不在当前组网或局域网内")
	}
	// 两张网卡具有相同路由时，优先使用用户选择的网卡。
	for _, adapter := range list {
		if adapter.IP() == r.selected.Peek() && adapter.Prefix.Bits() == l.Prefix.Bits() && adapter.Allows(ip) {
			l = adapter
			break
		}
	}
	return remote.Peer{IP: ip, ID: "lan", Name: "局域网设备"}, l, nil
}

func (a *App) connectRemoteIP(ip string, visit *recentVisit) {
	r := a.remote
	if state := r.status.Peek().State; state != "" && state != "listening" {
		return
	}
	a.refreshLAN()
	peer, lan, err := a.resolveRemoteIP(strings.TrimSpace(ip), visit)
	if err != nil {
		a.Toast.Set(err.Error())
		return
	}
	if lan.Prefix.IsValid() {
		r.selected.Set(lan.IP())
		a.launchRemote(peer, lan.IP(), nil, lan)
		return
	}
	a.startRemote(peer)
}

var (
	ipTileStyle = s.Of(s.Width(34), s.Height(34), s.Radius(10), s.Background(remoteTint),
		s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true))
	ipInputStyle = s.Of(s.Width(s.Fill), s.Height(36), s.Padding(0, 10), s.Gap(7), s.Align(s.Center), s.Radius(10),
		s.Background(remoteField), s.BorderWidth(1), s.BorderColor(remoteLine))
	ipFieldStyle = s.Of(s.Width(s.Fill), s.Padding(0), s.MinHeight(0), s.BorderWidth(0), s.Background(s.Transparent),
		s.FontSize(13.5), s.TextColor(remoteInk))
	ipButtonStyle = s.Of(btnBaseStyle, s.Width(s.Fill), s.Height(36), s.Radius(10), s.FontSize(14), s.FontWeight(s.Semibold),
		s.Background(remoteBlue), s.TextColor(s.Hex("#ffffff")), s.Hover(s.Background(remoteBlueHover)), s.Disabled(s.Background(remoteBlue.Alpha(.45))))
)

// ipCardHeader 是两张 IP 直连卡片共用的标题行：地球底板、标题与说明。
func (a *App) ipCardHeader() {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Box().Style(ipTileStyle).Children(func() {
			ui.Icon(iconGlobe).Style(s.FontSize(18), s.TextColor(remoteBlue))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Text("IP 直连").Style(s.FontSize(15.5), s.FontWeight(s.Bold), s.TextColor(remoteInk))
			ui.Text("组网或局域网 IPv4 地址").Style(s.FontSize(12), s.TextColor(remoteMuted), s.MaxLines(1))
		})
	})
}

// ipConnectButton 是全宽的蓝色「连接」按钮，禁用条件为会话音视频占用中。
func (a *App) ipConnectButton(submit func(), style s.Attr) {
	ui.ButtonBase().Label("IP 直连连接").Style(s.Of(ipButtonStyle, style)).
		Disabled(func() bool { return sessionBusy(a.remote.status.Get()) }).OnClick(submit).Children(func() {
		ui.Text("连接")
	})
}

// desktopIPCard 是桌面端右列的 IP 直连卡片：标题、说明、输入框与全宽连接按钮。
// 卡片较窄时隐藏开关文字标签、收紧内边距，保证副标题与输入框完整显示。
func (a *App) desktopIPCard(width float32) {
	r := a.remote
	submit := func() { a.connectRemoteIP(r.address.Peek(), nil) }
	narrow := width < 286
	card := s.Of(devicePanelStyle, s.Padding(16), s.Gap(12))
	if narrow {
		card = s.Of(devicePanelStyle, s.Padding(14), s.Gap(10))
	}
	ui.Column().Style(card).Children(func() {
		a.ipCardHeader()
		ui.Text("输入地址直接连接，适合临时连接未加入组网的设备。").Style(s.FontSize(13.5), s.TextColor(remoteMuted), s.LineHeight(1.5))
		ui.Row().Style(ipInputStyle, s.Height(34)).Children(func() {
			ui.Icon(iconCode).Style(s.FontSize(14), s.TextColor(remoteFaint), s.NoShrink(true))
			ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				field := inputSignal(r.address, "例如 10.144.0.20")
				field.OnSubmit(submit)
				field.Style(ipFieldStyle)
			})
		})
		a.ipConnectButton(submit, s.Of())
	})
}

// mobileIPCard 是设计图中的手机端 IP 直连卡片：标题、输入框与全宽连接按钮纵向排列。
func (a *App) mobileIPCard() {
	r := a.remote
	submit := func() { a.connectRemoteIP(r.address.Peek(), nil) }
	ui.Column().Style(devicePanelStyle, s.Padding(14), s.Gap(10)).Children(func() {
		a.ipCardHeader()
		ui.Row().Style(ipInputStyle, s.Height(40), s.Padding(0, 11)).Children(func() {
			ui.Icon(iconCode).Style(s.FontSize(15), s.TextColor(remoteFaint), s.NoShrink(true))
			ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				field := inputSignal(r.address, "例如 10.144.0.20")
				field.OnSubmit(submit)
				field.Style(ipFieldStyle, s.FontSize(14))
			})
		})
		a.ipConnectButton(submit, s.Of(s.Height(40), s.Radius(11)))
	})
}
