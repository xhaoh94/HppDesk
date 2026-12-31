package app

import (
	"runtime"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/platform"
	"hppet/internal/remote"
)

// 切换网络或主动查看其它设备只会暂停监听，关闭访问开关才撤销授权。
func (a *App) enableRemote(scope remote.ListenScope) {
	if a.isAndroid() {
		a.Toast.Set("Android 暂不支持作为被控端")
		return
	}
	r := a.remote
	if r.worker != nil || len(r.views.Peek()) > 0 || r.resume.Peek() != nil || r.saving.Peek() {
		return
	}
	if !r.passwordSet.Peek() {
		r.editing.Set(true)
		a.Toast.Set("请先设置访问密码，再开启远程访问")
		return
	}
	scope.Control = r.control.Peek()
	a.Store.Settings.RemoteListen = &scope
	if err := a.Store.SaveSettings(); err != nil {
		a.Store.Settings.RemoteListen = nil
		a.Toast.Set("无法保存无人值守设置，已取消开启")
		return
	}
	r.resume.Set(&scope)
	r.nextResume = time.Time{}
	a.resumeRemote()
}

func (a *App) disableRemote() {
	if a.isAndroid() {
		return
	}
	r := a.remote
	a.Store.Settings.RemoteListen = nil
	r.errorToast = ""
	r.resume.Set(nil)
	r.stopHost()
	if err := a.Store.SaveSettings(); err != nil {
		a.Toast.Set("本次已停止远程，但设置未保存，下次启动可能恢复。请检查数据目录权限。")
	}
}

func (a *App) matchingNetwork(scope *remote.ListenScope) bool {
	if scope == nil || scope.LAN.Enabled() || scope.Profile == "" || scope.Profile != a.runningProfileID() {
		return false
	}
	p := a.activeProfile()
	return p != nil && p.ID == scope.Profile && p.NetworkName == scope.Network && !p.NoTun && !p.DisableEncryption
}

func (a *App) resumeRemote() {
	r := a.remote
	scope := r.resume.Peek()
	if scope == nil || !r.passwordSet.Peek() || a.win == nil || a.closed || a.quitting || r.worker != nil || len(r.views.Peek()) > 0 || time.Now().Before(r.nextResume) {
		return
	}
	if scope.LAN.Enabled() {
		r.nextResume = time.Now().Add(5 * time.Second)
		local := scope.LAN.IP()
		if scope.LAN.All {
			// 默认全 IP 可访问：绑定通配地址，优先用首选局域网地址展示；
			// 没有物理局域网时退回组网地址，保证只有虚拟网卡也能监听。
			local = a.primaryLANIP()
			if local == "" {
				local, _ = a.remoteDevices()
			}
			if local == "" {
				return
			}
		} else if !scope.LAN.Current() {
			return
		}
		r.selected.Set(local)
		r.nextResume = time.Now().Add(30 * time.Second)
		var peers []remote.Peer
		if scope.LAN.All {
			// 组网运行中时把节点列表一并交给被控端，方便识别组网内设备。
			_, peers = a.remoteDevices()
		}
		a.launchRemote(remote.Peer{}, local, peers, scope.LAN)
		return
	}
	if !a.matchingNetwork(scope) {
		return
	}
	if at := a.PeersAt.Peek(); at == 0 || nowMs() > at+60000 {
		return
	}
	local, peers := a.remoteDevices()
	if local == "" {
		return
	}
	r.nextResume = time.Now().Add(30 * time.Second)
	a.launchRemote(remote.Peer{}, local, peers, remote.LAN{})
}

func (r *remoteState) cancelEdit() {
	r.secret.Set("")
	r.editing.Set(false)
}

func (a *App) storeCredential(sealed []byte) {
	if a.isAndroid() {
		a.Toast.Set("Android 暂不支持作为被控端")
		return
	}
	r := a.remote
	if r.resume.Peek() != nil || r.worker != nil {
		return
	}
	old := a.Store.Settings.RemoteCredential
	a.Store.Settings.RemoteCredential = sealed
	if err := a.Store.SaveSettings(); err != nil {
		a.Store.Settings.RemoteCredential = old
		a.Toast.Set("无法保存访问密码，请检查数据目录权限")
		return
	}
	r.passwordSet.Set(len(sealed) > 0)
	r.cancelEdit()
	if len(sealed) == 0 {
		a.Toast.Set("已清除本机访问密码")
	} else {
		a.Toast.Set("访问密码已保存")
	}
}

func (a *App) saveRemotePassword() {
	r := a.remote
	if a.isAndroid() {
		r.cancelEdit()
		a.Toast.Set("Android 暂不支持作为被控端")
		return
	}
	if !r.editing.Peek() || r.saving.Peek() || r.worker != nil || r.resume.Peek() != nil {
		return
	}
	if err := remote.ValidatePassword(r.secret.Peek()); err != nil {
		a.Toast.Set(err.Error())
		return
	}
	pw := []byte(r.secret.Peek())
	r.secret.Set("")
	r.saving.Set(true)
	ctx := ui.Current()
	go func() {
		sealed, err := remote.RegisterPassword(pw)
		clear(pw)
		ctx.Post(func() {
			r.saving.Set(false)
			if !r.editing.Peek() || a.closed {
				return
			}
			if err != nil {
				a.Toast.Set(err.Error())
				return
			}
			a.storeCredential(sealed)
		})
	}()
}

// 密码输入单独订阅编辑状态，节点刷新不应夺走焦点或重置光标。
func (a *App) remotePasswordEditor() {
	r := a.remote
	if a.isAndroid() || !r.editing.Get() {
		return
	}
	busy := r.saving.Get()
	locked := r.resume.Get() != nil || r.status.Get().State != ""
	show := ui.NewSignal(false)
	ui.Column().Style(s.Width(s.Fill), s.Gap(8), s.Padding(4, 0, 8, 0)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				field := inputSignal(r.secret, "至少 6 个字符，可含字母、数字或符号")
				field.Password(func() bool { return !show.Get() }).OnSubmit(a.saveRemotePassword)
				field.Disabled(busy)
				if !busy {
					field.AutoFocus()
				}
			})
			ui.Dynamic(func() {
				ic, tip := iconEye, "显示密码"
				if show.Get() {
					ic, tip = iconEyeOff, "隐藏密码"
				}
				iconBtn(ic, tip, s.Of(btnGhostStyle, btnIconOnly), func() { show.Set(!show.Peek()) }).Disabled(busy)
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			if r.passwordSet.Peek() && !locked {
				btn("清除", nil, s.Of(btnGhostStyle, btnSmallStyle)).Disabled(busy).OnClick(func() { a.storeCredential(nil) })
			}
			ui.Spacer()
			btn("取消", nil, s.Of(btnGhostStyle, btnSmallStyle)).Disabled(busy).OnClick(r.cancelEdit)
			btn("保存密码", nil, s.Of(btnPrimaryStyle, btnSmallStyle)).Disabled(busy).OnClick(a.saveRemotePassword)
		})
	})
}

// accessSwitch 是「允许远程访问」开关：开启后监听全部本机地址（组网 IP、
// 局域网 IP 均可访问），不再单独区分局域网访问开关。开关反映已保存的授权，
// 即使暂时离线也要允许用户撤销。
func (a *App) accessSwitch(disabled bool) {
	r := a.remote
	if a.isAndroid() {
		ui.Text("暂不支持").Style(metaStyle, s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
		return
	}
	on := ui.NewSignal(r.resume.Peek() != nil)
	ui.Switch(on, "").Label("允许远程访问").Disabled(disabled).OnChange(func() {
		if on.Peek() {
			a.enableRemote(remote.ListenScope{LAN: remote.LAN{All: true}})
		} else {
			a.disableRemote()
		}
		on.Set(r.resume.Peek() != nil)
	})
}

func remoteUnsupportedRow(ic *ui.SVG, label string) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(8, 0), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Icon(ic).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted.Alpha(.55)))
		ui.Text(label).Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
		ui.Spacer()
		ui.Text("暂不支持").Style(metaStyle, s.TextColor(s.Palette.TextMuted))
	})
}

func (a *App) remoteOption(label string, sig *ui.Signal[bool], saved *bool, needsControl, unsupported bool) {
	r := a.remote
	divider()
	ic := iconShield
	if sig == r.clipboard {
		ic = iconCopy
	} else if sig == r.files {
		ic = iconUpload
	} else if sig == r.privacy {
		ic = iconEyeOff
	}
	if a.isAndroid() {
		unsupported = true
	}
	if unsupported {
		remoteUnsupportedRow(ic, label)
		return
	}
	settingRow(ic, label, func() {
		ui.Switch(sig, "").Label(label).Disabled(func() bool {
			return a.isAndroid() || r.status.Get().State != "" && r.status.Get().State != "listening" || needsControl && !r.control.Get()
		}).OnChange(func() {
			prev := *saved
			*saved = sig.Peek()
			if err := a.Store.SaveSettings(); err != nil {
				*saved = prev
				sig.Set(prev)
				a.Toast.Set("远程选项保存失败")
				return
			}
			if r.status.Peek().State == "listening" {
				a.resetRemote()
				r.nextResume = time.Now().Add(time.Second)
			}
		})
	})
}

func (a *App) remoteHostPrivileged() bool {
	return runtime.GOOS == "windows" && !a.isAndroid() && platform.RemoteServiceAvailable()
}

func (a *App) refreshRemoteServiceStatus(force bool) {
	if runtime.GOOS != "windows" || a.isAndroid() {
		return
	}
	r := a.remote
	if r == nil {
		return
	}
	if r.serviceBusy.Peek() {
		return
	}
	if !force && time.Since(r.serviceChecked) < 2*time.Second {
		return
	}
	r.serviceChecked = time.Now()
	installed, running := platform.RemoteServiceStatus()
	if r.serviceInstalled.Peek() != installed {
		r.serviceInstalled.Set(installed)
	}
	if r.serviceRunning.Peek() != running {
		r.serviceRunning.Set(running)
	}
}

func (a *App) setRemoteService(enable bool) {
	r := a.remote
	if r == nil || runtime.GOOS != "windows" || a.isAndroid() || r.serviceBusy.Peek() {
		return
	}
	r.serviceBusy.Set(true)
	ctx := ui.Current()
	go func() {
		err := platform.SetRemoteServiceEnabled(enable)
		ctx.Post(func() {
			r.serviceBusy.Set(false)
			if a.closed {
				return
			}
			a.refreshRemoteServiceStatus(true)
			if err != nil {
				a.Toast.Set(err.Error())
				return
			}
			if enable {
				a.Toast.Set("高权限远程服务已启用")
			} else {
				a.Toast.Set("高权限远程服务已停用")
			}
			if r.resume.Peek() != nil && (r.worker != nil || r.status.Peek().State == "listening") {
				a.resetRemote()
				r.nextResume = time.Now().Add(time.Second)
			}
		})
	}()
}

func (a *App) remoteServiceRow() {
	r := a.remote
	if runtime.GOOS != "windows" {
		return
	}
	desc := func() string {
		if r.serviceBusy.Get() {
			return "正在应用高权限远程服务…"
		}
		installed, running := r.serviceInstalled.Get(), r.serviceRunning.Get()
		switch {
		case installed && running:
			return "已启用 · 支持管理员窗口、UAC 与锁屏远程操作"
		case installed:
			return "已安装但未运行 · 开启后将重新启动"
		default:
			return "未安装 · 管理员窗口、UAC 与锁屏无法远程操作"
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Padding(8, 0), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Dynamic(func() {
			ic, color := iconShield, s.Palette.TextMuted
			if r.serviceRunning.Get() {
				ic, color = iconShieldCheck, s.Palette.Accent
			}
			ui.Icon(ic).Style(s.FontSize(15), s.TextColor(color))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text("高权限远程服务").Style(s.FontSize(13))
			ui.Text(desc).Style(metaStyle, s.TextColor(s.Palette.TextMuted))
		})
		ui.Switch(r.serviceRunning, "").Label("高权限远程服务").Disabled(func() bool { return r.serviceBusy.Get() }).OnChange(func() {
			a.setRemoteService(r.serviceRunning.Peek())
		})
	})
}

func (a *App) remoteSettings() {
	r := a.remote
	ui.Column().Style(styleCard, s.Padding(16, 16, 12, 16), s.Gap(0)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.PaddingBottom(12)).Children(func() {
			ui.Icon(iconMonitor).Style(s.FontSize(16), s.TextColor(s.Palette.Accent))
			ui.Text("远程访问").Style(s.FontSize(14), s.FontWeight(s.Semibold))
		})
		divider()
		ui.Dynamic(func() {
			if a.isAndroid() {
				remoteUnsupportedRow(iconPower, "允许远程访问")
				return
			}
			// 允许远程访问位于设置项第一位；访问密码合并为同一行的次要操作。
			scope := r.resume.Get()
			busy := r.editing.Get() || r.saving.Get() || len(r.views.Get()) > 0 && scope == nil
			locked := scope != nil || r.status.Get().State != ""
			ui.Row().Style(s.Width(s.Fill), s.Padding(8, 0), s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Icon(iconPower).Style(s.FontSize(15), s.TextColor(s.Palette.TextMuted))
				ui.Text("允许远程访问").Style(s.FontSize(13))
				btn("访问密码", nil, s.Of(btnGhostStyle, s.Height(24), s.Padding(0, 6), metaStyle)).Disabled(busy || locked).Tooltip("设置或修改访问密码").OnClick(func() { r.editing.Set(true) })
				ui.Spacer()
				a.accessSwitch(busy)
			})
		})
		ui.Dynamic(a.remotePasswordEditor)
		divider()
		if a.isAndroid() {
			remoteUnsupportedRow(iconInput, "允许键鼠控制")
		} else {
			settingRow(iconInput, "允许键鼠控制", func() {
				ui.Switch(r.control, "").Label("允许键鼠控制").Disabled(func() bool {
					return r.resume.Get() != nil || r.status.Get().State != ""
				})
			})
		}
		a.remoteOption("同步剪贴板", r.clipboard, &a.Store.Settings.RemoteClipboard, true, false)
		a.remoteOption("允许文件传输", r.files, &a.Store.Settings.RemoteFiles, false, false)
		a.remoteOption("传输声音", r.audio, &a.Store.Settings.RemoteAudio, false, !remote.AudioHostSupported())
		a.remoteOption("被控端静音", r.audioMute, &a.Store.Settings.RemoteAudioMute, false, !remote.AudioHostSupported())
		if runtime.GOOS == "windows" {
			a.remoteOption("共享时开启隐私屏", r.privacy, &a.Store.Settings.RemotePrivacy, false, false)
		}
		if runtime.GOOS == "linux" || runtime.GOOS == "windows" {
			a.remoteOption("允许用系统密码解锁本机", r.unlock, &a.Store.Settings.RemoteUnlock, true, !r.unlockSupported)
		}
		if runtime.GOOS == "windows" {
			divider()
			ui.Dynamic(a.remoteServiceRow)
		}
		a.remoteOption("断开后锁定本机", r.lockAfter, &a.Store.Settings.RemoteLockAfter, false, !r.lockAfterSupported)
		if runtime.GOOS == "linux" || runtime.GOOS == "windows" {
			a.remoteOption("保持唤醒", r.keepAwake, &a.Store.Settings.RemoteKeepAwake, false, !remote.KeepAwakeSupported())
		}
		divider()
		ui.Dynamic(func() {
			_, _, hint := a.accessStatus()
			ev := r.status.Get()
			retry := ev.State == "" && ev.Detail != "" && r.resume.Get() != nil
			if hint == "" && !retry {
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.PaddingTop(10)).Children(func() {
				if hint != "" {
					ui.Icon(iconShieldCheck).Style(s.FontSize(14), s.TextColor(s.Palette.Accent), s.NoShrink(true))
					ui.Text(hint).Style(metaStyle, s.Grow(1), s.MinWidth(0))
				}
				if retry {
					if hint == "" {
						ui.Spacer()
					}
					btn("立即重试", iconRefresh, s.Of(btnOutlineStyle, btnSmallStyle)).OnClick(func() {
						r.nextResume = time.Time{}
						r.status.Set(remote.Event{})
						a.resumeRemote()
					})
				}
			})
		})
	})
}

func (a *App) accessStatus() (label, tone, hint string) {
	r := a.remote
	if a.isAndroid() {
		return "仅控制端", "neutral", "Android 当前可连接并控制其他设备，本机桌面共享功能暂未开放。"
	}
	ev, scope := r.status.Get(), r.resume.Get()
	switch {
	case scope == nil:
		return "已关闭", "neutral", ""
	case len(r.views.Get()) > 0:
		return "已暂停", "warn", ""
	case ev.State == "sharing":
		return "正在共享", "warn", ev.Peer.IP + " 正在访问本机，关闭访问将断开当前会话。"
	case ev.State == "listening":
		return "已开启", "ok", ""
	case ev.State == "starting":
		return "正在启动", "brand", ""
	case ev.Detail != "":
		return "远程启动失败", "danger", ev.Detail + "。将在 30 秒内重试。"
	case scope.LAN.Enabled():
		if scope.LAN.All {
			return "等待恢复", "warn", "等待本机局域网网卡就绪。"
		}
		return "等待恢复", "warn", "等待原网卡恢复到 " + scope.LAN.IP() + "。"
	default:
		return "等待恢复", "warn", "等待原组网就绪，请确认已启用加密和虚拟网卡。"
	}
}
