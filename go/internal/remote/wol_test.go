package remote

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
)

func TestNormalizeMACAndMagicPacket(t *testing.T) {
	mac, ok := NormalizeMAC("aa-bb-cc-dd-ee-ff")
	if !ok || mac != "AA:BB:CC:DD:EE:FF" {
		t.Fatalf("异常 MAC 归一化: %q %v", mac, ok)
	}
	for _, bad := range []string{"", "AA:BB:CC:DD:EE", "AA:BB:CC:DD:EE:GG", "01:00:5E:00:00:01", "00:00:00:00:00:00"} {
		if _, ok := NormalizeMAC(bad); ok {
			t.Fatalf("接受了无效 MAC %q", bad)
		}
	}
	packet, ok := BuildMagicPacket(mac)
	if !ok || len(packet) != 102 {
		t.Fatal("无法构造魔术包")
	}
	for i := 0; i < 6; i++ {
		if packet[i] != 0xFF {
			t.Fatal("魔术包起始不是 6 个 0xFF")
		}
	}
	for i := 6; i < len(packet); i++ {
		if packet[i] != []byte{0xAA, 0xBB, 0xCC, 0xDD, 0xEE, 0xFF}[(i-6)%6] {
			t.Fatal("魔术包重复的 MAC 字节错误")
		}
	}
}

func TestWakeBroadcast(t *testing.T) {
	got, ok := wakeBroadcast(netip.MustParsePrefix("192.168.1.23/24"))
	if !ok || got.String() != "192.168.1.255" {
		t.Fatalf("定向广播地址错误: %v %v", got, ok)
	}
	if _, ok := wakeBroadcast(netip.MustParsePrefix("192.168.1.1/31")); ok {
		t.Fatal("点对点网段不应计算广播地址")
	}
}

func TestWakeTargetAllowed(t *testing.T) {
	locals := []LAN{{Name: "Ethernet", Index: 1, Prefix: netip.MustParsePrefix("192.168.1.10/24")}}
	if _, ok := wakeSubnet(locals, "192.168.1.50"); !ok {
		t.Fatal("同网段目标应在发送尝试中通过校验")
	}
	for _, ip := range []string{"192.168.2.50", "192.168.1.10", "192.168.1.255", "10.0.0.5", ""} {
		if _, ok := wakeSubnet(locals, ip); ok {
			t.Fatalf("不应向 %q 发送唤醒包", ip)
		}
	}
}

func TestWakeFieldsValidation(t *testing.T) {
	good := Message{Type: "answer", Wake: []WakeAdapter{{MAC: "aa:bb:cc:dd:ee:ff", IPv4: "192.168.1.20"}}}
	if !good.validWake() {
		t.Fatal("有效网卡信息被拒绝")
	}
	tooMany := make([]WakeAdapter, 9)
	for i := range tooMany {
		tooMany[i] = WakeAdapter{MAC: "AA:BB:CC:DD:EE:FF", IPv4: "192.168.1.20"}
	}
	for name, bad := range map[string]Message{
		"网卡过多":       {Type: "answer", Wake: tooMany},
		"无效 MAC":     {Type: "answer", Wake: []WakeAdapter{{MAC: "not-a-mac", IPv4: "192.168.1.20"}}},
		"无效 IPv4":    {Type: "answer", Wake: []WakeAdapter{{MAC: "AA:BB:CC:DD:EE:FF", IPv4: "999.1.1.1"}}},
		"请求 MAC 过长":  {Type: "wake", WakeMAC: strings.Repeat("A", 33), WakeIP: "192.168.1.20"},
		"请求 IPv4 过长": {Type: "wake", WakeMAC: "AA:BB:CC:DD:EE:FF", WakeIP: strings.Repeat("1", 65)},
		"电源动作过长":     {Type: "power", Power: strings.Repeat("x", 17)},
	} {
		if bad.validWake() {
			t.Fatalf("接受了无效的唤醒字段：%s", name)
		}
	}
}

func TestEventWakeRoundTrip(t *testing.T) {
	var want Event
	want.State = "viewing"
	want.Wake[0] = WakeAdapter{MAC: "AA:BB:CC:DD:EE:FF", IPv4: "192.168.1.20"}
	b, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var got Event
	if err = json.Unmarshal(b, &got); err != nil || got != want {
		t.Fatalf("唤醒信息事件往返失败: %v %v", err, got)
	}
}
