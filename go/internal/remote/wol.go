package remote

import (
	"encoding/binary"
	"net"
	"net/netip"
	"strings"
	"time"
)

// Wake-on-LAN 使用标准 102 字节魔术包。控制端只在与目标处于同一子网的本机
// 接口上发送，或者把请求交给同网段的组网节点代发（中继）。
const (
	wakePort       = 9
	wakePacketSize = 102
)

// NormalizeMAC 接受冒号或短横线分隔的 6 字节 MAC，返回大写冒号形式。
func NormalizeMAC(raw string) (string, bool) {
	s := strings.ToUpper(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, "-", ":")
	parts := strings.Split(s, ":")
	if len(parts) != 6 {
		return "", false
	}
	var out [6]byte
	for i, part := range parts {
		if len(part) != 2 {
			return "", false
		}
		hi, ok1 := hexNibble(part[0])
		lo, ok2 := hexNibble(part[1])
		if !ok1 || !ok2 {
			return "", false
		}
		out[i] = hi<<4 | lo
	}
	if out == [6]byte{} || out[0]&1 != 0 {
		return "", false // 全零与组播地址不是可用网卡地址
	}
	return strings.ToUpper(net.HardwareAddr(out[:]).String()), true
}

func hexNibble(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// BuildMagicPacket 构造 6 个 0xFF 加 16 遍目标 MAC 的魔术包。
func BuildMagicPacket(mac string) ([wakePacketSize]byte, bool) {
	var packet [wakePacketSize]byte
	normalized, ok := NormalizeMAC(mac)
	if !ok {
		return packet, false
	}
	hw, err := net.ParseMAC(normalized)
	if err != nil || len(hw) != 6 {
		return packet, false
	}
	for i := 0; i < 6; i++ {
		packet[i] = 0xFF
	}
	for i := 6; i < wakePacketSize; i++ {
		packet[i] = hw[(i-6)%6]
	}
	return packet, true
}

// wakeBroadcast 返回前缀的定向广播地址。
func wakeBroadcast(p netip.Prefix) (netip.Addr, bool) {
	p = p.Masked()
	if !p.IsValid() || !p.Addr().Is4() || p.Bits() > 30 {
		return netip.Addr{}, false
	}
	addr := p.Addr().As4()
	network := binary.BigEndian.Uint32(addr[:])
	mask := ^uint32(0) << uint(32-p.Bits())
	broadcast := network | ^mask
	var out [4]byte
	binary.BigEndian.PutUint32(out[:], broadcast)
	return netip.AddrFrom4(out), true
}

// wakeSubnet 返回某个能直达目标的本地接口（同网段）。
func wakeSubnet(locals []LAN, ipv4 string) (LAN, bool) {
	for _, l := range locals {
		if l.Allows(ipv4) {
			return l, true
		}
	}
	return LAN{}, false
}

// SendWakeWith 在 locals 中寻找与目标同网段的接口并发送三次魔术包。
// locals 为空时枚举本机接口。
func SendWakeWith(mac, ipv4 string, locals []LAN) bool {
	packet, ok := BuildMagicPacket(mac)
	if !ok {
		return false
	}
	target, err := netip.ParseAddr(IPv4(ipv4))
	if err != nil || !target.Is4() {
		return false
	}
	if len(locals) == 0 {
		locals = LANs("")
	}
	for _, l := range locals {
		if !l.Allows(ipv4) {
			continue
		}
		broadcast, ok := wakeBroadcast(l.Prefix)
		if !ok {
			continue
		}
		source := &net.UDPAddr{IP: net.IP(l.Prefix.Addr().AsSlice()), Port: 0}
		dest := &net.UDPAddr{IP: net.IP(broadcast.AsSlice()), Port: wakePort}
		// 先绑定到命中网段的本地地址；某些平台（如安卓 VPN 旁路）拒绝
		// 绑定时退回系统路由选择。
		conn, err := net.DialUDP("udp4", source, dest)
		if err != nil {
			conn, err = net.DialUDP("udp4", nil, dest)
		}
		if err != nil {
			continue
		}
		sent := false
		for attempt := 0; attempt < 3; attempt++ {
			if attempt > 0 {
				time.Sleep(120 * time.Millisecond)
			}
			_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
			if _, err := conn.Write(packet[:]); err == nil {
				sent = true
			}
		}
		_ = conn.Close()
		if sent {
			return true
		}
	}
	return false
}

// SendWake 枚举本机接口后发送唤醒包。
func SendWake(mac, ipv4 string) bool { return SendWakeWith(mac, ipv4, nil) }

// WakeTargetAllowed 判断目标是否位于本机某个可直接广播的局域网子网内。
// 被控端在代发组网节点中继请求前用它校验，避免被当作任意 UDP 放大器。
func WakeTargetAllowed(ipv4 string) bool {
	_, ok := MatchLAN(LANs(""), IPv4(ipv4))
	return ok
}

// LocalWakeAdapters 上报本机可供远程开机使用的物理网卡：需要一块可用网卡、
// 非全零 MAC 与一个私有 IPv4 地址。虚拟组网与容器网卡会被排除。
func LocalWakeAdapters() []WakeAdapter {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var list []WakeAdapter
	seen := map[string]bool{}
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 || i.Flags&net.FlagBroadcast == 0 {
			continue
		}
		if len(i.HardwareAddr) != 6 || isZeroMAC(i.HardwareAddr) {
			continue
		}
		name := strings.ToLower(i.Name)
		if virtualAdapter(name) {
			continue
		}
		mac, ok := NormalizeMAC(i.HardwareAddr.String())
		if !ok {
			continue
		}
		addrs, _ := i.Addrs()
		for _, addr := range addrs {
			p, err := netip.ParsePrefix(addr.String())
			if err != nil || !p.Addr().Is4() || !p.Addr().IsPrivate() || p.Bits() < 8 || p.Bits() > 30 {
				continue
			}
			ip := p.Addr().String()
			if seen[mac+ip] {
				continue
			}
			seen[mac+ip] = true
			list = append(list, WakeAdapter{MAC: mac, IPv4: ip})
			break
		}
		if len(list) >= 8 {
			break
		}
	}
	return list
}

func isZeroMAC(hw net.HardwareAddr) bool {
	for _, b := range hw {
		if b != 0 {
			return false
		}
	}
	return true
}

func virtualAdapter(name string) bool {
	for _, prefix := range []string{"easytier", "tailscale", "zerotier", "vethernet", "vmware", "virtualbox", "hyper-v", "wsl", "docker", "veth", "br-"} {
		if strings.HasPrefix(name, prefix) || strings.Contains(name, prefix) {
			return true
		}
	}
	return false
}
