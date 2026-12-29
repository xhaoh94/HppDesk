package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
)

// systemLoginActions 在所有平台的设备菜单里提供修改锁屏密码入口。
// 用户手动填写后即可在锁屏连接时一键解锁；首次解锁时勾选保存会刷新为
// 绑定当前系统账户的记录。
func (a *App) systemLoginActions(d cardData, open *ui.Signal[bool], style s.Attr) {
	btn("修改锁屏密码", iconShield, style).OnClick(func() {
		open.Set(false)
		a.openLockPasswordDialog(d.key, d.name)
	})
}

func (a *App) saveLockPassword(key, password string) error {
	pw := []byte(password)
	defer clear(pw)
	if remote.HasSystemPassword(key) {
		return remote.UpdateSystemPassword(key, pw)
	}
	return remote.SetSystemPassword(key, pw)
}
