package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"slices"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/phone"
	"hppet/internal/remote"
	"hppet/internal/remote/desktopclip"
	"hppet/internal/remote/qualityui"
	"hppet/modules/androidbridge"
)

type phoneMousePosition struct {
	X, Y   float32
	Placed bool
}

// phoneCursorEcho 是本地先显示的鼠标指针位置（远程归一化坐标），
// 在远程画面更新前提供即时反馈。
type phoneCursorEcho struct {
	X, Y    float32
	Visible bool
}

type phoneViewer struct {
	peer                                    remote.Peer
	local                                   string
	lan                                     remote.LAN
	directIPs                               []string
	directRoute                             bool
	lastCheck                               time.Time
	platform                                androidbridge.Remote
	session                                 *phone.Session
	cancel                                  context.CancelFunc
	report                                  *ui.Signal[remote.VideoStats]
	password, message, text                 *ui.Signal[string]
	revealPassword                          *ui.Signal[bool]
	busy, viewing, control, tools, keyboard *ui.Signal[bool]
	actions                                 *ui.Signal[bool]
	orientation                             *ui.Signal[string]
	actionOpen                              *ui.Signal[bool]
	orientationOpen                         *ui.Signal[bool]
	mouseOpen, moreOpen                     *ui.Signal[bool]
	desktopOpen                             *ui.Signal[bool]
	desktopStep                             *ui.Signal[string]
	desktopTarget                           *ui.Signal[uint32]
	desktopBusy                             *ui.Signal[bool]
	desktopNotice                           *ui.Signal[string]
	displays                                *ui.Signal[*remote.DisplayList]
	activeScreen                            *ui.Signal[uint32]
	mouseTab                                *ui.Signal[string]
	mousePos                                *ui.Signal[phoneMousePosition]
	cursorEcho                              *ui.Signal[phoneCursorEcho]
	cursorShape                             *ui.Signal[string]
	cursorEmbedded                          *ui.Signal[bool]
	echoPost                                func(func())
	wheelNudge                              *ui.Signal[float32]
	wheelTimer                              *time.Timer
	wheelSeq                                uint64
	wheelRepeat                             *time.Timer
	wheelRepeatDir                          float32
	wheelRepeatSpeed                        float32
	wheelRepeatSeq                          uint64
	showVirtualMouse, showWheel             *ui.Signal[bool]
	lockAfter, privacyScreen                *ui.Signal[bool]
	lockAfterSupported, privacySupported    *ui.Signal[bool]
	syncClipboard, allowFiles               *ui.Signal[bool]
	clipAllowed                             bool
	bitmap                                  *ui.Bitmap
	front                                   phone.Frame
	touch                                   touchState
	hostVersion                             string
	clipEnabled, clipBusy                   *ui.Signal[bool]
	clipStatus                              *ui.Signal[string]
	qualityOpen                             *ui.Signal[bool]
	unlock                                  *ui.Signal[*phoneUnlockPrompt]
	powerAsk                                *ui.Signal[bool]
	powerKind                               *ui.Signal[string]
}

func newPhoneViewer(peer remote.Peer, local string, lan remote.LAN) *phoneViewer {
	return &phoneViewer{
		peer: peer, local: local, lan: lan,
		password: ui.NewSignal(""), message: ui.NewSignal("请输入对方设置的访问密码"), revealPassword: ui.NewSignal(false),
		report: ui.NewSignal(remote.VideoStats{}), text: ui.NewSignal(""),
		busy: ui.NewSignal(false), viewing: ui.NewSignal(false), control: ui.NewSignal(false),
		clipEnabled: ui.NewSignal(false), clipBusy: ui.NewSignal(false), clipStatus: ui.NewSignal(""),
		tools: ui.NewSignal(true), keyboard: ui.NewSignal(false),
		actions: ui.NewSignal(true), orientation: ui.NewSignal("auto"), actionOpen: ui.NewSignal(false), qualityOpen: ui.NewSignal(false),
		orientationOpen: ui.NewSignal(false), mouseOpen: ui.NewSignal(false), moreOpen: ui.NewSignal(false),
		desktopOpen: ui.NewSignal(false), desktopStep: ui.NewSignal("list"), desktopTarget: ui.NewSignal(uint32(0)),
		desktopBusy: ui.NewSignal(false), desktopNotice: ui.NewSignal(""),
		displays: ui.NewSignal[*remote.DisplayList](nil), activeScreen: ui.NewSignal(uint32(0)),
		// 默认使用鼠标指针模式（触摸板相对滑动，客户端累积后绝对定位）；
		// 用户选中的模式会在本次运行内保留并写入 ui.json。
		mouseTab: ui.NewSignal("pointer"), mousePos: ui.NewSignal(phoneMousePosition{}), cursorEcho: ui.NewSignal(phoneCursorEcho{X: .5, Y: .5, Visible: true}), cursorShape: ui.NewSignal("default"), cursorEmbedded: ui.NewSignal(false), wheelNudge: ui.NewSignal(float32(0)), showVirtualMouse: ui.NewSignal(true), showWheel: ui.NewSignal(true),
		lockAfter: ui.NewSignal(false), privacyScreen: ui.NewSignal(false),
		lockAfterSupported: ui.NewSignal(false), privacySupported: ui.NewSignal(false),
		syncClipboard: ui.NewSignal(true), allowFiles: ui.NewSignal(true),
		bitmap: ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1))),
		unlock: ui.NewSignal[*phoneUnlockPrompt](nil), powerAsk: ui.NewSignal(false), powerKind: ui.NewSignal(""),
	}
}

// applyPhoneMouseMode 把用户记忆的鼠标方式应用到新会话；缺省为鼠标指针模式。
func (a *App) applyPhoneMouseMode(v *phoneViewer) {
	if a.Prefs.PhoneMouse == "touch" {
		v.mouseTab.Set("touch")
	} else {
		v.mouseTab.Set("pointer")
	}
}

func phoneLANs() []remote.LAN {
	platform, err := androidbridge.NewRemote()
	if err != nil {
		return nil
	}
	raw, err := platform.LocalNetworks()
	var list []remote.LAN
	if err != nil || json.Unmarshal([]byte(raw), &list) != nil {
		return nil
	}
	return slices.DeleteFunc(list, func(l remote.LAN) bool {
		p := l.Prefix
		return !p.IsValid() || !p.Addr().Is4() || !p.Addr().IsPrivate() || p.Bits() < 8 || p.Bits() > 30
	})
}

func (a *App) phoneNetworkCurrent(v *phoneViewer) bool {
	if v.lan.Prefix.IsValid() {
		if time.Since(v.lastCheck) < 4*time.Second {
			return true
		}
		v.lastCheck = time.Now()
		return slices.Contains(phoneLANs(), v.lan)
	}
	ip, peers := a.remoteDevices()
	return ip == v.local && containsPeer(peers, v.peer) && nowMs()-a.PeersAt.Peek() < 60000
}

func (v *phoneViewer) stop() {
	if v.cancel != nil {
		v.cancel()
		v.cancel = nil
	}
	if v.platform != nil {
		platform := v.platform
		go func() {
			// 退出远控返回主应用时固定竖屏，主应用不跟随设备自动旋转。
			_ = platform.SetOrientation("portrait")
			_ = platform.KeepScreen(false)
		}()
		v.platform = nil
	}
	v.session = nil
	v.touch = touchState{}
	v.password.Set("")
	v.revealPassword.Set(false)
	v.clipEnabled.Set(false)
	v.clipBusy.Set(false)
	v.clipStatus.Set("")
	v.text.Set("")
	v.viewing.Set(false)
	v.busy.Set(false)
	v.control.Set(false)
	v.keyboard.Set(false)
	v.tools.Set(true)
	v.actionOpen.Set(false)
	v.qualityOpen.Set(false)
	v.orientationOpen.Set(false)
	v.mouseOpen.Set(false)
	v.moreOpen.Set(false)
	v.desktopOpen.Set(false)
	v.desktopStep.Set("list")
	v.desktopTarget.Set(0)
	v.desktopBusy.Set(false)
	v.desktopNotice.Set("")
	v.displays.Set(nil)
	v.activeScreen.Set(0)
	// 新会话默认使用直接定位的屏幕触摸方式。
	v.cursorEcho.Set(phoneCursorEcho{X: .5, Y: .5, Visible: true})
	v.cursorShape.Set("default")
	v.cursorEmbedded.Set(false)
	if v.wheelTimer != nil {
		v.wheelTimer.Stop()
		v.wheelTimer = nil
	}
	v.stopWheelRepeat()
	v.wheelSeq++
	v.wheelNudge.Set(0)
	v.showVirtualMouse.Set(true)
	v.showWheel.Set(true)
	v.lockAfter.Set(false)
	v.privacyScreen.Set(false)
	v.lockAfterSupported.Set(false)
	v.privacySupported.Set(false)
	v.syncClipboard.Set(true)
	v.allowFiles.Set(true)
	v.clipAllowed = false
	v.actions.Set(true)
	v.orientation.Set("auto")
	v.directRoute = false
	v.report.Set(remote.VideoStats{})
	v.front = phone.Frame{}
	v.bitmap = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1)))
	v.unlock.Set(nil)
	v.powerAsk.Set(false)
	v.powerKind.Set("")
}

// lockPhonePortrait 在 Android 主应用（非远控画面）固定竖屏，不允许自动旋转。
func lockPhonePortrait() {
	platform, err := androidbridge.NewRemote()
	if err != nil {
		return
	}
	go func() { _ = platform.SetOrientation("portrait") }()
}

func (v *phoneViewer) applyOrientation(mode string) {
	platform := v.platform
	if platform == nil {
		return
	}
	// Kotlin 的方向切换会等待 Android 主线程执行。不要在 MyGO 的输入回调
	// 里同步等待，否则模拟器或系统忙时会把整个 Activity 卡住。
	post := v.echoPost
	go func() {
		err := platform.SetOrientation(mode)
		if err != nil && post != nil {
			post(func() {
				if v.platform == platform {
					v.message.Set("无法切换屏幕方向")
				}
			})
		}
	}()
}

func (v *phoneViewer) setOrientation(mode string) {
	switch mode {
	case "portrait", "landscape":
	default:
		mode = "auto"
	}
	v.orientation.Set(mode)
	if v.viewing.Peek() {
		v.applyOrientation(mode)
	}
}

func (a *App) loginPhone(v *phoneViewer) {
	if v.busy.Peek() || a.remote.phone.Peek() != v {
		return
	}
	pw := v.password.Peek()
	if err := remote.ValidatePassword(pw); err != nil {
		v.message.Set(err.Error())
		return
	}
	v.password.Set("")
	v.busy.Set(true)
	v.message.Set("正在初始化远程组件…")
	post := ui.Current().Post
	directIPs := slices.Clone(v.directIPs)
	go func() {
		platform, err := androidbridge.NewRemote()
		directLocal, directPeer := "", ""
		cfg, cfgErr := remote.TLSConfig(false)
		if err == nil && len(directIPs) == 0 && cfgErr == nil {
			// 远程页探测尚未完成时，连接前再向宿主探测一次局域网候选地址。
			probe := remote.ProbeInfo(context.Background(), cfg, v.local, v.peer.IP)
			directIPs = probe.LANIPs
		}
		if err == nil && len(directIPs) > 0 && cfgErr == nil {
			if lans := phoneLANs(); len(lans) > 0 {
				localIP := lans[0].IP()
				found := make(chan string, len(directIPs))
				for _, ip := range directIPs {
					ip := ip
					go func() {
						if !remote.CanReach(localIP, ip, 180*time.Millisecond) {
							found <- ""
							return
						}
						// 主机看到的来源 IP 必须与所选本机地址一致；NAT 改写来源后
						// TailRTC 候选地址无法与连接来源匹配，不能走局域网直连。
						probe := remote.ProbeInfo(context.Background(), cfg, localIP, ip)
						if probe.State != "不可用" && probe.State != "握手失败" && (probe.PeerIP == "" || probe.PeerIP == localIP) {
							found <- ip
							return
						}
						found <- ""
					}()
				}
				for range directIPs {
					if ip := <-found; ip != "" {
						directLocal, directPeer = localIP, ip
						break
					}
				}
			}
		}
		post(func() {
			if a.remote.phone.Peek() != v {
				if platform != nil {
					go func() { _ = platform.KeepScreen(false) }()
				}
				return
			}
			if err != nil {
				v.busy.Set(false)
				v.message.Set("无法初始化安卓远程组件")
				return
			}
			v.platform = platform
			v.message.Set("正在连接并验证密码…")
			// 连接和密码页属于主应用流程，先固定竖屏；收到远控画面后再应用
			// 用户选择的方向（自动/横屏/竖屏）。
			v.applyOrientation("portrait")
			local, peer := v.local, v.peer.IP
			v.directRoute = directLocal != "" && directPeer != ""
			if v.directRoute {
				local, peer = directLocal, directPeer
			}
			session := &phone.Session{Platform: platform, Local: local, Peer: peer, Quality: a.qualityFor(a.remote.deviceKey),
				Clip: make(chan remote.ClipRequest, 1), Input: make(chan []byte, 1), Urgent: make(chan []byte, 64), Change: make(chan remote.Quality, 1),
				Prefs: make(chan phone.Prefs, 4), DeviceKey: a.remote.deviceKey, Power: make(chan string, 1),
				DisplayRequests: make(chan remote.Message, 4)}
			session.Privacy, session.LockAfter, session.AllowFiles = v.privacyScreen.Peek(), v.lockAfter.Peek(), v.allowFiles.Peek()
			ctx, cancel := context.WithCancel(context.Background())
			v.session = session
			v.cancel = cancel
			current := func() bool { return a.remote.phone.Peek() == v && v.session == session }
			session.Unlock = func(unlockCtx context.Context, info remote.LoginInfo) ([]byte, bool, bool) {
				return a.phoneUnlock(unlockCtx, v, current, info, post)
			}
			session.ClipDone = func(content *remote.LocalClip, _ bool, status string) {
				post(func() {
					if !current() {
						return
					}
					v.clipBusy.Set(false)
					if content != nil {
						if desktopclip.Write(content) != nil {
							status = "写入手机剪贴板失败"
						} else {
							status = "已复制到手机"
						}
					}
					v.clipStatus.Set(status)
				})
			}
			session.Ready = func(answer remote.Message) {
				note := session.FallbackNote
				post(func() {
					if !current() {
						return
					}
					v.hostVersion = answer.Version
					v.control.Set(answer.Control)
					a.applyPhoneDisplays(v, "ready", answer)
					v.lockAfterSupported.Set(answer.LockAfterSupported)
					v.privacySupported.Set(answer.PrivacySupported)
					v.clipAllowed = answer.Control && answer.Clipboard
					v.clipEnabled.Set(v.clipAllowed && v.syncClipboard.Peek())
					a.setDevicePrefs(a.remote.deviceKey, session.Quality, answer.Platform)
					a.setDevicePassword(a.remote.deviceKey, pw)
					a.setDeviceWake(a.remote.deviceKey, answer.Wake)
					message := "验证通过，正在接收电脑画面…"
					if note != "" {
						message = note + "；正在接收电脑画面…"
					}
					v.message.Set(message)
				})
			}
			session.Report = func(value remote.VideoStats) {
				post(func() {
					if current() {
						v.report.Set(value)
					}
				})
			}
			session.Cursor = func(shape string, embedded bool) {
				post(func() {
					if current() {
						v.cursorEmbedded.Set(embedded)
						if shape != "" {
							v.cursorShape.Set(shape)
						}
					}
				})
			}
			session.Displays = func(event string, msg remote.Message) {
				post(func() {
					if current() {
						a.applyPhoneDisplays(v, event, msg)
					}
				})
			}
			session.Present = func(frame phone.Frame, done func()) {
				post(func() {
					defer done()
					if !current() {
						return
					}
					v.present(frame)
					if !v.viewing.Peek() {
						v.viewing.Set(true)
						v.applyOrientation(v.orientation.Peek())
						a.rememberRemote(v.peer)
						go func() { _ = platform.KeepScreen(true) }()
					}
				})
			}
			password := []byte(pw)
			go func() {
				err := session.Run(ctx, password)
				post(func() {
					if !current() {
						return
					}
					if v.viewing.Peek() {
						// 已经进入远程画面后结束会话，直接退出手机连接页，避免
						// 返回远程页时又显示访问密码界面。
						if err != nil {
							a.Toast.Set(err.Error())
						}
						a.resetRemote()
						return
					}
					// 尚未收到画面时保留连接页，让用户可以修正密码或重试。
					if errors.Is(err, remote.ErrAuthentication) {
						a.clearDevicePassword(a.remote.deviceKey)
					}
					v.stop()
					if err == nil {
						v.message.Set("会话已结束")
					} else {
						v.message.Set(err.Error())
					}
				})
			}()
		})
	}()
}

func (v *phoneViewer) present(f phone.Frame) {
	n := f.Width * f.Height
	data := f.Buffer.Bytes()
	v.bitmap.UpdateYUV(&ui.YUVImage{Format: ui.NV12, Matrix: ui.BT709, Width: f.Width, Height: f.Height,
		Strides: [3]int{f.Width, f.Width}, Planes: [3][]byte{data[:n], data[n : n+n/2]}})
	// MyGO borrows both planes until the next call. Keep the native allocation alive.
	v.front = f
}

func (a *App) phoneViewerPage(v *phoneViewer) {
	v.echoPost = ui.Current().Post
	ui.Shortcut(0, ui.KeyBack, func() {
		if v.keyboard.Peek() {
			v.keyboard.Set(false)
			return
		}
		a.resetRemote()
	})
	ui.Dynamic(func() {
		if !v.viewing.Get() {
			a.phoneConnectionPage(v)
			return
		}
		portrait := phonePortraitLayout()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(phoneLetterbox)).Children(func() {
			renderSurface := func(style s.Attr) {
				surface := ui.Box().Style(s.Of(style, s.MinWidth(0), s.MinHeight(0)))
				v.bindSurface(surface)
				surface.Children(func() {
					image := ui.Image(v.bitmap).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(s.Fill))
					image.DrawOver(func(p *ui.Painter, box ui.Rect) {
						drawPhoneCursor(p, box, v.cursorEcho.Peek(), v.cursorShape.Peek(), v.cursorEmbedded.Peek(), v.front.Width, v.front.Height)
					})
					ui.Effect(func() {
						_ = v.cursorEcho.Get()
						_ = v.cursorShape.Get()
						_ = v.cursorEmbedded.Get()
						image.Repaint()
					})
					ui.Show(v.actions.Get, func() { a.phoneMouseOverlay(v) })
					if portrait {
						// 竖屏时性能面板悬浮在画面右上角，多屏快捷切换位于顶部中间。
						ui.Show(v.tools.Get, func() {
							a.phonePortraitMonitor(v)
							a.phoneScreenQuickSwitch(v, true)
						})
					}
				})
			}
			if portrait {
				// 竖屏把操作按钮放到底部，画面占满上方。
				ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
					renderSurface(s.Of(s.Grow(1), s.Height(s.Fill)))
				})
				ui.Show(v.tools.Get, func() { a.phoneControllerDock(v) })
			} else {
				// 横屏：远程画面铺满整个屏幕、按比例居中，去掉上下黑边；
				// 性能面板与操作栏悬浮在画面两侧。
				ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Position(s.Relative)).Children(func() {
					ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0)).Children(func() {
						renderSurface(s.Of(s.Width(s.Fill), s.Height(s.Fill)))
					})
					ui.Show(v.tools.Get, func() {
						a.phoneLandscapeMonitor(v)
						a.phoneControllerRail(v)
					})
				})
			}
			ui.Show(func() bool { return v.tools.Get() && v.actionOpen.Get() }, func() {
				ui.DialogBase(v.actionOpen, func(backdrop, panel ui.Element) {
					backdrop.Style(s.Background(phoneScrim))
					panel.Style(s.Padding(0), s.Background(s.RGBA(0, 0, 0, 0)), s.Align(s.Center), s.Justify(s.Center))
					a.phoneActionPanel(v)
				})
			})
			ui.Show(func() bool { return v.tools.Get() && v.qualityOpen.Get() }, func() {
				ui.DialogBase(v.qualityOpen, func(backdrop, panel ui.Element) {
					backdrop.Style(s.Background(phoneScrim))
					panel.Style(s.Padding(0), s.Background(s.RGBA(0, 0, 0, 0)), s.Align(s.Center), s.Justify(s.Center))
					sess := v.session
					key := a.remote.deviceKey
					if sess == nil {
						return
					}
					qualityui.Panel{Session: true, Active: sess.Quality.Codec, Quality: func() remote.Quality { return a.qualityFor(key) }, Apply: func(next remote.Quality) {
						if !v.viewing.Peek() || v.session != sess || key == "" || key != a.remote.deviceKey {
							return
						}
						a.setDevicePrefs(key, next, "")
						select {
						case <-sess.Change:
						default:
						}
						sess.Change <- next
					}, OnBack: func() {
						v.qualityOpen.Set(false)
						v.actionOpen.Set(true)
					}}.BuildCompact(panel)
				})
			})
			ui.Show(func() bool { return v.tools.Get() && v.orientationOpen.Get() }, func() {
				ui.DialogBase(v.orientationOpen, func(backdrop, panel ui.Element) {
					backdrop.Style(s.Background(phoneScrim))
					panel.Style(s.Padding(0), s.Background(s.RGBA(0, 0, 0, 0)), s.Align(s.Center), s.Justify(s.Center))
					a.phoneOrientationPanel(v)
				})
			})
			ui.Show(func() bool { return v.tools.Get() && v.mouseOpen.Get() }, func() {
				ui.DialogBase(v.mouseOpen, func(backdrop, panel ui.Element) {
					backdrop.Style(s.Background(phoneScrim))
					panel.Style(s.Padding(0), s.Background(s.RGBA(0, 0, 0, 0)), s.Align(s.Center), s.Justify(s.Center))
					a.phoneMousePanel(v)
				})
			})
			ui.Show(func() bool { return v.tools.Get() && v.moreOpen.Get() }, func() {
				ui.DialogBase(v.moreOpen, func(backdrop, panel ui.Element) {
					backdrop.Style(s.Background(phoneScrim))
					panel.Style(s.Padding(0), s.Background(s.RGBA(0, 0, 0, 0)), s.Align(s.Center), s.Justify(s.Center))
					a.phoneMorePanel(v)
				})
			})
			ui.Show(func() bool { return v.tools.Get() && v.desktopOpen.Get() }, func() {
				ui.DialogBase(v.desktopOpen, func(backdrop, panel ui.Element) {
					backdrop.Style(s.Background(phoneScrim))
					panel.Style(s.Padding(0), s.Background(s.RGBA(0, 0, 0, 0)), s.Align(s.Center), s.Justify(s.Center))
					a.phoneVirtualDesktopPanel(v)
				})
			})
			ui.Dialog(v.powerAsk, func(panel ui.Element) {
				c := ui.Current()
				width := dialogWidthFor(c, 360)
				kind := v.powerKind.Peek()
				label := "重启"
				if kind == "shutdown" {
					label = "关机"
				}
				panel.Style(s.Of(styleDialogPanel, s.Width(width), s.MaxWidth(width), s.Gap(10)))
				ui.Text("确定要" + label + "被控电脑吗？").Style(s.Of(s.FontSize(16), s.FontWeight(s.Bold)))
				ui.Text("将立即执行，当前远程会话会被断开。").Style(s.Of(s.FontSize(13), s.TextColor(cDim)))
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.PaddingTop(8)).Children(func() {
					btn("取消", nil, btnGhostStyle).OnClick(func() { v.powerAsk.Set(false) })
					btn("确定"+label, nil, btnDangerStyle).OnClick(func() {
						v.powerAsk.Set(false)
						v.requestPower(kind)
					})
				})
			})
			ui.Show(v.keyboard.Get, func() { v.textBar() })
			ui.Show(func() bool { return !v.tools.Get() }, func() {
				btn("菜单", nil, btnOutlineStyle).Style(s.Position(s.Absolute), s.Right(8), s.Top(8)).OnClick(func() { v.tools.Set(true) })
			})
		})
	})
}

// phoneOverlayPanel 是操作、显示、鼠标、屏幕方向与更多面板的通用底板，
// 颜色跟随主应用主题（浅色/深色与强调色）。
var phoneOverlayPanel = s.Of(
	s.Background(phonePanelBg),
	s.BorderWidth(1), s.BorderColor(phonePanelBorder),
	s.Shadow(s.BoxShadow{Y: 10, Blur: 28, Color: phonePanelShadow}),
	s.Overflow(s.Clip),
)

func phoneRoundSize(compact bool) float32 {
	if compact {
		return 52
	}
	return 58
}

func phoneRoundButton(label string, glyph *ui.SVG, click func(), compact bool, pointer func(ui.PointerEvent)) {
	size := phoneRoundSize(compact)
	button := ui.ButtonBase().Label(label).Style(s.Of(
		s.Width(size), s.Height(size), s.Radius(size/2), s.Padding(0), s.Align(s.Center), s.Justify(s.Center),
		s.Cursor(s.CursorPointer), s.Background(phoneGlassBg),
		s.BorderWidth(1), s.BorderColor(phoneGlassBorder),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 9, Color: phoneGlassShadow}),
		s.Hover(s.Background(phoneGlassHover)),
		s.Pressed(s.Background(phoneGlassPressed), s.BorderColor(phoneAccentLine)),
	))
	if pointer != nil {
		button.OnPointer(pointer)
	}
	button.OnClick(click).Children(func() {
		ui.Icon(glyph).Style(s.FontSize(25), s.TextColor(phoneGlassInk))
	})
}

func phoneRailButton(label string, glyph *ui.SVG, click func(), compact bool) {
	width, height, font, iconSize := float32(78), float32(46), float32(10.5), float32(18)
	if compact {
		width, height, font, iconSize = 72, 40, 9.5, 17
	}
	ui.ButtonBase().Label(label).Style(s.Of(
		s.Width(width), s.Height(height), s.Padding(3, 2), s.Gap(2), s.Direction(s.Vertical), s.Radius(12),
		s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
		s.Background(phoneGlassBg), s.BorderWidth(1), s.BorderColor(phoneGlassBorder),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 8, Color: phoneGlassShadow}), s.Hover(s.Background(phoneGlassHover)),
		s.Pressed(s.Background(phoneGlassPressed), s.BorderColor(phoneAccentLine)),
		s.TextColor(phoneGlassInk),
	)).OnClick(click).Children(func() {
		ui.Icon(glyph).Style(s.FontSize(iconSize), s.TextColor(phoneGlassInk))
		ui.Text(label).Style(s.FontSize(font), s.TextColor(phoneGlassInk), s.MaxLines(1))
	})
}

func phoneCompactLayout() bool {
	size := ui.Current().Size().Get()
	return size.Width < 480 || size.Height > size.Width || size.Height < 600
}

func phonePortraitLayout() bool {
	size := ui.Current().Size().Get()
	return size.Height > size.Width
}

func phoneRailWidth() float32 {
	// 在保留“分辨率/编码/解码”完整读数的基础上，把横屏右侧黑边再次收紧约三分之一。
	if phoneCompactLayout() {
		return 82
	}
	return 92
}

// phoneControlGutterWidth 是横屏右侧操作栏的占用宽度。
func phoneControlGutterWidth() float32 {
	return phoneRailWidth() + 4
}

// phoneLandscapeMonitorWidth 是横屏左侧性能面板宽度，与右侧操作栏同宽。
func phoneLandscapeMonitorWidth() float32 {
	return phoneControlGutterWidth()
}

// phonePortraitMonitorWidth 保持竖屏悬浮性能面板原有宽度，不随横屏操作栏一起变窄。
func phonePortraitMonitorWidth() float32 {
	if phoneCompactLayout() {
		return 108
	}
	return 120
}

func (a *App) phoneMouseOverlay(v *phoneViewer) {
	compact := phoneCompactLayout()
	portrait := phonePortraitLayout()
	windowSize := ui.Current().Size()
	size := phoneRoundSize(compact)
	groupW, groupH := size*2+8, size
	clamp := func(value, low, high float32) float32 {
		if value < low {
			return low
		}
		if value > high {
			return high
		}
		return value
	}
	bounds := func() (float32, float32) {
		size := windowSize.Get()
		w, h := size.Width, size.Height
		if portrait && v.tools.Peek() {
			// 竖屏底栏高度：上下各 7 DIP 内边距，加按钮高度 46 DIP。
			h -= 60
		}
		return max(0, w), max(0, h)
	}
	ui.Show(func() bool { return v.actions.Get() && v.control.Get() }, func() {
		var drag struct {
			active, moved, suppress bool
			start, origin           ui.Point
			w, h                    float32
		}
		var group ui.Element
		move := func(dx, dy float32) {
			if drag.w <= 0 || drag.h <= 0 {
				return
			}
			availW, availH := bounds()
			x := clamp(drag.origin.X+dx, 8, max(8, availW-drag.w-8))
			y := clamp(drag.origin.Y+dy, 8, max(8, availH-drag.h-8))
			v.mousePos.Set(phoneMousePosition{X: x, Y: y, Placed: true})
		}
		pointer := func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button != 0 {
					return
				}
				b := group.Bounds()
				drag = struct {
					active, moved, suppress bool
					start, origin           ui.Point
					w, h                    float32
				}{active: true, start: ev.Window, origin: ui.Point{X: b.X, Y: b.Y}, w: b.W, h: b.H}
			case ui.PointerMove:
				if !drag.active || ev.Button != 0 {
					return
				}
				dx, dy := ev.Window.X-drag.start.X, ev.Window.Y-drag.start.Y
				if !drag.moved {
					if dx*dx+dy*dy < 16 {
						return
					}
					drag.moved, drag.suppress = true, true
				}
				move(dx, dy)
			case ui.PointerRelease:
				if !drag.active {
					return
				}
				if drag.moved {
					move(ev.Window.X-drag.start.X, ev.Window.Y-drag.start.Y)
				}
				drag.active = false
			case ui.PointerCancel:
				drag.active = false
			}
		}
		click := func(button byte) func() {
			return func() {
				if drag.suppress {
					drag.suppress = false
					return
				}
				v.simulatedClick(button)
			}
		}
		showButtons := func() {
			group = ui.Row().Style(s.Position(s.Absolute), s.Gap(8), s.Align(s.Center), s.Dynamic(func() s.Attr {
				if p := v.mousePos.Get(); p.Placed {
					availW, availH := bounds()
					x := clamp(p.X, 8, max(8, availW-groupW-8))
					y := clamp(p.Y, 8, max(8, availH-groupH-8))
					return s.Of(s.Left(x), s.Top(y))
				}
				if portrait {
					return s.Of(s.Left(s.Percent(50)), s.TranslatePercent(-50, 0), s.Bottom(8))
				}
				return s.Of(s.Left(s.Percent(50)), s.TranslatePercent(-50, 0), s.Bottom(20))
			}))
			group.Children(func() {
				phoneRoundButton("左键", iconMouseLeft, click(0), compact, pointer)
				phoneRoundButton("右键", iconMouseRight, click(2), compact, pointer)
			})
		}
		if portrait {
			// 竖屏：两个鼠标键默认居中，滚轮单独贴右侧。
			ui.Show(v.showVirtualMouse.Get, showButtons)
			ui.Show(v.showWheel.Get, func() {
				ui.Box().Style(s.Position(s.Absolute), s.Right(12), s.Bottom(8)).Children(func() {
					phoneScrollSlider(v, compact)
				})
			})
			return
		}
		// 横屏：左右键默认在画面底部居中，滚轮放到右侧操作栏左边，避免与按钮重叠。
		ui.Show(v.showVirtualMouse.Get, showButtons)
		ui.Show(v.showWheel.Get, func() {
			ui.Box().Style(s.Position(s.Absolute), s.Right(phoneControlGutterWidth()+12), s.Top(s.Percent(50)), s.TranslatePercent(0, -50)).Children(func() {
				phoneScrollSlider(v, compact)
			})
		})
	})
}

// nudgeWheel 给滚轮滑块一个短暂的上下位移反馈：向下滚时中心块下移，
// 向上滚时上移，随后自动弹回居中。
func (v *phoneViewer) nudgeWheel(delta float32) {
	offset := float32(0)
	switch {
	case delta > 0:
		offset = 1
	case delta < 0:
		offset = -1
	default:
		return
	}
	v.wheelNudge.Set(offset)
	v.wheelSeq++
	seq := v.wheelSeq
	post := v.echoPost
	if v.wheelTimer != nil {
		v.wheelTimer.Stop()
		v.wheelTimer = nil
	}
	if post == nil {
		return
	}
	v.wheelTimer = time.AfterFunc(200*time.Millisecond, func() {
		post(func() {
			if v.wheelSeq == seq {
				v.wheelNudge.Set(0)
			}
		})
	})
}

// cancelWheelReset 暂停自动回弹，拖动期间滑块位置完全跟随手指。
func (v *phoneViewer) cancelWheelReset() {
	if v.wheelTimer != nil {
		v.wheelTimer.Stop()
		v.wheelTimer = nil
	}
	v.wheelSeq++
}

// wheelDragState 根据滑块偏离中心的距离决定方向与速度：越靠近箭头越快，
// 只有越过中心点才改变滚动方向。
func wheelDragState(offset float32) (dir, speed float32) {
	const deadzone = float32(0.02)
	switch {
	case offset > deadzone:
		return 1, min(float32(1), offset)
	case offset < -deadzone:
		return -1, min(float32(1), -offset)
	default:
		return 0, 0
	}
}

func (v *phoneViewer) clearWheelNudge() {
	if v.wheelTimer != nil {
		v.wheelTimer.Stop()
		v.wheelTimer = nil
	}
	v.wheelSeq++
	v.wheelNudge.Set(0)
}

// startWheelRepeat 在手指按住滑块拖动期间持续发送滚轮步进，速度按拖动距离
// 缩放：箭头位置为原速度，一半位置为半速；直到 stopWheelRepeat（抬手或停止会话）。
func (v *phoneViewer) startWheelRepeat(dir, speed float32) {
	if dir == 0 || speed <= 0 || !v.control.Peek() {
		v.stopWheelRepeat()
		return
	}
	speed = min(float32(1), speed)
	if v.wheelRepeat != nil && v.wheelRepeatDir == dir {
		v.wheelRepeatSpeed = speed
		return
	}
	v.stopWheelRepeat()
	v.wheelRepeatDir = dir
	v.wheelRepeatSpeed = speed
	v.wheelRepeatSeq++
	seq := v.wheelRepeatSeq
	post := v.echoPost
	if post == nil {
		return
	}
	const interval = 70 * time.Millisecond
	var schedule func()
	schedule = func() {
		v.wheelRepeat = time.AfterFunc(interval, func() {
			post(func() {
				if v.wheelRepeatSeq != seq || v.wheelRepeatDir == 0 {
					return
				}
				if !v.viewing.Peek() || !v.control.Peek() {
					v.stopWheelRepeat()
					return
				}
				v.sendScrollPacket(v.wheelRepeatDir * 120 * v.wheelRepeatSpeed)
				schedule()
			})
		})
	}
	schedule()
}

func (v *phoneViewer) stopWheelRepeat() {
	v.wheelRepeatSeq++
	v.wheelRepeatDir = 0
	v.wheelRepeatSpeed = 0
	if v.wheelRepeat != nil {
		v.wheelRepeat.Stop()
		v.wheelRepeat = nil
	}
}

type phoneCursorIconSpec struct {
	svg    *ui.SVG
	cx, cy float32
}

func phoneCursorSVG(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24">` + body + `</svg>`))
}

// 光标图形直接采用 TailRemote 的 touchCursor SVG 与热点坐标，保持同样的
// 箭头、手型、I 形、缩放、移动、准星和禁止符号外观。
var phoneCursorIcons = map[string]phoneCursorIconSpec{
	"default":     {phoneCursorSVG(`<path d="M4 2.5L4 19.2L8.4 14.9L11.6 21.4L14.2 20.1L11 13.7L17.2 13.7Z" fill="#111114" stroke="#ffffff" stroke-width="1.65" stroke-linejoin="round"/>`), 3.8, 2.3},
	"pointer":     {phoneCursorSVG(`<path d="M8.2 11.2V3.3a1.45 1.45 0 0 1 2.9 0v5.1h.6a1.35 1.35 0 0 1 2.4.7h.5a1.35 1.35 0 0 1 2.3.8h.3a1.35 1.35 0 0 1 2.3 1v3.7c0 3.7-2.4 6.2-5.9 6.2H11c-2.1 0-3.7-1-4.8-2.9l-2.3-3.8a1.45 1.45 0 0 1 2.4-1.6l1.9 2.2Z" fill="#ffffff" stroke="#111114" stroke-width="1.2" stroke-linejoin="round"/><path d="M11.3 9.2v2.9M14.1 9.8v2.5M16.9 10.6v2" fill="none" stroke="#111114" stroke-width="0.95" stroke-linecap="round"/>`), 9.2, 2.2},
	"text":        {phoneCursorSVG(`<path d="M9 4h6M9 20h6M12 4v16" fill="none" stroke="#ffffff" stroke-width="3.4" stroke-linecap="round"/><path d="M9 4h6M9 20h6M12 4v16" fill="none" stroke="#111114" stroke-width="1.6" stroke-linecap="round"/>`), 12, 12},
	"grab":        {phoneCursorSVG(`<path d="M7.8 11.8V6.1a1.35 1.35 0 0 1 2.7 0v3.7h.3V4.9a1.35 1.35 0 0 1 2.7 0v4.9h.3V5.8a1.35 1.35 0 0 1 2.7 0v4.4h.3V7.6a1.35 1.35 0 0 1 2.6 0v6.6c0 3.5-2.3 6-5.8 6h-2.4c-2.1 0-3.7-1-4.8-2.8l-1.9-3.1a1.4 1.4 0 0 1 2.3-1.6l1 1.3Z" fill="#ffffff" stroke="#111114" stroke-width="1.15" stroke-linejoin="round"/><path d="M10.6 9.8v2.4M13.6 9.8v2.4M16.6 10.2v2.2" fill="none" stroke="#111114" stroke-width="0.9" stroke-linecap="round"/>`), 12, 11},
	"grabbing":    {phoneCursorSVG(`<path d="M7.5 11.4V9.3a1.35 1.35 0 0 1 2.7 0v-.5a1.35 1.35 0 0 1 2.7 0v.2a1.35 1.35 0 0 1 2.7 0v.6a1.35 1.35 0 0 1 2.6 0v4.8c0 3.2-2.2 5.4-5.5 5.4h-2.4c-2.1 0-3.6-1-4.6-2.7l-1.3-2.3a1.35 1.35 0 0 1 2.3-1.4l.8 1Z" fill="#ffffff" stroke="#111114" stroke-width="1.15" stroke-linejoin="round"/><path d="M10.3 9.8v2.2M13 9.8v2.2M15.7 10.2v2" fill="none" stroke="#111114" stroke-width="0.9" stroke-linecap="round"/>`), 12, 12},
	"ew-resize":   {phoneCursorSVG(`<path d="M3 12l4-3.5V11h10V8.5L21 12l-4 3.5V13H7v2.5Z" fill="#111114" stroke="#ffffff" stroke-width="1.4" stroke-linejoin="round"/>`), 12, 12},
	"ns-resize":   {phoneCursorSVG(`<path d="M12 3l3.5 4H13v10h2.5L12 21l-3.5-4H11V7H8.5Z" fill="#111114" stroke="#ffffff" stroke-width="1.4" stroke-linejoin="round"/>`), 12, 12},
	"nwse-resize": {phoneCursorSVG(`<g transform="rotate(45 12 12)"><path d="M3 12l4-3.5V11h10V8.5L21 12l-4 3.5V13H7v2.5Z" fill="#111114" stroke="#ffffff" stroke-width="1.4" stroke-linejoin="round"/></g>`), 12, 12},
	"nesw-resize": {phoneCursorSVG(`<g transform="rotate(-45 12 12)"><path d="M3 12l4-3.5V11h10V8.5L21 12l-4 3.5V13H7v2.5Z" fill="#111114" stroke="#ffffff" stroke-width="1.4" stroke-linejoin="round"/></g>`), 12, 12},
	"move":        {phoneCursorSVG(`<path d="M12 2.5l3 3.2h-2v4.3h4.3V8l3.2 3-3.2 3v-2H13v4.3h2L12 21.5l-3-3.2h2V14H6.7v2L3.5 13l3.2-3v2H11V5.7H9Z" fill="#111114" stroke="#ffffff" stroke-width="1.25" stroke-linejoin="round"/>`), 12, 12},
	"crosshair":   {phoneCursorSVG(`<path d="M12 4v16M4 12h16" stroke="#ffffff" stroke-width="3.2" stroke-linecap="round"/><path d="M12 4v16M4 12h16" stroke="#111114" stroke-width="1.5" stroke-linecap="round"/>`), 12, 12},
	"not-allowed": {phoneCursorSVG(`<circle cx="12" cy="12" r="7.5" fill="#111114" fill-opacity="0.85" stroke="#ffffff" stroke-width="1.7"/><path d="M7.2 7.2l9.6 9.6" stroke="#f87171" stroke-width="2" stroke-linecap="round"/>`), 12, 12},
}

// drawPhoneCursor 按 Contain 画面实际区域绘制本地指针。宿主不再把光标编码进
// 视频，本地光标形状由宿主通过数据通道通知，直接复用 TailRemote 的光标 SVG。
func drawPhoneCursor(p *ui.Painter, box ui.Rect, echo phoneCursorEcho, shape string, embedded bool, w, h int) {
	if embedded || !echo.Visible || w <= 0 || h <= 0 || box.W <= 0 || box.H <= 0 {
		return
	}
	vw, vh := videoRectSize(box.W, box.H, w, h)
	left, top := box.X+(box.W-vw)/2, box.Y+(box.H-vh)/2
	px := left + max(0, min(1, echo.X))*vw
	py := top + max(0, min(1, echo.Y))*vh
	// TailRemote 的 #touchCursor 宽 24px，未缩放视口下 transform scale 为 0.42；
	// 这里使用相同的有效尺寸，避免本地光标比 TailRemote 明显偏大。
	const cursorScale = 0.42
	spec, ok := phoneCursorIcons[shape]
	if !ok {
		spec = phoneCursorIcons["default"]
	}
	size := float32(24 * cursorScale)
	rect := ui.Rect{X: px - spec.cx*cursorScale, Y: py - spec.cy*cursorScale, W: size, H: size}
	p.Icon(spec.svg, ui.Rect{X: rect.X + 0.45, Y: rect.Y + 0.65, W: size, H: size}, s.RGBA(0, 0, 0, .32))
	p.Image(spec.svg, rect, ui.Contain)
}

// phonePortraitMonitor 把完整性能面板固定在竖屏画面右上角。
func (a *App) phonePortraitMonitor(v *phoneViewer) {
	ui.Box().Style(s.Position(s.Absolute), s.Right(18), s.Top(20), s.NoShrink(true)).Children(func() {
		qualityui.RailMonitor(func() string {
			if v.directRoute {
				return "局域网直连"
			}
			return sessionRoute(a.Peers.Get(), v.peer, v.lan)
		}, v.report.Get, phonePortraitMonitorWidth())
	})
}

// openMousePanel 打开鼠标设置弹窗并收起其它弹窗。
func openMousePanel(v *phoneViewer) {
	v.actionOpen.Set(false)
	v.qualityOpen.Set(false)
	v.orientationOpen.Set(false)
	v.moreOpen.Set(false)
	v.desktopOpen.Set(false)
	v.mouseOpen.Set(true)
}

// phoneLandscapeMonitor 把完整性能面板固定在横屏左上角，悬浮在画面上方并留出外边距。
func (a *App) phoneLandscapeMonitor(v *phoneViewer) {
	ui.Box().Style(s.Position(s.Absolute), s.Left(10), s.Top(10), s.NoShrink(true)).Children(func() {
		ui.Column().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
			qualityui.LeftRailMonitor(func() string {
				if v.directRoute {
					return "局域网直连"
				}
				return sessionRoute(a.Peers.Get(), v.peer, v.lan)
			}, v.report.Get, phoneLandscapeMonitorWidth())
			a.phoneScreenQuickSwitch(v, false)
		})
	})
}

// phoneScreenQuickSwitch 在远控画面上显示多屏快捷切换入口：每个按钮是一个
// 带序号（1、2…）的显示器图标，点击直接切换被控端当前画面。
func (a *App) phoneScreenQuickSwitch(v *phoneViewer, portrait bool) {
	ui.Show(func() bool {
		list := v.displays.Get()
		return list != nil && len(list.Screens) > 1
	}, func() {
		ui.Dynamic(func() {
			list := v.displays.Get()
			if list == nil || len(list.Screens) <= 1 {
				return
			}
			active := v.activeScreen.Get()
			busy := v.desktopBusy.Get()
			style := s.Of(s.Gap(6), s.Align(s.Center), s.NoShrink(true))
			if portrait {
				style = s.Of(style, s.Position(s.Absolute), s.Top(12), s.Left(s.Percent(50)), s.TranslatePercent(-50, 0),
					s.Width(ui.Current().Size().Get().Width-24), s.Justify(s.Center), s.Wrap(true))
			}
			ui.Row().Label("屏幕快捷切换").Style(style).Children(func() {
				for i, screen := range list.Screens {
					a.phoneScreenQuickButton(v, i+1, screen, screen.ID == active, busy)
				}
			})
		})
	})
}

func (a *App) phoneScreenQuickButton(v *phoneViewer, number int, screen remote.Screen, active, busy bool) {
	ink := phoneAccent
	bg, border := phoneAccentSoft, phoneAccentLine
	if active {
		bg, border = phoneGlassBg, phoneGlassBorder
		ink = phoneGlassInk
	}
	ui.ButtonBase().Label(fmt.Sprintf("切换屏幕 %d", number)).Tooltip(screen.Name).Disabled(busy).Style(s.Of(
		s.Width(38), s.Height(34), s.Padding(0), s.Radius(10), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
		s.Background(bg), s.BorderWidth(1), s.BorderColor(border),
		s.Shadow(s.BoxShadow{Y: 2, Blur: 8, Color: phoneGlassShadow}),
		s.Hover(s.Background(phoneGlassHover)), s.Pressed(s.Background(phoneGlassPressed), s.BorderColor(phoneAccentLine)),
		s.Disabled(s.Opacity(.5)),
	)).OnClick(func() {
		if active || busy {
			return
		}
		v.desktopNotice.Set("")
		if v.sendDisplayRequest(remote.Message{Type: "screen-switch", ScreenID: screen.ID}) {
			v.desktopBusy.Set(true)
		}
	}).Children(func() {
		ui.Box().Style(s.Width(24), s.Height(24), s.Position(s.Relative), s.NoShrink(true)).Children(func() {
			ui.Icon(iconMonitor).Style(s.FontSize(22), s.TextColor(ink))
			ui.Text(fmt.Sprintf("%d", number)).Style(s.Of(
				s.Position(s.Absolute), s.Left(0), s.Top(4), s.Width(24),
				s.FontSize(8), s.FontWeight(s.Bold), s.TextAlign(s.Center), s.TextColor(ink), s.MaxLines(1),
			))
		})
	})
}

func (a *App) phoneControllerRail(v *phoneViewer) {
	compact := phoneCompactLayout()
	gutter := phoneControlGutterWidth()
	verticalPadding := float32(32)
	if compact {
		verticalPadding = 22
	}
	// 操作栏透明覆盖在整屏右侧，四周留出上下边距后四个按钮等间距平铺。
	ui.Column().Style(s.Position(s.Absolute), s.Right(0), s.Top(0), s.Bottom(0), s.Width(gutter),
		s.Padding(verticalPadding, 0), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
		phoneRailButton("操作", iconConfig, func() {
			v.qualityOpen.Set(false)
			v.orientationOpen.Set(false)
			v.mouseOpen.Set(false)
			v.moreOpen.Set(false)
			v.desktopOpen.Set(false)
			v.actionOpen.Set(!v.actionOpen.Peek())
		}, compact)
		ui.Show(v.control.Get, func() {
			phoneRailButton("键盘", iconInput, func() {
				v.qualityOpen.Set(false)
				v.orientationOpen.Set(false)
				v.mouseOpen.Set(false)
				v.moreOpen.Set(false)
				v.desktopOpen.Set(false)
				v.keyboard.Set(!v.keyboard.Peek())
				v.actionOpen.Set(false)
			}, compact)
			phoneRailButton("返回桌面", iconDesktop, func() { v.keyShortcut("MetaLeft", "KeyD") }, compact)
			phoneRailButton("显示所有窗口", iconWindowsAll, func() { v.keyShortcut("MetaLeft", "Tab") }, compact)
		})
	})
}

// phoneControllerDock 是竖屏底部操作栏。
func (a *App) phoneControllerDock(v *phoneViewer) {
	compact := phoneCompactLayout()
	ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Padding(7, 8), s.Background(phonePanelBg), s.BorderWidth(1), s.BorderColor(phonePanelBorder), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		phoneDockButton("操作", iconConfig, func() {
			v.qualityOpen.Set(false)
			v.orientationOpen.Set(false)
			v.mouseOpen.Set(false)
			v.moreOpen.Set(false)
			v.desktopOpen.Set(false)
			v.actionOpen.Set(!v.actionOpen.Peek())
		}, compact)
		ui.Show(v.control.Get, func() {
			phoneDockButton("键盘", iconInput, func() {
				v.qualityOpen.Set(false)
				v.orientationOpen.Set(false)
				v.mouseOpen.Set(false)
				v.moreOpen.Set(false)
				v.desktopOpen.Set(false)
				v.keyboard.Set(!v.keyboard.Peek())
				v.actionOpen.Set(false)
			}, compact)
			phoneDockButton("返回桌面", iconDesktop, func() { v.keyShortcut("MetaLeft", "KeyD") }, compact)
			phoneDockButton("显示所有窗口", iconWindowsAll, func() { v.keyShortcut("MetaLeft", "Tab") }, compact)
		})
	})
}

// phoneDockButton 用于竖屏底部操作栏：按钮按剩余宽度均分，避免窄屏上文字被裁切。
func phoneDockButton(label string, glyph *ui.SVG, click func(), compact bool) {
	height, font, iconSize := float32(50), float32(10.5), float32(20)
	if compact {
		height, font, iconSize = 46, 9.5, 18
	}
	ui.ButtonBase().Label(label).Style(s.Of(
		s.Grow(1), s.MinWidth(0), s.Height(height), s.Padding(4, 2), s.Gap(2), s.Direction(s.Vertical), s.Radius(10),
		s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(phoneAccentSoft)),
		s.Pressed(s.Background(phoneAccentSoft), s.Opacity(.68)),
		s.TextColor(phoneInk),
	)).OnClick(click).Children(func() {
		ui.Icon(glyph).Style(s.FontSize(iconSize), s.TextColor(phoneInk))
		ui.Text(label).Style(s.FontSize(font), s.TextColor(phoneInk), s.MaxLines(1), s.TextAlign(s.Center))
	})
}

// phoneActionPanel 参考主流远控应用的悬浮操作面板：顶部是退出、旋转、全屏三个
// 小按钮，中间是“显示”“鼠标”“虚拟桌面”“更多”入口，高度随内容自适应。
func (a *App) phoneActionPanel(v *phoneViewer) {
	compact := phoneCompactLayout()
	panelWidth := float32(344)
	if compact {
		panelWidth = 336
	}
	if available := ui.Current().Size().Get().Width - 24; panelWidth > available {
		panelWidth = max(250, available)
	}
	ui.Column().Style(phoneOverlayPanel, s.Width(panelWidth), s.Padding(14), s.Gap(10), s.Radius(18)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Justify(s.Start)).Children(func() {
			phonePanelTopButton("退出", iconPower, true, func() {
				v.actionOpen.Set(false)
				a.resetRemote()
			}, compact)
			phonePanelTopButton("旋转", iconRotate, false, func() {
				v.actionOpen.Set(false)
				v.orientationOpen.Set(true)
			}, compact)
			phonePanelTopButton("全屏", iconMonitor, false, func() {
				v.keyboard.Set(false)
				v.actionOpen.Set(false)
				v.tools.Set(false)
			}, compact)
		})
		phonePanelMenuItem("显示", "帧率、分辨率与码率", iconMonitor, func() {
			// 操作面板与显示面板不能同时显示，进入画质页前先收起操作面板。
			v.actionOpen.Set(false)
			v.qualityOpen.Set(true)
		})
		phonePanelMenuItem("鼠标", "虚拟鼠标与滚轮", iconMouse, func() {
			openMousePanel(v)
		})
		phonePanelMenuItem("桌面", "选择桌面、新增与分辨率", iconMonitor, func() {
			v.actionOpen.Set(false)
			v.desktopOpen.Set(true)
			v.desktopStep.Set("list")
			v.desktopTarget.Set(0)
			v.desktopBusy.Set(false)
			v.desktopNotice.Set("")
			v.sendDisplayRequest(remote.Message{Type: "screens"})
		})
		phonePanelMenuItem("更多", "锁屏、隐私屏与传输", iconConfig, func() {
			v.actionOpen.Set(false)
			v.moreOpen.Set(true)
		})
	})
}

// phoneBackButton 是二级面板左上角的返回按钮。
func phoneBackButton(click func()) {
	ui.ButtonBase().Label("返回操作").Style(s.Width(32), s.Height(32), s.Radius(10), s.Align(s.Center), s.Justify(s.Center),
		s.Cursor(s.CursorPointer), s.Background(phoneCardBg), s.BorderWidth(1), s.BorderColor(phoneCardBorder),
		s.Hover(s.Background(phoneAccentSoft)), s.Pressed(s.Background(phoneAccentSoft), s.Opacity(.7))).OnClick(click).Children(func() {
		ui.Text("‹").Style(s.FontSize(24), s.FontWeight(s.Semibold), s.TextColor(phoneInk))
	})
}

// phonePanelHeader 是二级面板（鼠标、更多设置、屏幕方向）的标题栏。
func phonePanelHeader(title, hint string, glyph *ui.SVG, onBack func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9)).Children(func() {
		phoneBackButton(onBack)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(phoneInk))
			ui.Text(hint).Style(s.FontSize(10.5), s.TextColor(phoneMuted), s.MaxLines(1))
		})
		ui.Icon(glyph).Style(s.FontSize(18), s.TextColor(phoneAccent))
	})
}

// phoneMousePanel 是工具栏“鼠标”按钮弹出的设置：屏幕触摸与鼠标指针两个页签。
func (a *App) phoneMousePanel(v *phoneViewer) {
	compact := phoneCompactLayout()
	panelWidth := float32(344)
	if compact {
		panelWidth = 336
	}
	if available := ui.Current().Size().Get().Width - 24; panelWidth > available {
		panelWidth = max(250, available)
	}
	ui.Column().Style(phoneOverlayPanel, s.Width(panelWidth), s.Padding(14), s.Gap(10), s.Radius(18)).Children(func() {
		phonePanelHeader("鼠标", "屏幕触摸与鼠标指针", iconMouse, func() {
			v.mouseOpen.Set(false)
			v.actionOpen.Set(true)
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Padding(3), s.Radius(11), s.Background(phoneCardBg),
			s.BorderWidth(1), s.BorderColor(phoneCardBorder)).Children(func() {
			a.phoneMouseTab(v, "屏幕触摸", "touch")
			a.phoneMouseTab(v, "鼠标指针", "pointer")
		})
		ui.Dynamic(func() {
			pointer := v.mouseTab.Get() == "pointer"
			phoneSwitchRow("显示虚拟鼠标", "在画面上显示左键、右键按钮", iconMouse, v.showVirtualMouse, nil, nil)
			if pointer {
				phoneSwitchRow("滚轮", "在画面上显示滚轮滑块", iconMouseWheel, v.showWheel, nil, nil)
			}
		})
	})
}

func (a *App) phoneMouseTab(v *phoneViewer, label, mode string) {
	selected := func() bool { return v.mouseTab.Get() == mode }
	ui.ButtonBase().Label(label).Checked(selected).Style(s.Grow(1), s.MinWidth(0), s.Height(34), s.Radius(8),
		s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.TextColor(phoneMuted),
		s.FontSize(12), s.FontWeight(s.Medium), s.Hover(s.Background(phoneAccentSoft)),
		s.Pressed(s.Opacity(.68)), s.Checked(s.Background(phoneAccent), s.TextColor(phoneAccentInk))).
		OnClick(func() {
			v.mouseTab.Set(mode)
			if mode != "touch" {
				mode = "pointer"
			}
			if a.Prefs.PhoneMouse != mode {
				a.Prefs.PhoneMouse = mode
				a.savePrefs()
			}
		}).Children(func() { ui.Text(label).Style(s.MaxLines(1)) })
}

// phoneMorePanel 是“更多”入口弹出的会话选项。
func (a *App) phoneMorePanel(v *phoneViewer) {
	compact := phoneCompactLayout()
	panelWidth := float32(344)
	if compact {
		panelWidth = 336
	}
	if available := ui.Current().Size().Get().Width - 24; panelWidth > available {
		panelWidth = max(250, available)
	}
	ui.Column().Style(phoneOverlayPanel, s.Width(panelWidth), s.Padding(14), s.Gap(8), s.Radius(18)).Children(func() {
		phonePanelHeader("更多设置", "远程会话选项", iconConfig, func() {
			v.moreOpen.Set(false)
			v.actionOpen.Set(true)
		})
		phoneSwitchRow("断开后锁屏", "会话结束后锁定被控端", iconPower, v.lockAfter, v.sendPrefs,
			func() bool { return v.control.Get() && v.lockAfterSupported.Get() })
		phoneSwitchRow("隐私屏", "被控端显示黑屏，仅保留远程画面", iconEyeOff, v.privacyScreen, v.sendPrefs,
			func() bool { return v.control.Get() && v.privacySupported.Get() })
		phoneSwitchRow("同步剪切板", "允许手机与电脑同步复制文本", iconEdit, v.syncClipboard, func() {
			v.clipEnabled.Set(v.clipAllowed && v.syncClipboard.Peek())
		}, func() bool { return v.control.Get() && v.clipAllowed })
		phoneSwitchRow("允许传输文件", "允许剪贴板传输文件", iconDownload, v.allowFiles, v.sendPrefs,
			func() bool { return v.control.Get() && v.clipAllowed })
		ui.Dynamic(func() {
			if !v.control.Get() || v.session == nil {
				return
			}
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.MarginTop(2), s.Background(phonePanelBorder))
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				phonePanelSmallButton("重启电脑", func() {
					v.powerKind.Set("restart")
					v.powerAsk.Set(true)
				})
				phonePanelSmallButton("关闭电脑", func() {
					v.powerKind.Set("shutdown")
					v.powerAsk.Set(true)
				})
			})
		})
	})
}

func phonePanelSmallButton(label string, click func()) {
	ui.ButtonBase().Label(label).Style(s.Grow(1), s.Height(42), s.Radius(11), s.Align(s.Center), s.Justify(s.Center),
		s.Cursor(s.CursorPointer), s.Background(phoneCardBg), s.BorderWidth(1), s.BorderColor(phoneCardBorder),
		s.TextColor(phoneInk), s.Hover(s.Background(phoneAccentSoft)), s.Pressed(s.Background(phoneAccentSoft), s.Opacity(.7))).OnClick(click).Children(func() {
		ui.Text(label).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(phoneInk), s.MaxLines(1))
	})
}

func phoneSwitchRow(label, hint string, glyph *ui.SVG, sig *ui.Signal[bool], change func(), supported func() bool) {
	enabled := supported == nil || supported()
	background, border, iconBackground := phoneCardBg, phoneCardBorder, phoneAccentSoft
	titleColor, hintColor, iconColor := phoneInk, phoneMuted, phoneAccent
	if !enabled {
		background, border, iconBackground = phoneCardBg, phoneCardBorder, phoneCardBorder.Alpha(.55)
		titleColor, hintColor, iconColor = phoneMuted, phoneMuted.Alpha(.82), phoneMuted
		hint = "当前被控端不支持"
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(54), s.Radius(13), s.Padding(0, 11), s.Align(s.Center), s.Gap(11),
		s.Background(background), s.BorderWidth(1), s.BorderColor(border)).Children(func() {
		ui.Box().Style(s.Width(32), s.Height(32), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			s.Background(iconBackground)).Children(func() {
			ui.Icon(glyph).Style(s.FontSize(18), s.TextColor(iconColor))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Align(s.Start)).Children(func() {
			ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(titleColor), s.MaxLines(1))
			ui.Text(hint).Style(s.FontSize(10), s.TextColor(hintColor), s.MaxLines(1))
		})
		if supported != nil && !enabled {
			ui.Text("暂不支持").Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(hintColor), s.NoShrink(true))
			return
		}
		sw := ui.Switch(sig, "").Label(label)
		if supported != nil {
			sw.Disabled(func() bool { return !supported() })
		}
		if change != nil {
			sw.OnChange(change)
		}
	})
}

// sendPrefs 把“更多设置”的变化即时发给正在进行的会话。
func (v *phoneViewer) sendPrefs() {
	if v.session == nil || v.session.Prefs == nil {
		return
	}
	prefs := phone.Prefs{Privacy: v.privacyScreen.Peek(), LockAfter: v.lockAfter.Peek(), AllowFiles: v.allowFiles.Peek()}
	select {
	case <-v.session.Prefs:
	default:
	}
	v.session.Prefs <- prefs
}

// requestPower 在当前已授权的手机远控会话里请求重启或关机。
func (v *phoneViewer) requestPower(action string) {
	if action != "restart" && action != "shutdown" || !v.control.Peek() || v.session == nil || v.session.Power == nil {
		return
	}
	select {
	case v.session.Power <- action:
	default:
	}
}

// phoneOrientationPanel 是“旋转”按钮弹出的方向设置页，高度与画质面板一致。
func (a *App) phoneOrientationPanel(v *phoneViewer) {
	compact := phoneCompactLayout()
	panelWidth := float32(344)
	if compact {
		panelWidth = 336
	}
	if available := ui.Current().Size().Get().Width - 24; panelWidth > available {
		panelWidth = max(250, available)
	}
	ui.Column().Style(phoneOverlayPanel, s.Width(panelWidth), s.MinHeight(qualityui.CompactPanelHeight), s.Padding(14),
		s.Gap(10), s.Radius(18), s.Justify(s.Center)).Children(func() {
		phonePanelHeader("屏幕旋转", "自动、横屏或竖屏", iconRotate, func() {
			v.orientationOpen.Set(false)
			v.actionOpen.Set(true)
		})
		phoneOrientationOption(v, "自动", "跟随设备方向", "auto", iconRotate)
		phoneOrientationOption(v, "横屏", "锁定为横屏", "landscape", iconLandscape)
		phoneOrientationOption(v, "竖屏", "锁定为竖屏", "portrait", iconPortrait)
	})
}

func phoneOrientationOption(v *phoneViewer, label, hint, mode string, glyph *ui.SVG) {
	selected := func() bool { return v.orientation.Get() == mode }
	ui.ButtonBase().Label(label).Checked(selected).Style(s.Width(s.Fill), s.Height(52), s.Radius(13), s.Padding(0, 11), s.Align(s.Center), s.Gap(11),
		s.Cursor(s.CursorPointer), s.Background(phoneCardBg), s.BorderWidth(1), s.BorderColor(phoneCardBorder),
		s.Hover(s.Background(phoneAccentSoft)), s.Pressed(s.Background(phoneAccentSoft), s.Opacity(.75)),
		s.Checked(s.Background(phoneAccentSoft), s.BorderColor(phoneAccentLine))).
		OnClick(func() {
			v.setOrientation(mode)
			v.orientationOpen.Set(false)
		}).Children(func() {
		ui.Box().Style(s.Width(32), s.Height(32), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			s.Background(phoneAccentSoft)).Children(func() {
			ui.Icon(glyph).Style(s.FontSize(18), s.TextColor(phoneAccent))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Align(s.Start)).Children(func() {
			ui.Text(label).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(phoneInk), s.MaxLines(1))
			ui.Text(hint).Style(s.FontSize(10), s.TextColor(phoneMuted), s.MaxLines(1))
		})
		ui.Show(selected, func() {
			ui.Text("✓").Style(s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(phoneAccent))
		})
	})
}

// sendDisplayRequest 把虚拟桌面操作发给正在运行的会话。
func (v *phoneViewer) sendDisplayRequest(msg remote.Message) bool {
	if v.session == nil || v.session.DisplayRequests == nil {
		v.desktopNotice.Set("当前会话未就绪")
		return false
	}
	select {
	case v.session.DisplayRequests <- msg:
		return true
	default:
		v.desktopNotice.Set("操作过于频繁，请稍后再试")
		return false
	}
}

func displayScreenByID(list *remote.DisplayList, id uint32) (remote.Screen, bool) {
	if list == nil {
		return remote.Screen{}, false
	}
	for _, screen := range list.Screens {
		if screen.ID == id {
			return screen, true
		}
	}
	return remote.Screen{}, false
}

// applyPhoneDisplays 合并宿主返回的屏幕列表、当前桌面与操作结果。
func (a *App) applyPhoneDisplays(v *phoneViewer, event string, msg remote.Message) {
	list := msg.Displays
	if list != nil && list.Valid() {
		v.displays.Set(list)
	}
	if msg.ActiveScreen != 0 {
		v.activeScreen.Set(msg.ActiveScreen)
	}
	if cur, ok := displayScreenByID(list, v.activeScreen.Peek()); !ok || cur.ID == 0 {
		if list != nil && list.Valid() {
			v.activeScreen.Set(list.Screens[0].ID)
		}
	}
	switch event {
	case "virtual-added":
		// 新增虚拟桌面后自动切换到新桌面。
		if msg.ScreenID != 0 && v.sendDisplayRequest(remote.Message{Type: "screen-switch", ScreenID: msg.ScreenID}) {
			v.desktopBusy.Set(true)
		} else {
			v.desktopBusy.Set(false)
		}
	case "screen-switched":
		v.desktopBusy.Set(false)
		v.desktopNotice.Set("")
		if msg.ScreenID != 0 {
			v.activeScreen.Set(msg.ScreenID)
		}
	case "virtual-updated", "virtual-removed", "screens":
		v.desktopBusy.Set(false)
		v.desktopNotice.Set("")
		if v.desktopStep.Peek() == "resize" {
			v.desktopStep.Set("list")
			v.desktopTarget.Set(0)
		}
	case "screen-error":
		v.desktopBusy.Set(false)
		v.desktopNotice.Set(msg.Reason)
		if msg.Reason != "" {
			a.Toast.Set(msg.Reason)
		}
		if v.desktopStep.Peek() == "resize" {
			v.desktopStep.Set("list")
			v.desktopTarget.Set(0)
		}
	}
}

func phoneModeLabel(mode remote.ScreenMode) string {
	return fmt.Sprintf("%d × %d", mode.Width, mode.Height)
}

func phoneDesktopModes(list *remote.DisplayList) []remote.ScreenMode {
	if list != nil && len(list.Modes) > 0 {
		return list.Modes
	}
	return remote.DefaultVirtualModes()
}

// phoneControllerMode 返回安卓控制端的物理屏幕分辨率。
func phoneControllerMode(c *ui.Context) remote.ScreenMode {
	size := c.Size().Get()
	scale := c.Scale().Get()
	if scale <= 0 {
		scale = 1
	}
	w := int(size.Width*scale + 0.5)
	h := int(size.Height*scale + 0.5)
	if w > 7680 {
		w = 7680
	}
	if h > 4320 {
		h = 4320
	}
	if w > 1 {
		w &^= 1
	}
	if h > 1 {
		h &^= 1
	}
	return remote.ScreenMode{Width: w, Height: h}
}

// phoneVirtualDesktopPanel 是虚拟桌面管理面板：列出主屏与虚拟桌面，
// 支持切换当前桌面、新增虚拟桌面、单独设置分辨率及移除。
func (a *App) phoneVirtualDesktopPanel(v *phoneViewer) {
	compact := phoneCompactLayout()
	panelWidth := float32(344)
	if compact {
		panelWidth = 336
	}
	if available := ui.Current().Size().Get().Width - 24; panelWidth > available {
		panelWidth = max(250, available)
	}
	maxHeight := max(float32(220), ui.Current().Size().Get().Height-48)
	ui.Column().Style(phoneOverlayPanel, s.Width(panelWidth), s.MaxHeight(maxHeight), s.Padding(14), s.Gap(10), s.Radius(18)).Children(func() {
		ui.Dynamic(func() { a.phoneVirtualDesktopBody(v) })
	})
}

func (a *App) phoneVirtualDesktopBody(v *phoneViewer) {
	list := v.displays.Get()
	busy := v.desktopBusy.Get()
	switch v.desktopStep.Get() {
	case "add":
		a.phoneDesktopModePicker(v, "新增虚拟桌面", "选择新桌面的分辨率", 0, true, list)
		return
	case "resize":
		target := v.desktopTarget.Get()
		if screen, ok := displayScreenByID(list, target); ok {
			a.phoneDesktopModePicker(v, "桌面分辨率", screen.Name+" · "+phoneModeLabel(remote.ScreenMode{Width: screen.Width, Height: screen.Height}), target, false, list)
			return
		}
	}
	phonePanelHeader("虚拟桌面", "多桌面与独立分辨率", iconMonitor, func() {
		v.desktopOpen.Set(false)
		v.actionOpen.Set(true)
	})
	if list == nil || !list.Valid() {
		ui.Text("正在获取电脑桌面…").Style(s.FontSize(12), s.TextColor(phoneMuted))
		return
	}
	ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(max(float32(120), ui.Current().Size().Get().Height-220))).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
			for _, screen := range list.Screens {
				a.phoneDesktopRow(v, screen, screen.ID == v.activeScreen.Get(), busy)
			}
		})
	})
	if v.desktopNotice.Get() != "" {
		ui.Text(v.desktopNotice.Get()).Style(s.FontSize(11.5), s.TextColor(phoneDanger), s.MaxLines(2))
	}
	if busy {
		ui.Text("正在处理…").Style(s.FontSize(11), s.TextColor(phoneMuted))
	}
	canAdd := list.CanExtend && v.control.Get()
	if canAdd {
		ui.ButtonBase().Label("新增虚拟桌面").Disabled(busy).Style(s.Width(s.Fill), s.Height(46), s.Radius(12),
			s.Background(phoneAccent), s.TextColor(phoneAccentInk), s.FontSize(13), s.FontWeight(s.Medium),
			s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
			s.Hover(s.Opacity(.9)), s.Pressed(s.Opacity(.75)), s.Disabled(s.Opacity(.5))).
			OnClick(func() {
				v.desktopNotice.Set("")
				v.desktopStep.Set("add")
				v.desktopTarget.Set(0)
			}).Children(func() {
			ui.Text("＋ 新增虚拟桌面").Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(phoneAccentInk))
		})
	} else if !v.control.Get() {
		ui.Text("需要键鼠控制权限才能管理虚拟桌面").Style(s.FontSize(11), s.TextColor(phoneMuted))
	}
}

func (a *App) phoneDesktopRow(v *phoneViewer, screen remote.Screen, active, busy bool) {
	background := phoneCardBg
	border := phoneCardBorder
	if active {
		background = phoneAccentSoft
		border = phoneAccentLine
	}
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(56), s.Padding(0, 9), s.Gap(7), s.Radius(13), s.Align(s.Center),
		s.Background(background), s.BorderWidth(1), s.BorderColor(border)).Children(func() {
		ui.ButtonBase().Label("切换到 "+screen.Name).Disabled(busy || active).Style(s.Grow(1), s.MinWidth(0), s.Height(52), s.Padding(0),
			s.Background(s.Transparent), s.Align(s.Center), s.Gap(8), s.Cursor(s.CursorPointer)).
			OnClick(func() {
				if busy || active {
					return
				}
				v.desktopNotice.Set("")
				if v.sendDisplayRequest(remote.Message{Type: "screen-switch", ScreenID: screen.ID}) {
					v.desktopBusy.Set(true)
				}
			}).Children(func() {
			ui.Box().Style(s.Width(32), s.Height(32), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
				s.Background(phoneAccentSoft)).Children(func() {
				ui.Icon(iconMonitor).Style(s.FontSize(17), s.TextColor(phoneAccent))
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Align(s.Start)).Children(func() {
				title := screen.Name
				if screen.Primary {
					title = "主屏 · " + title
				}
				ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(phoneInk), s.MaxLines(1))
				meta := phoneModeLabel(remote.ScreenMode{Width: screen.Width, Height: screen.Height})
				if active {
					meta = "当前 · " + meta
				}
				ui.Text(meta).Style(s.FontSize(10.5), s.TextColor(phoneMuted), s.MaxLines(1))
			})
			if active {
				ui.Text("✓").Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(phoneAccent), s.NoShrink(true))
			}
		})
		if screen.Managed {
			ui.ButtonBase().Label("分辨率 "+screen.Name).Disabled(busy).Style(s.Height(34), s.Padding(0, 8), s.Radius(9),
				s.Background(phoneCardBg), s.BorderWidth(1), s.BorderColor(phoneCardBorder), s.TextColor(phoneInk),
				s.Cursor(s.CursorPointer), s.Hover(s.Background(phoneAccentSoft)), s.Pressed(s.Background(phoneAccentSoft), s.Opacity(.7)),
				s.Disabled(s.Opacity(.5))).OnClick(func() {
				v.desktopStep.Set("resize")
				v.desktopTarget.Set(screen.ID)
				v.desktopNotice.Set("")
			}).Children(func() {
				ui.Text("分辨率").Style(s.FontSize(10.5), s.FontWeight(s.Medium), s.TextColor(phoneInk), s.MaxLines(1))
			})
		}
		if screen.CanRemove {
			ui.ButtonBase().Label("移除 "+screen.Name).Disabled(busy).Style(s.Width(32), s.Height(34), s.Padding(0), s.Radius(9),
				s.Background(phoneDangerSoft), s.Cursor(s.CursorPointer), s.Align(s.Center), s.Justify(s.Center),
				s.Hover(s.Background(phoneDangerHover)), s.Pressed(s.Opacity(.7)), s.Disabled(s.Opacity(.5))).
				OnClick(func() {
					v.desktopNotice.Set("")
					if v.sendDisplayRequest(remote.Message{Type: "virtual-remove", ScreenID: screen.ID}) {
						v.desktopBusy.Set(true)
					}
				}).Children(func() {
				ui.Icon(iconTrash).Style(s.FontSize(15), s.TextColor(phoneDanger))
			})
		}
	})
}

func (a *App) phoneDesktopModePicker(v *phoneViewer, title, hint string, target uint32, adding bool, list *remote.DisplayList) {
	phonePanelHeader(title, hint, iconMonitor, func() {
		v.desktopStep.Set("list")
		v.desktopTarget.Set(0)
	})
	modes := phoneDesktopModes(list)
	busy := v.desktopBusy.Get()
	current := remote.ScreenMode{}
	if target != 0 {
		if screen, ok := displayScreenByID(list, target); ok {
			current = remote.ScreenMode{Width: screen.Width, Height: screen.Height}
		}
	}
	ctrl := phoneControllerMode(ui.Current())
	adaptive := remote.AdaptiveScreenMode(modes, ctrl.Width, ctrl.Height)
	pick := func(mode remote.ScreenMode) {
		if busy {
			return
		}
		v.desktopNotice.Set("")
		msg := remote.Message{Type: "virtual-resize", ScreenID: target, Width: mode.Width, Height: mode.Height}
		if adding {
			msg = remote.Message{Type: "virtual-add", Width: mode.Width, Height: mode.Height}
		}
		if v.sendDisplayRequest(msg) {
			v.desktopBusy.Set(true)
			v.desktopStep.Set("list")
			v.desktopTarget.Set(0)
		}
	}
	ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(max(float32(120), ui.Current().Size().Get().Height-190))).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
			// 自适应：按控制端物理分辨率匹配宿主支持的虚拟桌面模式。
			adaptiveSelected := !adding && current == adaptive
			ui.ButtonBase().Label("自适应").Checked(adaptiveSelected).Disabled(busy).Style(s.Width(s.Fill), s.MinHeight(54), s.Radius(12), s.Padding(0, 11),
				s.Align(s.Center), s.Gap(10), s.Cursor(s.CursorPointer), s.Background(phoneCardBg), s.BorderWidth(1), s.BorderColor(phoneCardBorder),
				s.Hover(s.Background(phoneAccentSoft)), s.Pressed(s.Background(phoneAccentSoft), s.Opacity(.75)),
				s.Checked(s.Background(phoneAccentSoft), s.BorderColor(phoneAccentLine)), s.Disabled(s.Opacity(.5))).
				OnClick(func() { pick(adaptive) }).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Align(s.Start)).Children(func() {
					ui.Text("自适应").Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(phoneInk), s.MaxLines(1))
					ui.Text(fmt.Sprintf("根据控制端 %d × %d 自动匹配", ctrl.Width, ctrl.Height)).Style(s.FontSize(10), s.TextColor(phoneMuted), s.MaxLines(1))
				})
				ui.Text(phoneModeLabel(adaptive)).Style(s.FontSize(11), s.TextColor(phoneMuted), s.NoShrink(true))
				if adaptiveSelected {
					ui.Text("✓").Style(s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(phoneAccent))
				}
			})
			for _, mode := range modes {
				mode := mode
				selected := !adding && mode == current
				ui.ButtonBase().Label(phoneModeLabel(mode)).Checked(selected).Disabled(busy).Style(s.Width(s.Fill), s.Height(48), s.Radius(12), s.Padding(0, 12),
					s.Align(s.Center), s.Gap(10), s.Cursor(s.CursorPointer), s.Background(phoneCardBg), s.BorderWidth(1), s.BorderColor(phoneCardBorder),
					s.Hover(s.Background(phoneAccentSoft)), s.Pressed(s.Background(phoneAccentSoft), s.Opacity(.75)),
					s.Checked(s.Background(phoneAccentSoft), s.BorderColor(phoneAccentLine)), s.Disabled(s.Opacity(.5))).
					OnClick(func() { pick(mode) }).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Align(s.Start)).Children(func() {
						ui.Text(phoneModeLabel(mode)).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(phoneInk), s.MaxLines(1))
					})
					if selected {
						ui.Text("✓").Style(s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(phoneAccent))
					}
				})
			}
		})
	})
}

func phonePanelTopButton(label string, glyph *ui.SVG, danger bool, click func(), compact bool) {
	height, font, iconSize := float32(54), float32(10.5), float32(19)
	if compact {
		height, font, iconSize = 50, 10, 18
	}
	background, border, hover, ink := phoneCardBg, phoneCardBorder, phoneAccentSoft, phoneInk
	if danger {
		background, border, hover, ink = phoneDangerSoft, phoneDangerLine, phoneDangerHover, phoneDanger
	}
	ui.ButtonBase().Label(label).Style(s.Grow(1), s.MinWidth(0), s.Height(height), s.Radius(12), s.Gap(5),
		s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
		s.Background(background), s.BorderWidth(1), s.BorderColor(border), s.Hover(s.Background(hover)),
		s.Pressed(s.Background(hover), s.Opacity(.78))).
		OnClick(click).Children(func() {
		ui.Icon(glyph).Style(s.FontSize(iconSize), s.TextColor(ink))
		ui.Text(label).Style(s.FontSize(font), s.FontWeight(s.Medium), s.TextColor(ink), s.MaxLines(1))
	})
}

func phonePanelMenuItem(title, hint string, glyph *ui.SVG, click func()) {
	ui.ButtonBase().Label(title).Style(s.Width(s.Fill), s.Height(52), s.Radius(13), s.Padding(0, 11), s.Align(s.Center), s.Gap(11),
		s.Cursor(s.CursorPointer), s.Background(phoneCardBg), s.BorderWidth(1),
		s.BorderColor(phoneCardBorder), s.Hover(s.Background(phoneAccentSoft)),
		s.Pressed(s.Background(phoneAccentSoft), s.Opacity(.78))).
		OnClick(click).Children(func() {
		ui.Box().Style(s.Width(32), s.Height(32), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
			s.Background(phoneAccentSoft)).Children(func() {
			ui.Icon(glyph).Style(s.FontSize(18), s.TextColor(phoneAccent))
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Align(s.Start)).Children(func() {
			ui.Text(title).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(phoneInk), s.MaxLines(1))
			if hint != "" {
				ui.Text(hint).Style(s.FontSize(10), s.TextColor(phoneMuted), s.MaxLines(1))
			}
		})
		ui.Icon(iconArrowRight).Style(s.FontSize(16), s.TextColor(phoneMuted))
	})
}

// phoneScrollSlider 是贴着桌面右侧的悬浮滚轮：上方箭头向上滚动、下方箭头向下滚动，
// 中间滚球可拖动（下拉向下滚动、上拉向上滚动）。滚轮动作会让中心块沿滚动方向
// 短暂移动并变色，松手或停止后自动弹回，提供明确的触觉替代反馈。
func phoneScrollSlider(v *phoneViewer, compact bool) ui.Element {
	width, height, knob, cap, glyph := float32(42), float32(112), float32(36), float32(34), float32(14)
	if compact {
		width, height, knob, cap, glyph = 38, 100, 32, 30, 13
	}
	scroll := func(delta float32) {
		if delta != 0 {
			v.simulatedScroll(delta)
		}
	}
	arrow := func(label string, icon *ui.SVG, delta float32, top bool) {
		place := s.Bottom(3)
		if top {
			place = s.Top(3)
		}
		ui.ButtonBase().Label(label).Tooltip(label).Style(s.Of(
			s.Position(s.Absolute), s.Left((width-cap)/2), s.Width(cap), s.Height(cap), s.Padding(0), s.Radius(cap/2), s.NoShrink(true),
			s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
			s.TextColor(phoneGlassInk), s.Hover(s.Background(phoneAccentSoft)),
			s.Pressed(s.Background(phoneAccentSoft), s.Opacity(.62)),
			place,
		)).OnClick(func() { scroll(delta) }).Children(func() {
			ui.Icon(icon).Style(s.FontSize(glyph), s.TextColor(phoneGlassInk))
		})
	}
	// 绝对定位以 1px 边框内的 padding box 为原点；滑块中心可拖到两箭头之间
	// 任意位置，偏离中心越远滚动越快，越过中心才切换方向。
	innerH := height - 2
	travel := innerH/2 - 3 - cap/2
	var dragging bool
	var startY, startOffset float32
	pill := ui.Box().Style(s.Width(width), s.Height(height), s.Radius(width/2), s.NoShrink(true),
		s.Position(s.Relative), s.Background(phoneGlassBg),
		s.BorderWidth(1), s.BorderColor(phoneGlassBorder),
		s.Shadow(s.BoxShadow{Y: 3, Blur: 14, Color: phoneGlassShadow})).Children(func() {
		arrow("向上滚动", iconChevronUp, -120, true)
		ball := ui.Box().Label("拖动滚轮").Style(s.Of(
			s.Position(s.Absolute), s.Width(knob), s.Height(knob), s.Radius(knob/2), s.NoShrink(true),
			s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
			s.Background(phoneKnobBg), s.BorderWidth(1), s.BorderColor(phoneKnobBorder),
			s.Shadow(s.BoxShadow{Y: 1, Blur: 4, Color: phoneGlassShadow}),
			s.Pressed(s.Background(phoneAccentSoft), s.BorderColor(phoneAccentLine)),
			s.Dynamic(func() s.Attr {
				offset := v.wheelNudge.Get()
				bg, border := phoneKnobBg, phoneKnobBorder
				if offset > 0.02 || offset < -0.02 {
					bg, border = phoneAccentSoft, phoneAccentLine
				}
				return s.Of(s.Left((width-knob)/2), s.Top((innerH-knob)/2+offset*travel), s.Background(bg), s.BorderColor(border))
			}),
		)).Children(func() {
			ui.Icon(iconMouseWheel).Style(s.FontSize(knob*0.52), s.TextColor(phoneGlassInk))
		})
		ball.OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				if ev.Button == 0 {
					dragging = true
					startY = ev.Window.Y
					startOffset = v.wheelNudge.Peek()
					v.stopWheelRepeat()
					v.cancelWheelReset()
				}
			case ui.PointerMove:
				if dragging && ev.Button == 0 {
					// 滑块位置完全跟随手指：向下为正、向上为负；方向只在越过
					// 中心后切换，速度按偏离中心的距离等比例缩放。
					offset := clampFloat(startOffset+(ev.Window.Y-startY)/travel, -1, 1)
					v.wheelNudge.Set(offset)
					dir, speed := wheelDragState(offset)
					if dir == 0 {
						v.stopWheelRepeat()
						return
					}
					if v.wheelRepeat == nil || v.wheelRepeatDir != dir {
						v.sendScrollPacket(dir * 120 * speed)
					}
					v.startWheelRepeat(dir, speed)
				}
			case ui.PointerRelease, ui.PointerCancel:
				dragging = false
				v.stopWheelRepeat()
				v.clearWheelNudge()
			}
		})
		arrow("向下滚动", iconChevronDown, 120, false)
	})
	return pill
}

func (v *phoneViewer) textBar() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(5), s.Background(s.Palette.Surface), s.Padding(8)).Children(func() {
		ui.Show(v.clipEnabled.Get, func() {
			transfer := func(get bool) {
				if v.session == nil || v.clipBusy.Peek() {
					return
				}
				req := remote.ClipRequest{Get: get}
				if !get {
					req.Content = &remote.LocalClip{Text: mygo.Clipboard.ReadText()}
					if len(req.Content.Text) == 0 || len(req.Content.Text) > remote.ClipTextLimit {
						v.clipStatus.Set("请先复制文字")
						return
					}
				}
				v.clipBusy.Set(true)
				v.clipStatus.Set("传输中…")
				v.session.Clip <- req
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
				btn("手机 → 电脑", nil, btnOutlineStyle).Disabled(v.clipBusy.Get).OnClick(func() { transfer(false) })
				btn("电脑 → 手机", nil, btnOutlineStyle).Disabled(v.clipBusy.Get).OnClick(func() { transfer(true) })
				ui.Text(v.clipStatus).Style(metaStyle)
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				inputSignal(v.text, "发送文字到电脑").OnSubmit(v.sendText).AutoFocus()
			})
			btn("发送", nil, btnPrimaryStyle).OnClick(v.sendText)
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			for _, key := range []struct{ label, code string }{{"Esc", "Escape"}, {"Tab", "Tab"}, {"退格", "Backspace"}, {"回车", "Enter"}, {"空格", "Space"}} {
				btn(key.label, nil, s.Of(btnOutlineStyle, s.Padding(0, 8), s.Grow(1))).OnClick(func() { v.tapKey(key.code) })
			}
		})
	})
}
