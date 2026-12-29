package core

import (
	"encoding/json"
	"testing"
)

func TestFillRelayRouteStats(t *testing.T) {
	peers := []PeerInfo{
		{ID: "1", Hostname: "ylk", IPv4: "10.144.0.3", CIDR: "10.144.0.3/24", Cost: "Local", LatMs: "-", LossRate: "-", TunnelProto: "-"},
		{ID: "2", Hostname: "relaytest", IPv4: "10.144.0.250", CIDR: "10.144.0.250/24", Cost: "relay(2)", LatMs: "782.00", LossRate: "0.0%", TunnelProto: ""},
		{ID: "3", Hostname: "relay-sg", IPv4: "10.144.0.2", CIDR: "10.144.0.2/24", Cost: "p2p", LatMs: "310.99", LossRate: "1.0%", TunnelProto: "tcp"},
	}
	routes := []cliRoute{{
		IPv4: "10.144.0.250/24", Hostname: "relaytest",
		NextHopIPv4: "10.144.0.2/24", NextHopHostname: "relay-sg",
		PathLatency: 677, PathLatencyFirst: 650,
	}}
	fillRelayRouteStats(peers, routes)
	relay := peers[1]
	if relay.LatMs != "782.00" || relay.LossRate != "1.0%" || relay.TunnelProto != "tcp" {
		t.Fatalf("中继节点未正确补齐指标: %+v", relay)
	}
	if peers[0].LatMs != "-" || peers[2].LossRate != "1.0%" || peers[2].TunnelProto != "tcp" {
		t.Fatalf("非相关节点被错误修改: %+v", peers)
	}

	peers[1].LatMs = "0.00"
	fillRelayRouteStats(peers, routes)
	if peers[1].LatMs != "677.00" {
		t.Fatalf("中继节点缺失延迟时应取路径延迟，实际=%q", peers[1].LatMs)
	}
}

func TestAndroidPeerStatsMissingLossDefaultsZero(t *testing.T) {
	_, loss, _, _, proto := androidPeerStats(map[string]any{
		"conns": []any{map[string]any{
			"tunnel": map[string]any{"tunnel_type": "tcp"},
			"stats":  map[string]any{"latency_us": "1200"},
		}},
	})
	if loss != "0.0%" || proto != "tcp" {
		t.Fatalf("缺少 loss_rate 应视为 0.0%%: loss=%q proto=%q", loss, proto)
	}
}

func TestParseAndroidRelayPeerMetrics(t *testing.T) {
	raw, err := json.Marshal(map[string]any{
		"map": map[string]any{
			"hppet-p1": map[string]any{
				"my_node_info": map[string]any{"peer_id": 1, "hostname": "mumu"},
				"peer_route_pairs": []any{
					map[string]any{
						// 中继节点没有 peer/conns，只能从 route 取延迟并参考下一跳。
						"route": map[string]any{
							"peer_id": 2, "hostname": "archlinux", "cost": 2,
							"path_latency": 677, "path_latency_latency_first": 650,
							"next_hop_peer_id": 3, "version": "2.7.1",
							"stun_info": map[string]any{"udp_nat_type": 4},
						},
					},
					map[string]any{
						"route": map[string]any{"peer_id": 3, "hostname": "relay-sg", "cost": 1, "version": "2.7.1"},
						"peer": map[string]any{
							"peer_id": 3,
							"conns": []any{
								map[string]any{
									"loss_rate": 0.01,
									"tunnel":    map[string]any{"tunnel_type": "tcp"},
									"stats": map[string]any{
										"latency_us": 310990, "rx_bytes": 1000, "tx_bytes": 2000,
									},
								},
							},
						},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	peers, err := parseAndroidPeersForInstance(string(raw), "hppet-p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(peers) != 3 {
		t.Fatalf("节点数量错误: %+v", peers)
	}
	relay := peers[1]
	if relay.Hostname != "archlinux" || relay.Cost != "relay(2)" {
		t.Fatalf("中继节点解析错误: %+v", relay)
	}
	if relay.LatMs != "677.00" || relay.LossRate != "1.0%" || relay.TunnelProto != "tcp" {
		t.Fatalf("中继节点缺少延迟/丢包率/协议: %+v", relay)
	}
	if relay.NatType != "Restricted" || relay.Version != "2.7.1" {
		t.Fatalf("中继节点 NAT/版本错误: %+v", relay)
	}
	next := peers[2]
	if next.LatMs != "310.99" || next.LossRate != "1.0%" || next.TunnelProto != "tcp" {
		t.Fatalf("直连节点指标被破坏: %+v", next)
	}
}
