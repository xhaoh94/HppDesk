package core

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// cliName 返回与内核同目录的 easytier-cli 文件名。
func cliName() string {
	if os.PathSeparator == '\\' {
		return "easytier-cli.exe"
	}
	return "easytier-cli"
}

// FetchPeers 调用 easytier-cli 读取已组网节点（默认 RPC 端口）。
func FetchPeers(corePath string) ([]PeerInfo, error) {
	return FetchPeersAt(corePath, "127.0.0.1:15888")
}

// FetchPeersAt 调用 easytier-cli 读取已组网节点。
func FetchPeersAt(corePath, rpc string) ([]PeerInfo, error) {
	if corePath == "" {
		return nil, nil
	}
	cli := filepath.Join(filepath.Dir(corePath), cliName())
	if _, err := os.Stat(cli); err != nil {
		return nil, fmt.Errorf("当前内核目录里没有 %s，无法读取节点列表", cliName())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cli, "-o", "json", "--rpc-portal", rpc, "peer")
	prepareCommand(cmd)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("读取节点列表超时")
	}
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			stderr := string(exit.Stderr)
			if strings.Contains(stderr, "failed to connect") || strings.Contains(stderr, "10061") {
				return nil, fmt.Errorf("内核没有运行，或 RPC 端口不可用")
			}
			line := strings.Split(strings.TrimSpace(stderr), "\n")[0]
			if line == "" {
				line = "查询节点列表失败"
			}
			return nil, fmt.Errorf("%s", line)
		}
		return nil, fmt.Errorf("调用 easytier-cli 失败：%w", err)
	}

	var raw []map[string]any
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("解析节点数据失败：%w", err)
	}
	peers := make([]PeerInfo, 0, len(raw))
	for _, item := range raw {
		peers = append(peers, PeerInfo{
			ID:          textField(item, "id"),
			IPv4:        textField(item, "ipv4"),
			CIDR:        textField(item, "cidr"),
			Hostname:    textField(item, "hostname"),
			Cost:        textField(item, "cost"),
			LatMs:       textField(item, "lat_ms"),
			LossRate:    textField(item, "loss_rate"),
			RxBytes:     textField(item, "rx_bytes"),
			TxBytes:     textField(item, "tx_bytes"),
			TunnelProto: textField(item, "tunnel_proto"),
			NatType:     textField(item, "nat_type"),
			Version:     textField(item, "version"),
		})
	}
	// easytier-cli peer 对中继节点没有直连连接，tunnel_proto 为空且
	// loss_rate 回退成 0.0%；从 route 的下一跳补齐协议/丢包率与路径延迟。
	if needsRelayRouteStats(peers) {
		if routes, err := fetchRoutes(cli, rpc); err == nil {
			fillRelayRouteStats(peers, routes)
		}
	}
	return peers, nil
}

type cliRoute struct {
	IPv4             string  `json:"ipv4"`
	Hostname         string  `json:"hostname"`
	NextHopIPv4      string  `json:"next_hop_ipv4"`
	NextHopHostname  string  `json:"next_hop_hostname"`
	PathLatency      float64 `json:"path_latency"`
	PathLatencyFirst float64 `json:"path_latency_lat_first"`
}

func fetchRoutes(cli, rpc string) ([]cliRoute, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cli, "-o", "json", "--rpc-portal", rpc, "route")
	prepareCommand(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var routes []cliRoute
	if err := json.Unmarshal(out, &routes); err != nil {
		return nil, err
	}
	return routes, nil
}

func isRelayCost(cost string) bool {
	c := strings.ToLower(strings.TrimSpace(cost))
	return strings.Contains(c, "relay") && !strings.HasPrefix(c, "relay(0)")
}

func needsRelayRouteStats(peers []PeerInfo) bool {
	for _, p := range peers {
		if isRelayCost(p.Cost) && (p.TunnelProto == "" || p.TunnelProto == "-") {
			return true
		}
	}
	return false
}

func bareIPv4(addr string) string {
	addr = strings.TrimSpace(addr)
	if i := strings.IndexByte(addr, '/'); i >= 0 {
		addr = addr[:i]
	}
	return addr
}

func routeLatency(r cliRoute) float64 {
	if r.PathLatency > 0 {
		return r.PathLatency
	}
	if r.PathLatencyFirst > 0 {
		return r.PathLatencyFirst
	}
	return 0
}

func fillRelayRouteStats(peers []PeerInfo, routes []cliRoute) {
	byIP := make(map[string]int, len(peers))
	byHost := make(map[string]int, len(peers))
	for i := range peers {
		if ip := bareIPv4(peers[i].IPv4); ip != "" {
			byIP[ip] = i
		}
		if ip := bareIPv4(peers[i].CIDR); ip != "" {
			if _, ok := byIP[ip]; !ok {
				byIP[ip] = i
			}
		}
		if h := strings.TrimSpace(peers[i].Hostname); h != "" {
			byHost[h] = i
		}
	}
	for i := range peers {
		p := &peers[i]
		if !isRelayCost(p.Cost) {
			continue
		}
		needConnStats := p.TunnelProto == "" || p.TunnelProto == "-"
		needLatency := p.LatMs == "" || p.LatMs == "-" || p.LatMs == "0.00" || p.LatMs == "0"
		if !needConnStats && !needLatency {
			continue
		}
		var route cliRoute
		found := false
		for _, r := range routes {
			if ip := bareIPv4(p.IPv4); ip != "" && bareIPv4(r.IPv4) == ip {
				route, found = r, true
				break
			}
			if p.Hostname != "" && r.Hostname == p.Hostname {
				route, found = r, true
				break
			}
		}
		if !found {
			continue
		}
		if needLatency {
			if ms := routeLatency(route); ms > 0 {
				p.LatMs = fmt.Sprintf("%.2f", ms)
			}
		}
		if !needConnStats {
			continue
		}
		nhIP := bareIPv4(route.NextHopIPv4)
		if nhIP == "" || strings.EqualFold(nhIP, "DIRECT") || nhIP == "-" {
			continue
		}
		nhIdx, ok := byIP[nhIP]
		if !ok && route.NextHopHostname != "" {
			nhIdx, ok = byHost[route.NextHopHostname]
		}
		if !ok || nhIdx == i {
			continue
		}
		nh := peers[nhIdx]
		if nh.TunnelProto != "" && nh.TunnelProto != "-" {
			p.TunnelProto = nh.TunnelProto
		}
		if nh.LossRate != "" && nh.LossRate != "-" {
			p.LossRate = nh.LossRate
		}
	}
}

// textField 把 JSON 里的数字或字符串统一成字符串。
func textField(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch value := v.(type) {
	case string:
		return value
	case float64:
		if value == float64(int64(value)) {
			return fmt.Sprintf("%d", int64(value))
		}
		return fmt.Sprintf("%v", value)
	default:
		return fmt.Sprintf("%v", value)
	}
}
