package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
	"hppet/internal/remote/qualityui"
)

type remoteQualityEditor struct {
	key, name, platform string
}

func (a *App) openDeviceQualityDialog(key, name, platform string) {
	if key == "" {
		return
	}
	a.remote.qualityEdit.Set(&remoteQualityEditor{key: key, name: name, platform: platform})
}

func (a *App) closeDeviceQualityDialog(edit *remoteQualityEditor) {
	if edit == nil || a.remote.qualityEdit.Peek() != edit {
		return
	}
	a.remote.qualityEdit.Set(nil)
}

// remoteQualityDialog 修改单台设备保存的画质。桌面端居中使用完整面板，
// 安卓端与手机查看器一致使用紧凑深色面板。
func (a *App) remoteQualityDialog() {
	ui.DialogFor(a.remote.qualityEdit, func(edit *remoteQualityEditor, panel ui.Element) {
		panel.Style(s.Padding(0), s.Background(s.RGBA(0, 0, 0, 0)), s.BorderWidth(0), s.MinWidth(0))
		apply := func(next remote.Quality) { a.setDevicePrefs(edit.key, next, edit.platform) }
		quality := func() remote.Quality { return a.qualityFor(edit.key) }
		if a.isAndroid() {
			qualityui.Panel{Session: true, Quality: quality, Apply: apply}.BuildCompact(panel)
			return
		}
		qualityui.Panel{Session: true, Quality: quality, Apply: apply}.Build(panel)
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			btn("完成", nil, btnPrimaryStyle).OnClick(func() { a.closeDeviceQualityDialog(edit) })
		})
	})
}
