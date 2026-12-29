//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"testing"

	"hppet/internal/remote"
)

// 监听全部局域网时接受任意私有 IPv4 来源，但拒绝本机地址、公网与回环。
func TestHostLANAllFind(t *testing.T) {
	h := &host{local: "192.168.1.10", lan: remote.LAN{All: true}}
	if p, ok := h.find("10.0.0.5"); !ok || p.ID != "lan" || p.IP != "10.0.0.5" {
		t.Fatalf("应接受局域网设备: %+v %v", p, ok)
	}
	for _, ip := range []string{"192.168.1.10", "8.8.8.8", "127.0.0.1", "::1", "172.32.0.1"} {
		if _, ok := h.find(ip); ok {
			t.Fatalf("不应接受 %q", ip)
		}
	}
}
