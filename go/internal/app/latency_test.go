// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"strings"
	"testing"

	"hppet/internal/core"
)

func TestLatencyDisplayFormatting(t *testing.T) {
	for _, tc := range []struct {
		lat, want string
	}{
		{"0.00", "<1ms"},
		{"0.42", "<1ms"},
		{"1.4", "1 ms"},
		{"12.34", "12 ms"},
		{"1234.56", "1235 ms"},
	} {
		peer := core.PeerInfo{Cost: "p2p", LatMs: tc.lat}
		found := false
		for _, field := range peerFields(peer) {
			if field.label == "延迟" {
				found = true
				if field.value != tc.want {
					t.Fatalf("LatMs=%q 显示为 %q，期望 %q", tc.lat, field.value, tc.want)
				}
			}
		}
		if !found {
			t.Fatalf("LatMs=%q 缺少延迟字段", tc.lat)
		}
		route := remoteRoute(peer)
		if route != "直连 · "+tc.want {
			t.Fatalf("LatMs=%q 路由文本=%q", tc.lat, route)
		}
		name, latency := routeLatency(route)
		if name != "直连" || latency != tc.want {
			t.Fatalf("LatMs=%q 拆分结果=%q/%q", tc.lat, name, latency)
		}
		if !strings.Contains(route, tc.want) {
			t.Fatalf("LatMs=%q 路由文本缺少延迟 %q", tc.lat, tc.want)
		}
	}
}
