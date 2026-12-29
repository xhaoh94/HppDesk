package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"hppet/internal/core"
	"hppet/internal/remote"
)

func TestDeviceWakeConfig(t *testing.T) {
	a, tt := newTestApp(t)
	defer tt.Close()
	key := "p1001|书房|10.126.126.2"
	a.setDeviceWake(key, []remote.WakeAdapter{{MAC: "aa-bb-cc-dd-ee-ff", IPv4: "192.168.1.20"}})
	got := a.remote.devices.Peek()[key]
	if got.WakeMAC != "AA:BB:CC:DD:EE:FF" || got.WakeIP != "192.168.1.20" || got.WakeRelayIP != "" {
		t.Fatalf("自动填入的唤醒目标错误: %+v", got)
	}
	if saved := core.LoadStore(a.Store.Dir).Settings.RemoteDevices[key]; saved.WakeMAC != got.WakeMAC || saved.WakeIP != got.WakeIP {
		t.Fatalf("唤醒目标未保存: %+v", saved)
	}

	// 已手动保存的目标不被后续会话上报覆盖，中继节点保持不变。
	a.setDeviceWakeConfig(key, "11:22:33:44:55:66", "192.168.1.30", "10.126.126.9")
	a.setDeviceWake(key, []remote.WakeAdapter{{MAC: "AA:BB:CC:DD:EE:FF", IPv4: "192.168.1.20"}})
	got = a.remote.devices.Peek()[key]
	if got.WakeMAC != "11:22:33:44:55:66" || got.WakeIP != "192.168.1.30" || got.WakeRelayIP != "10.126.126.9" {
		t.Fatalf("手动唤醒目标被覆盖: %+v", got)
	}

	// 非法 MAC 不应改动已保存的目标，并给出错误提示。
	edit := &remoteWakeEditor{key: key, mac: ui.NewSignal("bad"), ip: ui.NewSignal("192.168.1.30"),
		relay: ui.NewSignal(""), busy: ui.NewSignal(false), message: ui.NewSignal("")}
	a.sendWake(edit)
	if edit.message.Peek() == "" || edit.busy.Peek() {
		t.Fatalf("无效 MAC 未报错或错误地开始发送: %q", edit.message.Peek())
	}
	if got = a.remote.devices.Peek()[key]; got.WakeMAC != "11:22:33:44:55:66" {
		t.Fatalf("无效输入修改了已保存目标: %+v", got)
	}
}
