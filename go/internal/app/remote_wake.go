package app

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
)

type remoteWakeEditor struct {
	key, name      string
	mac, ip, relay *ui.Signal[string]
	busy           *ui.Signal[bool]
	message        *ui.Signal[string]
}

func (a *App) openWakeDialog(key, name string) {
	if key == "" {
		return
	}
	prefs := a.remote.devices.Peek()[key]
	a.remote.wakeEdit.Set(&remoteWakeEditor{
		key: key, name: name,
		mac: ui.NewSignal(prefs.WakeMAC), ip: ui.NewSignal(prefs.WakeIP), relay: ui.NewSignal(prefs.WakeRelayIP),
		busy: ui.NewSignal(false), message: ui.NewSignal(""),
	})
}

func (a *App) closeWakeDialog(edit *remoteWakeEditor) {
	if edit == nil || a.remote.wakeEdit.Peek() != edit {
		return
	}
	edit.message.Set("")
	a.remote.wakeEdit.Set(nil)
}

// setDeviceWakeConfig 保存手动或自动取得的唤醒配置。
func (a *App) setDeviceWakeConfig(key, mac, ip, relay string) {
	if key == "" {
		return
	}
	r := a.remote
	value := r.devices.Peek()[key]
	if value.WakeMAC == mac && value.WakeIP == ip && value.WakeRelayIP == relay {
		return
	}
	value.WakeMAC, value.WakeIP, value.WakeRelayIP = mac, ip, relay
	devices := maps.Clone(r.devices.Peek())
	if devices == nil {
		devices = make(map[string]remote.DevicePrefs)
	}
	devices[key] = value
	old := a.Store.Settings.RemoteDevices
	a.Store.Settings.RemoteDevices = devices
	if err := a.Store.SaveSettings(); err != nil {
		a.Store.Settings.RemoteDevices = old
		return
	}
	r.devices.Set(devices)
}

// setDeviceWake 在被控端上报网卡信息后自动填写空白的目标，已有地址不覆盖。
func (a *App) setDeviceWake(key string, adapters []remote.WakeAdapter) {
	if key == "" || len(adapters) == 0 {
		return
	}
	value := a.remote.devices.Peek()[key]
	if value.WakeMAC != "" {
		return
	}
	for _, adapter := range adapters {
		mac, ok := remote.NormalizeMAC(adapter.MAC)
		ip := remote.IPv4(adapter.IPv4)
		if ok && ip != "" {
			a.setDeviceWakeConfig(key, mac, ip, value.WakeRelayIP)
			return
		}
	}
}

// wakeRelayOptions 列出可代为发送唤醒包的组网节点：当前在线且控制端保存过
// 其访问密码。空值表示本机直接发送。
func (a *App) wakeRelayOptions(current string) ([]string, func(string) string) {
	values := []string{""}
	labels := map[string]string{"": "本机发送（与目标同一局域网）"}
	_, peers := a.remoteDevices()
	for _, p := range peers {
		if a.remote.devices.Peek()[a.recentKey(p)].Password == "" {
			continue
		}
		values = append(values, p.IP)
		labels[p.IP] = "组网节点中继 · " + p.Name + " · " + p.IP
	}
	if current != "" {
		if _, ok := labels[current]; !ok {
			values = append(values, current)
			labels[current] = "已保存的中继节点 · " + current
		}
	}
	return values, func(ip string) string { return labels[ip] }
}

func (a *App) sendWake(edit *remoteWakeEditor) {
	if edit == nil || edit.busy.Peek() {
		return
	}
	mac, ok := remote.NormalizeMAC(edit.mac.Peek())
	if !ok {
		edit.message.Set("请输入有效的网卡 MAC 地址")
		return
	}
	ip := remote.IPv4(edit.ip.Peek())
	if ip == "" {
		edit.message.Set("请输入目标所在局域网的有效 IPv4 地址")
		return
	}
	relay := strings.TrimSpace(edit.relay.Peek())
	if relay != "" && remote.IPv4(relay) != relay {
		edit.message.Set("请选择有效的组网中继节点")
		return
	}
	a.setDeviceWakeConfig(edit.key, mac, ip, relay)
	// 唤醒参数（包括安卓网卡列表与中继密码）在 UI 线程准备好，
	// 后台只做套接字与 TLS 操作。
	var send func() error
	if relay != "" {
		local, peer, password, err := a.wakeRelayTarget(relay)
		if err != nil {
			edit.message.Set(err.Error())
			return
		}
		send = func() error {
			defer clear(password)
			return wakeThroughPeer(local, peer, password, mac, ip)
		}
	} else {
		var locals []remote.LAN
		if a.isAndroid() {
			locals = phoneLANs()
		} else {
			local, _ := a.remoteDevices()
			locals = remote.LANs(local)
		}
		send = func() error {
			if !remote.SendWakeWith(mac, ip, locals) {
				return errors.New("本机不在目标局域网内，请改用组网节点中继发送")
			}
			return nil
		}
	}
	edit.busy.Set(true)
	edit.message.Set("正在发送唤醒包…")
	ctx := ui.Current()
	go func() {
		err := send()
		ctx.Post(func() {
			if a.remote.wakeEdit.Peek() != edit {
				return
			}
			edit.busy.Set(false)
			if err != nil {
				edit.message.Set(err.Error())
				return
			}
			edit.message.Set("已发送唤醒包，请稍候片刻再连接")
			a.notify("已发送唤醒包")
		})
	}()
}

// wakeRelayTarget 在 UI 线程解析中继节点与已保存的设备密码。
func (a *App) wakeRelayTarget(relayIP string) (string, remote.Peer, []byte, error) {
	local, peers := a.remoteDevices()
	if local == "" {
		return "", remote.Peer{}, nil, errors.New("请先连接组网后再使用组网节点中继")
	}
	var relay remote.Peer
	found := false
	for _, p := range peers {
		if p.IP == relayIP {
			relay, found = p, true
			break
		}
	}
	if !found {
		return "", remote.Peer{}, nil, errors.New("中继节点不在当前组网中")
	}
	password := []byte(a.remote.devices.Peek()[a.recentKey(relay)].Password)
	if len(password) == 0 {
		return "", remote.Peer{}, nil, errors.New("请先连接一次中继节点并保存访问密码")
	}
	return local, relay, password, nil
}

// wakeThroughPeer 通过在线组网节点发送唤醒请求。被控节点使用已认证的连接，
// 只会在它自己与目标同网段时发包，并关闭连接。
func wakeThroughPeer(local string, relay remote.Peer, password []byte, mac, ip string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cfg, err := remote.TLSConfig(false)
	if err != nil {
		return err
	}
	conn, err := remote.Dial(ctx, cfg, local, relay.IP)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	reader := remote.NewReader(conn)
	var info remote.LoginInfo
	if err = remote.LoginDevice(conn, reader, password, &info); err != nil {
		return err
	}
	if info.Locked {
		return errors.New("中继节点桌面已锁定，无法代为发送唤醒包")
	}
	conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	if err = json.NewEncoder(conn).Encode(remote.Message{Type: "wake", WakeMAC: mac, WakeIP: ip}); err != nil {
		return errors.New("无法向中继节点发送唤醒请求")
	}
	conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	reply, err := reader.Next()
	if err != nil || reply.Type != "woke" {
		return errors.New("中继节点未能发送唤醒包，请确认它和目标处于同一局域网并启用了键鼠控制")
	}
	return nil
}

// remoteWakeDialog 提供远程开机目标（MAC、局域网 IPv4）与中继方式设置。
func (a *App) remoteWakeDialog() {
	ui.DialogFor(a.remote.wakeEdit, func(edit *remoteWakeEditor, panel ui.Element) {
		c := ui.Current()
		width := dialogWidthFor(c, 400)
		panel.Style(s.Of(styleDialogPanel, s.Width(width), s.MaxWidth(width), s.Gap(10)))
		ui.Text("远程开机").Style(s.Of(s.FontSize(16), s.FontWeight(s.Bold)))
		if edit.name != "" {
			ui.Text(edit.name).Style(s.Of(s.FontSize(13), s.TextColor(cDim), s.MaxLines(1)))
		}
		ui.Text("输入目标电脑的网卡 MAC 与同一局域网内的 IPv4。连接成功一次后会自动填写。").Style(s.Of(s.FontSize(12), s.TextColor(cDim)))
		ui.Text("网卡 MAC").Style(s.Of(s.FontSize(12.5), s.TextColor(cDim)))
		inputSignal(edit.mac, "例如 AA:BB:CC:DD:EE:FF")
		ui.Text("局域网 IPv4").Style(s.Of(s.FontSize(12.5), s.TextColor(cDim)))
		inputSignal(edit.ip, "例如 192.168.1.100")
		ui.Text("唤醒方式").Style(s.Of(s.FontSize(12.5), s.TextColor(cDim)))
		values, label := a.wakeRelayOptions(edit.relay.Peek())
		ui.SelectNamed(edit.relay, values, label).Style(s.Width(s.Fill))
		ui.Text("组网节点中继会先验证该节点的访问密码，再由它在本机网段发送唤醒包；目标与中继需在同一局域网。").Style(s.Of(s.FontSize(11.5), s.TextColor(cDim)))
		ui.Show(func() bool { return edit.message.Get() != "" }, func() {
			ui.Text(edit.message).Style(s.Of(s.FontSize(12.5), s.TextColor(s.Palette.Warning)))
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.PaddingTop(8)).Children(func() {
			btn("取消", nil, btnGhostStyle).OnClick(func() { a.closeWakeDialog(edit) })
			btn("发送唤醒", nil, btnPrimaryStyle).Disabled(edit.busy.Get).OnClick(func() { a.sendWake(edit) })
		})
	})
}
