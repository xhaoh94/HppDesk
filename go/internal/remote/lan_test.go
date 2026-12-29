package remote

import (
	"net/netip"
	"testing"
)

// 监听全部局域网（LAN.All）接受任意私有 IPv4 来源，拒绝公网与回环。
func TestLANAllAllow(t *testing.T) {
	all := LAN{All: true}
	if !all.Enabled() {
		t.Fatal("All should enable LAN mode")
	}
	for _, ip := range []string{"10.0.0.5", "192.168.1.20", "172.16.8.9"} {
		if !all.Allows(ip) {
			t.Fatalf("应允许私有地址 %s", ip)
		}
	}
	for _, ip := range []string{"8.8.8.8", "127.0.0.1", "0.0.0.0", "255.255.255.255", "::1", "fe80::1", "not-ip", ""} {
		if all.Allows(ip) {
			t.Fatalf("不应允许 %q", ip)
		}
	}
	pinned := LAN{Name: "Ethernet", Index: 1, Prefix: netip.MustParsePrefix("192.168.1.10/24")}
	if !pinned.Enabled() {
		t.Fatal("pinned LAN should be enabled")
	}
	if pinned.Allows("10.0.0.5") {
		t.Fatal("pinned LAN should not allow another subnet")
	}
	if !pinned.Allows("192.168.1.20") {
		t.Fatal("pinned LAN should allow its subnet")
	}
}
