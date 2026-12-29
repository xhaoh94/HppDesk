//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"hppet/internal/remote"
)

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

func screenModeKey(mode remote.ScreenMode) string {
	return fmt.Sprintf("%dx%d", mode.Width, mode.Height)
}

func screenModeFromKey(key string) (remote.ScreenMode, bool) {
	w, h, ok := strings.Cut(strings.TrimSpace(key), "x")
	if !ok {
		return remote.ScreenMode{}, false
	}
	width, errW := strconv.Atoi(w)
	height, errH := strconv.Atoi(h)
	if errW != nil || errH != nil || width <= 0 || height <= 0 {
		return remote.ScreenMode{}, false
	}
	return remote.ScreenMode{Width: width, Height: height}, true
}

func screenModesOf(list *remote.DisplayList) []remote.ScreenMode {
	if list != nil && len(list.Modes) > 0 {
		return list.Modes
	}
	return remote.DefaultVirtualModes()
}

// controllerScreenMode 返回桌面控制端主显示器的物理分辨率。
func controllerScreenMode() remote.ScreenMode {
	screens := localScreens()
	for _, s := range screens {
		if s.Primary && s.Width > 0 && s.Height > 0 {
			return remote.ScreenMode{Width: s.Width, Height: s.Height}
		}
	}
	if len(screens) > 0 && screens[0].Width > 0 && screens[0].Height > 0 {
		return remote.ScreenMode{Width: screens[0].Width, Height: screens[0].Height}
	}
	return remote.ScreenMode{Width: 1920, Height: 1080}
}

func screenRowTitle(i int, d remote.Screen) string {
	if d.Managed {
		return d.Name
	}
	title := fmt.Sprintf("屏幕 %d", i+1)
	if d.Primary {
		title += " · 主屏"
	} else if d.Virtual {
		title += " · 虚拟屏"
	}
	return title
}

func (v *viewer) screenMenu() {
	list := v.displays.Get()
	if resizeID := v.virtualResize.Get(); resizeID != 0 && list != nil {
		if screen, ok := displayScreenByID(list, resizeID); ok {
			v.screenModeMenu(screen, screenModesOf(list))
			return
		}
	}
	ui.Column().Style(viewerPanel, s.Width(368), s.Padding(14), s.Gap(9), s.Align(s.Stretch)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(9)).Children(func() {
			ui.Icon(screenGlyph).Style(s.FontSize(18), s.TextColor(loginTeal))
			ui.Text("屏幕与虚拟桌面").Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(loginInk))
			ui.Spacer()
			if list != nil {
				ui.ButtonBase().Label("刷新屏幕").Disabled(v.screenPending).Style(viewerAction, s.Height(26), s.FontSize(12)).
					OnClick(func() { v.requestScreen(remote.Message{Type: "screens"}) }).Children(func() { ui.Text("刷新") })
			}
		})
		if !list.Valid() {
			ui.Text("被控端没有提供可用的屏幕列表").Style(s.FontSize(12), s.TextColor(loginMuted))
			return
		}
		modes := screenModesOf(list)
		ctrl := controllerScreenMode()
		adaptive := remote.AdaptiveScreenMode(modes, ctrl.Width, ctrl.Height)
		modesByKey := make(map[string]remote.ScreenMode, len(modes)+1)
		keys := make([]string, 0, len(modes)+1)
		modesByKey["auto"] = adaptive
		keys = append(keys, "auto")
		for _, mode := range modes {
			key := screenModeKey(mode)
			modesByKey[key] = mode
			keys = append(keys, key)
		}
		rows := func() {
			for i, d := range list.Screens {
				title := screenRowTitle(i, d)
				meta := fmt.Sprintf("%s  ·  %d × %d", d.Name, d.Width, d.Height)
				if d.Managed {
					meta = fmt.Sprintf("虚拟桌面  ·  %d × %d", d.Width, d.Height)
				}
				ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Padding(8, 10), s.Background(s.Hex("#eef3f7")), s.Radius(10)).Children(func() {
					ui.Column().Style(s.Gap(3), s.Grow(1), s.MinWidth(0)).Children(func() {
						ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(loginInk), s.MaxLines(1))
						ui.Text(meta).Style(s.FontSize(11.5), s.TextColor(loginMuted), s.MaxLines(1))
					})
					if d.Managed {
						ui.ButtonBase().Label("分辨率 "+title).Disabled(v.screenPending).Style(viewerAction, s.Width(48), s.Height(26), s.Padding(0), s.FontSize(11.5)).
							OnClick(func() { v.virtualResize.Set(d.ID) }).Children(func() { ui.Text("分辨率") })
						if d.CanRemove {
							ui.ButtonBase().Label("移除 "+title).Disabled(v.screenPending).Style(viewerAction, s.Width(44), s.Height(26), s.Padding(0), s.FontSize(11.5),
								s.TextColor(s.Hex("#d93949")), s.Background(s.Hex("#fcecee")), s.Hover(s.Background(s.Hex("#ffdbde")))).
								OnClick(func() {
									v.requestScreen(remote.Message{Type: "virtual-remove", ScreenID: d.ID})
								}).Children(func() { ui.Text("移除") })
						}
					}
					if d.Primary {
						ui.Text("当前窗口").Style(s.TextColor(loginTeal), s.FontSize(12), s.NoShrink(true))
						return
					}
					label := "新窗口打开"
					if v.openScreens.Get()[d.ID] {
						label = "切换窗口"
					}
					ui.ButtonBase().Label(label+" "+title).Disabled(v.screenPending).Style(viewerAction, s.Height(26), s.Padding(0, 8), s.FontSize(11.5), s.Background(loginWhite), s.TextColor(loginTeal)).
						OnClick(func() { v.requestScreen(remote.Message{Type: "screen-offer", ScreenID: d.ID}) }).Children(func() { ui.Text(label) })
				})
			}
		}
		limit := ui.Current().Size().Get().Height - 300
		if float32(len(list.Screens))*66 > limit {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(max(120, limit))).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(rows)
			})
		} else {
			rows()
		}
		if list.CanExtend && v.enabled.Get() {
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.MarginTop(2), s.Background(s.Hex("#dbe4ee")))
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text("新桌面分辨率").Style(s.FontSize(11.5), s.TextColor(loginMuted), s.NoShrink(true))
				ui.SelectNamed(v.newVirtualMode, keys, func(key string) string {
					if key == "auto" {
						return fmt.Sprintf("自适应（%d × %d）", adaptive.Width, adaptive.Height)
					}
					if mode, ok := screenModeFromKey(key); ok {
						return fmt.Sprintf("%d × %d", mode.Width, mode.Height)
					}
					return key
				}).Label("新虚拟桌面分辨率").Style(s.Grow(1), s.Height(30), s.FontSize(12))
			})
			ui.ButtonBase().Label("新增虚拟桌面").Disabled(v.screenPending).Style(viewerAction, s.Height(36), s.TextColor(loginWhite),
				s.Background(s.Hex("#0ba985")), s.Hover(s.Background(loginTeal)), s.Disabled(s.Opacity(.6))).
				OnClick(func() {
					key := v.newVirtualMode.Peek()
					mode, ok := modesByKey[key]
					if !ok {
						mode = adaptive
					}
					v.requestScreen(remote.Message{Type: "screen-offer", Extend: true, Width: mode.Width, Height: mode.Height})
				}).Children(func() { ui.Text("＋  新增虚拟桌面") })
			ui.Text("每个虚拟桌面可单独设置分辨率，在独立窗口中打开；断开连接后自动移除。").Style(s.FontSize(11.5), s.TextColor(loginMuted))
		} else if list.CanExtend && !v.enabled.Get() {
			ui.Text("需要键鼠控制权限才能管理虚拟桌面。").Style(s.FontSize(11.5), s.TextColor(loginMuted))
		} else if len(list.Screens) == 1 {
			hint := "被控端未提供可用的虚拟显示驱动。"
			if !v.enabled.Get() {
				hint = "需要键鼠控制权限，才能新增虚拟桌面。"
			}
			ui.Text(hint).Style(s.FontSize(12), s.TextColor(loginMuted))
		}
		ui.Show(v.screenPending.Get, func() { ui.Text("正在处理屏幕请求…").Style(s.TextColor(loginTeal), s.FontSize(12)) })
	})
}

func (v *viewer) screenModeMenu(screen remote.Screen, modes []remote.ScreenMode) {
	ctrl := controllerScreenMode()
	adaptive := remote.AdaptiveScreenMode(modes, ctrl.Width, ctrl.Height)
	ui.Column().Style(viewerPanel, s.Width(368), s.Padding(14), s.Gap(9), s.Align(s.Stretch)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(9)).Children(func() {
			ui.Icon(screenGlyph).Style(s.FontSize(18), s.TextColor(loginTeal))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				ui.Text("虚拟桌面分辨率").Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(loginInk))
				ui.Text(screen.Name).Style(s.FontSize(11.5), s.TextColor(loginMuted), s.MaxLines(1))
			})
			ui.ButtonBase().Label("返回屏幕列表").Disabled(v.screenPending).Style(viewerAction, s.Height(28), s.FontSize(12)).
				OnClick(func() { v.virtualResize.Set(0) }).Children(func() { ui.Text("返回") })
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
			adaptiveSelected := screen.Width == adaptive.Width && screen.Height == adaptive.Height
			ui.ButtonBase().Label("自适应").Checked(adaptiveSelected).Disabled(v.screenPending).
				Style(s.Width(s.Fill), s.MinHeight(48), s.Radius(11), s.Padding(0, 12), s.Align(s.Center), s.Gap(10),
					s.Cursor(s.CursorPointer), s.Background(s.Hex("#eef3f7")), s.BorderWidth(1), s.BorderColor(s.Hex("#dbe4ee")),
					s.Hover(s.Background(s.Hex("#e2f4ef"))), s.Pressed(s.Opacity(.8)),
					s.Checked(s.Background(s.Hex("#e2f4ef")), s.BorderColor(loginTeal))).
				OnClick(func() {
					v.virtualResize.Set(0)
					v.requestScreen(remote.Message{Type: "virtual-resize", ScreenID: screen.ID, Width: adaptive.Width, Height: adaptive.Height})
				}).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Align(s.Start)).Children(func() {
					ui.Text("自适应").Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(loginInk))
					ui.Text(fmt.Sprintf("根据控制端 %d × %d 匹配", ctrl.Width, ctrl.Height)).Style(s.FontSize(10.5), s.TextColor(loginMuted))
				})
				ui.Text(fmt.Sprintf("%d × %d", adaptive.Width, adaptive.Height)).Style(s.FontSize(11), s.TextColor(loginMuted), s.NoShrink(true))
				if adaptiveSelected {
					ui.Text("✓").Style(s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(loginTeal))
				}
			})
			for _, mode := range modes {
				mode := mode
				selected := screen.Width == mode.Width && screen.Height == mode.Height
				ui.ButtonBase().Label(fmt.Sprintf("%d × %d", mode.Width, mode.Height)).Checked(selected).Disabled(v.screenPending).
					Style(s.Width(s.Fill), s.Height(44), s.Radius(11), s.Padding(0, 12), s.Align(s.Center), s.Gap(10),
						s.Cursor(s.CursorPointer), s.Background(s.Hex("#eef3f7")), s.BorderWidth(1), s.BorderColor(s.Hex("#dbe4ee")),
						s.Hover(s.Background(s.Hex("#e2f4ef"))), s.Pressed(s.Opacity(.8)),
						s.Checked(s.Background(s.Hex("#e2f4ef")), s.BorderColor(loginTeal))).
					OnClick(func() {
						v.virtualResize.Set(0)
						v.requestScreen(remote.Message{Type: "virtual-resize", ScreenID: screen.ID, Width: mode.Width, Height: mode.Height})
					}).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Start)).Children(func() {
						ui.Text(fmt.Sprintf("%d × %d", mode.Width, mode.Height)).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(loginInk))
					})
					if selected {
						ui.Text("✓").Style(s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(loginTeal))
					}
				})
			}
		})
		ui.Text("只调整当前选中的虚拟桌面，其他桌面保持各自分辨率。").Style(s.FontSize(11.5), s.TextColor(loginMuted))
	})
}

func (v *viewer) requestScreen(msg remote.Message) {
	if v.screenPending.Peek() || v.screenRequests == nil || !v.connected.Peek() {
		return
	}
	select {
	case v.screenRequests <- msg:
		v.screenPending.Set(true)
	default:
	}
}

type viewerOutputs struct {
	main     *viewer
	conn     net.Conn
	answer   remote.Message
	clip     chan viewerClip
	requests chan remote.Message
	links    map[uint32]*player
	next     uint32
}

func newViewerOutputs(main *viewer, conn net.Conn, answer remote.Message, clip chan viewerClip) *viewerOutputs {
	return &viewerOutputs{main: main, conn: conn, answer: answer, clip: clip, requests: make(chan remote.Message, 1), links: make(map[uint32]*player)}
}

func (o *viewerOutputs) update(list *remote.DisplayList, reason string, done bool) {
	opened := make(map[uint32]bool)
	for _, p := range o.links {
		if p.v != nil {
			opened[p.m.screen] = true
		}
	}
	v := o.main
	v.win.Update(func() {
		if v.screenRequests != o.requests {
			return
		}
		if list.Valid() {
			v.displays.Set(list)
			// 让新增/移除后的虚拟桌面列表与当前选择保持一致。
			if cur := v.virtualResize.Peek(); cur != 0 {
				if _, ok := displayScreenByID(list, cur); !ok {
					v.virtualResize.Set(0)
				}
			}
		}
		v.openScreens.Set(opened)
		if done {
			v.screenPending.Set(false)
		}
		if reason != "" {
			v.setClipStatus(reason)
		}
	})
}

func (o *viewerOutputs) request(req remote.Message, q remote.Quality) error {
	switch req.Type {
	case "screens", "virtual-add", "virtual-resize", "virtual-remove":
		return put(o.conn, req)
	}
	for _, p := range o.links {
		if p.v != nil && p.m.screen == req.ScreenID {
			w := p.v.win
			w.Update(func() {
				w.Show()
				if w.IsMinimized() {
					w.Restore()
				}
				w.Focus()
			})
			o.update(nil, "", true)
			return nil
		}
	}
	if len(o.links) >= remote.MaxScreens-1 || req.Extend && !o.answer.Control {
		o.update(nil, "无法再打开屏幕", true)
		return nil
	}
	v := o.main
	m, err := openMedia(v.cmd.Local, v.cmd.Target.IP, true, o.answer.Control, q.Codec)
	if err != nil {
		o.update(nil, err.Error(), true)
		return nil
	}
	req.SDP, err = m.signal("")
	if err != nil {
		m.close()
		o.update(nil, err.Error(), true)
		return nil
	}
	o.next++
	req.StreamID = o.next
	m.screen = req.ScreenID
	o.links[o.next] = newPlayer(nil, m)
	return put(o.conn, req)
}

func (o *viewerOutputs) response(msg remote.Message, q remote.Quality) error {
	switch msg.Type {
	case "screens":
		o.update(msg.Displays, "", true)
	case "virtual-added":
		o.update(msg.Displays, "", true)
	case "virtual-updated":
		o.main.win.Update(func() { o.main.virtualResize.Set(0) })
		o.update(msg.Displays, "", true)
	case "virtual-removed":
		o.main.win.Update(func() { o.main.virtualResize.Set(0) })
		if id := findLinkByScreen(o.links, msg.ScreenID); id != 0 {
			o.remove(id)
		}
		o.update(msg.Displays, "", true)
	case "screen-error":
		o.main.win.Update(func() { o.main.virtualResize.Set(0) })
		o.update(msg.Displays, msg.Reason, true)
	case "screen-closed":
		p := o.links[msg.StreamID]
		pending := p != nil && p.v == nil
		o.remove(msg.StreamID)
		o.update(msg.Displays, msg.Reason, pending)
	case "screen-answer":
		p := o.links[msg.StreamID]
		if p == nil || p.v != nil || msg.SDP == "" || !msg.Displays.Valid() || !hasScreen(msg.Displays.Screens[1:], msg.ScreenID) ||
			(p.m.screen != 0 && p.m.screen != msg.ScreenID) {
			return errors.New("远程屏幕信息无效")
		}
		if _, err := p.m.signal(msg.SDP); err != nil {
			return o.stop(msg.StreamID, err.Error())
		}
		p.m.screen = msg.ScreenID
		v := o.main
		cmd := v.cmd
		for i, d := range msg.Displays.Screens {
			if d.ID == msg.ScreenID {
				cmd.Target.Name = fmt.Sprintf("%s · %s", v.cmd.Target.Name, screenRowTitle(i, d))
				break
			}
		}
		child := newViewer(cmd)
		child.mainWindow = v.win
		child.retry.Set(false)
		child.activeCodec = q.Codec
		child.enabled.Set(o.answer.Control)
		child.clipEnabled.Set(o.answer.Control && o.answer.Clipboard)
		child.clipBusy, child.clip = v.clipBusy, o.clip
		child.route, child.quality, child.change = v.route, v.quality, v.change
		child.status.Set("正在接收扩展屏画面…")
		child.win = mygo.NewWindow(mygo.WindowOptions{Title: cmd.Target.Name + "  ·  hppdesk 远程桌面", Width: 1040, Height: 650, MinWidth: 760, MinHeight: 465, Content: ui.View(child.view)})
		child.win.OnBlur(child.release)
		p.v = child
		p.start = time.Now()
		p.lastSample = p.start
		o.update(msg.Displays, "", true)
		v.win.Update(func() {
			if v.menu.Peek() == "screens" {
				v.toggleMenu("")
			}
		})
	}
	return nil
}

// findLinkByScreen 返回指定屏幕对应的附加窗口流 ID。
func findLinkByScreen(links map[uint32]*player, screen uint32) uint32 {
	for id, p := range links {
		if p != nil && p.m != nil && p.m.screen == screen {
			return id
		}
	}
	return 0
}

func (o *viewerOutputs) remove(id uint32) {
	if p := o.links[id]; p != nil {
		delete(o.links, id)
		if p.v != nil && !p.v.win.IsDestroyed() {
			p.v.win.Destroy()
		}
		p.m.close()
	}
}
func (o *viewerOutputs) close() {
	for id := range o.links {
		o.remove(id)
	}
}
func (o *viewerOutputs) stop(id uint32, reason string) error {
	pending := o.links[id].v == nil
	o.remove(id)
	o.update(nil, reason, pending)
	return put(o.conn, remote.Message{Type: "screen-close", StreamID: id})
}

func (o *viewerOutputs) resize(prev, next remote.Quality) {
	for _, p := range o.links {
		p.resize(prev, next)
	}
}

func (o *viewerOutputs) frames(ctx context.Context, q remote.Quality) error {
	for id, p := range o.links {
		if p.v == nil {
			continue
		}
		if p.v.win.IsDestroyed() {
			if err := o.stop(id, ""); err != nil {
				return err
			}
			continue
		}
		for n := len(p.v.input); n > 0; n-- {
			if data := <-p.v.input; o.answer.Control && !p.m.send(data) {
				p.v.overflow.Store(true)
				break
			}
		}
		if err := p.frame(ctx, q); err != nil {
			if err = o.stop(id, err.Error()); err != nil {
				return err
			}
		}
	}
	return nil
}
func (o *viewerOutputs) sample(now time.Time) error {
	for id, p := range o.links {
		if p.v == nil {
			if now.Sub(p.start) > 12*time.Second {
				return errors.New("等待扩展屏响应超时")
			}
			continue
		}
		if err := p.sample(now); err != nil {
			if err = o.stop(id, err.Error()); err != nil {
				return err
			}
		}
	}
	return nil
}
