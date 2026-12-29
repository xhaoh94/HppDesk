//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"time"

	"hppet/internal/remote"
)

func hasScreen(screens []remote.Screen, id uint32) bool {
	return slices.ContainsFunc(screens, func(s remote.Screen) bool { return s.ID == id })
}

// extensionHandle 表示由本次会话创建的一块虚拟桌面；移除必须按创建顺序倒序进行。
type extensionHandle struct {
	screen remote.Screen
	remove func() error
	resize func(width, height int) (remote.Screen, error)
}

type hostVirtual struct {
	id     uint32
	name   string
	width  int
	height int
	handle *extensionHandle
}

// An extra output has no listener or login of its own. Only its parent TLS
// session can negotiate it, and closing that session tears down every output.
type hostOutput struct {
	m         *media
	created   time.Time
	streaming bool
	virtualID uint32
}

type hostOutputs struct {
	conn        net.Conn
	local, peer string
	main        uint32
	control     bool
	showCursor  bool
	q           remote.Quality
	links       map[uint32]*hostOutput
	virtuals    []*hostVirtual
	lastOpen    time.Time
}

func (h *hostOutputs) ownedIDs() []uint32 {
	ids := make([]uint32, 0, len(h.virtuals))
	for _, v := range h.virtuals {
		ids = append(ids, v.id)
	}
	return ids
}

func (h *hostOutputs) virtualByID(id uint32) *hostVirtual {
	for _, v := range h.virtuals {
		if v.id == id {
			return v
		}
	}
	return nil
}

func (h *hostOutputs) list() *remote.DisplayList {
	screens := localScreens()
	if len(screens) > remote.MaxScreens {
		screens = screens[:remote.MaxScreens]
	}
	if len(screens) == 0 {
		return nil
	}
	// The original output stays in the main window even if output order changes.
	i := slices.IndexFunc(screens, func(s remote.Screen) bool { return s.ID == h.main })
	if i < 0 {
		return nil
	}
	screens[0], screens[i] = screens[i], screens[0]
	topVirtual := uint32(0)
	if n := len(h.virtuals); n > 0 {
		topVirtual = h.virtuals[n-1].id
	}
	for i := range screens {
		screens[i].Primary = i == 0
		screens[i].Managed = false
		screens[i].CanRemove = false
		if v := h.virtualByID(screens[i].ID); v != nil {
			screens[i].Name = v.name
			screens[i].Virtual = true
			screens[i].Managed = true
			screens[i].CanRemove = screens[i].ID == topVirtual
		}
	}
	can := h.control && len(screens) < remote.MaxScreens && len(h.virtuals) < remote.MaxVirtuals && extensionReady(h.ownedIDs())
	return &remote.DisplayList{Screens: screens, CanExtend: can, Modes: extensionModes()}
}

func (h *hostOutputs) addVirtual(width, height int, strict bool) (remote.Screen, error) {
	if !h.control {
		return remote.Screen{}, errors.New("需要键鼠控制权限才能新增虚拟桌面")
	}
	if len(h.virtuals) >= remote.MaxVirtuals {
		return remote.Screen{}, errors.New("虚拟桌面数量已达上限")
	}
	if len(localScreens()) >= remote.MaxScreens {
		return remote.Screen{}, errors.New("屏幕数量已达上限")
	}
	if !extensionReady(h.ownedIDs()) {
		return remote.Screen{}, errors.New("已有其他虚拟屏幕占用虚拟显示驱动")
	}
	if width <= 0 || height <= 0 {
		width, height = 1920, 1080
	}
	if strict {
		mode := remote.ScreenMode{Width: width, Height: height}
		if !mode.Valid() {
			return remote.Screen{}, errors.New("无效的虚拟桌面分辨率")
		}
		if modes := extensionModes(); len(modes) > 0 && !slices.Contains(modes, mode) {
			return remote.Screen{}, errors.New("该虚拟桌面不支持此分辨率")
		}
	}
	before := localScreens()
	handle, err := createExtension(width, height)
	if err != nil {
		return remote.Screen{}, err
	}
	screen := handle.screen
	id := screen.ID
	if id == 0 || hasScreen(before, id) || screen.Primary || !screen.Virtual {
		_ = handle.remove()
		return remote.Screen{}, errors.New("未找到新建的虚拟桌面")
	}
	// 挂载新的虚拟显示器时，驱动可能把已有虚拟输出重置为默认模式；
	// 这里重新应用各虚拟桌面保存的分辨率，保证它们彼此独立。
	for _, old := range h.virtuals {
		cur, ok := xScreenByID(localScreens(), old.id)
		if !ok || (cur.Width == old.width && cur.Height == old.height) || old.handle == nil || old.handle.resize == nil {
			continue
		}
		if restored, err := old.handle.resize(old.width, old.height); err == nil {
			old.width, old.height = restored.Width, restored.Height
		}
	}
	name := fmt.Sprintf("虚拟桌面 %d", len(h.virtuals)+1)
	h.virtuals = append(h.virtuals, &hostVirtual{id: id, name: name, width: screen.Width, height: screen.Height, handle: handle})
	screen.Name = name
	screen.Managed = true
	screen.CanRemove = true
	return screen, nil
}

func xScreenByID(screens []remote.Screen, id uint32) (remote.Screen, bool) {
	for _, s := range screens {
		if s.ID == id {
			return s, true
		}
	}
	return remote.Screen{}, false
}

func (h *hostOutputs) resizeVirtual(id uint32, width, height int) (remote.Screen, error) {
	v := h.virtualByID(id)
	if v == nil {
		return remote.Screen{}, errors.New("虚拟桌面不存在")
	}
	mode := remote.ScreenMode{Width: width, Height: height}
	if !mode.Valid() {
		return remote.Screen{}, errors.New("无效的虚拟桌面分辨率")
	}
	if modes := extensionModes(); len(modes) > 0 && !slices.Contains(modes, mode) {
		return remote.Screen{}, errors.New("该虚拟桌面不支持此分辨率")
	}
	if v.handle == nil || v.handle.resize == nil {
		return remote.Screen{}, errors.New("当前被控端不支持调整虚拟桌面分辨率")
	}
	screen, err := v.handle.resize(width, height)
	if err != nil {
		return remote.Screen{}, err
	}
	v.width, v.height = screen.Width, screen.Height
	screen.Name = v.name
	screen.Managed = true
	screen.CanRemove = len(h.virtuals) > 0 && h.virtuals[len(h.virtuals)-1].id == id
	var dropped []uint32
	for sid, o := range h.links {
		if o.m == nil || o.m.screen != id {
			continue
		}
		if err := o.m.stream(h.q); err != nil {
			delete(h.links, sid)
			o.m.close()
			dropped = append(dropped, sid)
		}
	}
	for _, sid := range dropped {
		_ = put(h.conn, remote.Message{Type: "screen-closed", StreamID: sid, Reason: "无法为此虚拟桌面设置分辨率", Displays: h.list()})
	}
	return screen, nil
}

// waitScreenGone 等待合成器撤销已断开输出的 wl_output，避免移除响应里仍带有幽灵屏幕。
func waitScreenGone(id uint32) {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !hasScreen(localScreens(), id) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// removeVirtual 移除最后创建的虚拟桌面；显示器驱动只能按创建顺序倒序移除。
func (h *hostOutputs) removeVirtual(id uint32) error {
	if len(h.virtuals) == 0 {
		return errors.New("没有可移除的虚拟桌面")
	}
	top := h.virtuals[len(h.virtuals)-1]
	if top.id != id {
		return errors.New("请先移除最后创建的虚拟桌面")
	}
	var closed []uint32
	for sid, o := range h.links {
		if o.m != nil && o.m.screen == id {
			delete(h.links, sid)
			o.m.close()
			closed = append(closed, sid)
		}
	}
	if err := top.handle.remove(); err != nil {
		return err
	}
	waitScreenGone(id)
	h.virtuals = h.virtuals[:len(h.virtuals)-1]
	for _, sid := range closed {
		_ = put(h.conn, remote.Message{Type: "screen-closed", StreamID: sid, Reason: "虚拟桌面已移除", Displays: h.list()})
	}
	return nil
}

func (h *hostOutputs) removeVirtualIfTop(id uint32) {
	if len(h.virtuals) == 0 {
		return
	}
	top := h.virtuals[len(h.virtuals)-1]
	if top.id != id {
		return
	}
	if err := top.handle.remove(); err != nil {
		notify(remote.Event{State: "warning", Detail: "未能移除虚拟屏幕：" + err.Error()})
		return
	}
	waitScreenGone(id)
	h.virtuals = h.virtuals[:len(h.virtuals)-1]
}

func (o *hostOutput) close() {
	if o.m != nil {
		o.m.close()
	}
}

func (h *hostOutputs) close() {
	for id, o := range h.links {
		delete(h.links, id)
		o.close()
	}
	// 虚拟显示器必须按创建顺序倒序移除。
	for len(h.virtuals) > 0 {
		top := h.virtuals[len(h.virtuals)-1]
		h.virtuals = h.virtuals[:len(h.virtuals)-1]
		if err := top.handle.remove(); err != nil {
			notify(remote.Event{State: "warning", Detail: "未能移除虚拟屏幕：" + err.Error()})
		}
	}
}

func (h *hostOutputs) drop(id uint32, reason string) error {
	if o := h.links[id]; o != nil {
		delete(h.links, id)
		vid := o.virtualID
		o.close()
		if vid != 0 {
			h.removeVirtualIfTop(vid)
		}
	}
	return put(h.conn, remote.Message{Type: "screen-closed", StreamID: id, Reason: reason, Displays: h.list()})
}

func (h *hostOutputs) open(msg remote.Message) error {
	if msg.StreamID == 0 || h.links[msg.StreamID] != nil || msg.SDP == "" || msg.Extend != (msg.ScreenID == 0) {
		return errors.New("无效的屏幕请求")
	}
	if time.Since(h.lastOpen) < 350*time.Millisecond || len(h.links) >= remote.MaxScreens-1 {
		return h.drop(msg.StreamID, "请稍后再打开屏幕")
	}
	h.lastOpen = time.Now()
	list := h.list()
	if !list.Valid() {
		return h.drop(msg.StreamID, "屏幕配置已变化")
	}
	id := msg.ScreenID
	o := &hostOutput{}
	if msg.Extend {
		if !h.control || !list.CanExtend {
			return h.drop(msg.StreamID, "此会话无法新增扩展屏")
		}
		width, height := msg.Width, msg.Height
		if width <= 0 || height <= 0 {
			width, height = h.q.Width, h.q.Height
		}
		screen, err := h.addVirtual(width, height, false)
		if err != nil {
			return h.drop(msg.StreamID, err.Error())
		}
		o.virtualID = screen.ID
		id = screen.ID
		if id == 0 || !hasScreen(localScreens(), id) || !activeDesktop() {
			if o.virtualID != 0 {
				h.removeVirtualIfTop(o.virtualID)
			}
			return h.drop(msg.StreamID, "未找到新建的扩展屏")
		}
	} else if id == h.main || !hasScreen(list.Screens, id) {
		return h.drop(msg.StreamID, "所选屏幕不可用")
	}
	for _, other := range h.links {
		if other.m != nil && other.m.screen == id {
			if o.virtualID != 0 {
				h.removeVirtualIfTop(o.virtualID)
			}
			return h.drop(msg.StreamID, "该屏幕已打开")
		}
	}
	m, err := openMediaWithCursor(h.local, h.peer, false, h.control, h.q.Codec, h.showCursor)
	if err != nil {
		if o.virtualID != 0 {
			h.removeVirtualIfTop(o.virtualID)
		}
		return h.drop(msg.StreamID, "无法启动屏幕采集")
	}
	o.m = m
	m.screen = id
	answer, err := m.signal(msg.SDP)
	if err != nil {
		o.close()
		if o.virtualID != 0 {
			h.removeVirtualIfTop(o.virtualID)
		}
		return h.drop(msg.StreamID, "未能连接所选屏幕")
	}
	o.created = time.Now()
	h.links[msg.StreamID] = o
	return put(h.conn, remote.Message{Type: "screen-answer", StreamID: msg.StreamID, ScreenID: id, SDP: answer, Displays: h.list()})
}

func (h *hostOutputs) tick() error {
	for id, o := range h.links {
		st := o.m.stats()
		if st.failed || (!o.streaming && time.Since(o.created) > 10*time.Second) {
			if err := h.drop(id, "扩展窗口连接已中断"); err != nil {
				return err
			}
		} else if !o.streaming && st.ready {
			if err := o.m.stream(h.q); err != nil {
				if err = h.drop(id, err.Error()); err != nil {
					return err
				}
			} else {
				o.streaming = true
			}
		}
	}
	return nil
}

func (h *hostOutputs) pump() error {
	for id, o := range h.links {
		if o.streaming {
			if err := o.m.pump(); err != nil {
				if err = h.drop(id, "屏幕采集已停止"); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (h *hostOutputs) quality(q remote.Quality) error {
	h.q = q
	for id, o := range h.links {
		if o.streaming {
			if err := o.m.stream(q); err != nil {
				if err = h.drop(id, "无法为此屏幕设置画质"); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
