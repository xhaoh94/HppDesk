// SPDX-License-Identifier: AGPL-3.0-only
package app

import (
	"slices"
	"strings"

	"hppet/internal/remote"
)

type remoteFileView struct {
	key, local, route string
	target            remote.Peer
	lan               remote.LAN
	worker            viewerWorker
}

func fileViewFor(views []*remoteFileView, key string) *remoteFileView {
	for _, v := range views {
		if v.key == key {
			return v
		}
	}
	return nil
}

func (a *App) removeFileView(v *remoteFileView) {
	views := a.remote.fileViews.Peek()
	if i := slices.Index(views, v); i >= 0 {
		a.remote.fileViews.Set(slices.Delete(slices.Clone(views), i, i+1))
	}
}

func (a *App) closeFileView(v *remoteFileView) {
	a.removeFileView(v)
	v.worker.Close()
}

func (a *App) openFilesTransfer(target remote.Peer, local string, lan remote.LAN) {
	r, win := a.remote, a.win
	key := a.recentKey(target)
	if v := fileViewFor(r.fileViews.Peek(), key); v != nil {
		if !v.worker.Send(remote.Command{Op: "focus"}) {
			a.Toast.Set("窗口正在关闭，请稍后再试")
		}
		return
	}
	if win == nil || target.IP == "" {
		return
	}
	if local == "" || target.IP == local {
		a.Toast.Set("请连接启用加密和虚拟网卡的组网")
		return
	}
	route := sessionRoute(a.Peers.Peek(), target, lan)
	v := &remoteFileView{key: key, local: local, route: route, target: target, lan: lan}
	cmd := remote.Command{Op: "files", Local: local, LAN: lan, Target: target, Route: route, DeviceKey: key,
		DevicePassword: r.devices.Peek()[key].Password}
	worker, err := remote.Start(cmd, func(ev remote.Event) {
		win.Update(func() { a.onFileEvent(v, ev) })
	})
	if err != nil {
		a.Toast.Set(err.Error())
		return
	}
	v.worker = worker
	r.fileViews.Set(append(slices.Clone(r.fileViews.Peek()), v))
}

func (a *App) startFileTransfer(d cardData) {
	if a.isAndroid() {
		return
	}
	if d.platform == "android" {
		a.Toast.Set("对方设备暂不支持文件传输")
		return
	}
	var target remote.Peer
	var lan remote.LAN
	var local string
	if d.visit.at > 0 {
		a.refreshLAN()
		peer, l, err := a.resolveRemoteIP(strings.TrimSpace(d.ip), &d.visit)
		if err != nil {
			a.Toast.Set(err.Error())
			return
		}
		target, lan = peer, l
		if lan.Prefix.IsValid() {
			local = lan.IP()
			a.remote.selected.Set(local)
		} else {
			local, _ = a.remoteDevices()
		}
	} else {
		if d.peer.IP == "" {
			a.Toast.Set("设备未在线")
			return
		}
		target = d.peer
		local, _ = a.remoteDevices()
	}
	if local == "" {
		a.Toast.Set("请连接启用加密和虚拟网卡的组网")
		return
	}
	a.openFilesTransfer(target, local, lan)
}

func (a *App) onFileEvent(v *remoteFileView, ev remote.Event) {
	r := a.remote
	if !slices.Contains(r.fileViews.Peek(), v) {
		return
	}
	if ev.Detail != "" {
		a.Toast.Set(ev.Detail)
	}
	switch ev.State {
	case "exit":
		a.removeFileView(v)
	case "password":
		if ev.ClearPassword {
			a.clearDevicePassword(v.key)
		}
	case "files":
		a.setDevicePrefs(v.key, remote.Quality{}, ev.Platform)
		if ev.DevicePassword != "" {
			a.setDevicePassword(v.key, ev.DevicePassword)
			ev.DevicePassword = ""
		}
		a.rememberRemote(v.target)
	}
}
