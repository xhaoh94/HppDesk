package remote

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"syscall"
	"time"
)

const protocol = "hppet-remote/2"

var errHandshake = errors.New("安全握手失败")

// Ephemeral certificates protect the transport. OPAQUE authenticates the TLS
// channel before either peer exchanges media parameters.
func TLSConfig(server bool) (*tls.Config, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	t := &x509.Certificate{SerialNumber: big.NewInt(now.UnixNano()), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(48 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &priv.PublicKey, priv)
	if err != nil {
		return nil, err
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, NextProtos: []string{protocol}, SessionTicketsDisabled: true,
		Certificates:       []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: priv}},
		InsecureSkipVerify: !server, // ephemeral certificates authenticated by OPAQUE bound to this TLS session
		VerifyConnection: func(cs tls.ConnectionState) error {
			if cs.NegotiatedProtocol != protocol || len(cs.PeerCertificates) != 1 {
				return errors.New("远程协议或对端身份不匹配")
			}
			c := cs.PeerCertificates[0]
			return c.CheckSignature(c.SignatureAlgorithm, c.RawTBSCertificate, c.Signature)
		}}
	if server {
		cfg.ClientAuth = tls.RequireAnyClientCert
	}
	return cfg, nil
}

func Dial(ctx context.Context, cfg *tls.Config, local, ip string) (*tls.Conn, error) {
	if IPv4(local) != local || IPv4(ip) != ip || local == "" || ip == "" || local == ip {
		return nil, errors.New("需要两个不同的 IPv4 地址")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	addr := fmt.Sprintf("%s:%d", ip, Port)
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(local)}}
	raw, err := d.DialContext(ctx, "tcp4", addr)
	if err != nil {
		return nil, connectError(addr, err)
	}
	conn := tls.Client(raw, cfg)
	if err := conn.HandshakeContext(ctx); err != nil {
		raw.Close()
		return nil, fmt.Errorf("已连接 %s，但%w。请检查双方版本和设备列表。组网时请检查 QUIC 或 KCP 代理是否改变了来源地址", addr, errHandshake)
	}
	return conn, nil
}

func connectError(addr string, err error) error {
	var netErr net.Error
	// Winsock returns WSA errors, distinct from Go's POSIX errno constants.
	switch {
	case errors.Is(err, syscall.ECONNREFUSED), errors.Is(err, syscall.Errno(10061)):
		return fmt.Errorf("%s 拒绝连接，请确认对方已在「设置 → 远程访问」开启对应的访问方式", addr)
	case errors.Is(err, syscall.EADDRNOTAVAIL), errors.Is(err, syscall.Errno(10049)):
		return errors.New("本机网络地址已变化，请重新连接网络并刷新设备")
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.Errno(10051)), errors.Is(err, syscall.Errno(10065)):
		return fmt.Errorf("无法到达 %s，请确认双方在同一网络，组网连接需更新 VPN 服务组件", addr)
	case errors.As(err, &netErr) && netErr.Timeout():
		return fmt.Errorf("连接 %s 超时，请检查网络和电脑防火墙是否允许 hppet-remote.exe", addr)
	default:
		return fmt.Errorf("无法连接 %s (%w)", addr, err)
	}
}

// ProbeResult 是设备探测结果，附带主机上报的局域网直连候选地址。
type ProbeResult struct {
	State, Platform string
	LANIPs          []string
	PeerIP          string
}

func Probe(ctx context.Context, cfg *tls.Config, local, ip string) (string, string) {
	r := ProbeInfo(ctx, cfg, local, ip)
	return r.State, r.Platform
}

func ProbeInfo(ctx context.Context, cfg *tls.Config, local, ip string) ProbeResult {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	c, err := Dial(ctx, cfg, local, ip)
	if errors.Is(err, errHandshake) {
		return ProbeResult{State: "握手失败"}
	}
	if err != nil {
		return ProbeResult{State: "不可用"}
	}
	defer c.Close()
	deadline, _ := ctx.Deadline()
	c.SetDeadline(deadline)
	if json.NewEncoder(c).Encode(Message{Type: "probe"}) != nil {
		return ProbeResult{State: "不可用"}
	}
	msg, err := NewReader(c).Next()
	if err == nil {
		switch msg.Type {
		case "ready":
			return ProbeResult{State: "可连接", Platform: msg.Platform, LANIPs: msg.LANIPs, PeerIP: msg.PeerIP}
		case "busy":
			return ProbeResult{State: "使用中", Platform: msg.Platform, LANIPs: msg.LANIPs, PeerIP: msg.PeerIP}
		case "unlockable":
			return ProbeResult{State: "可解锁", Platform: msg.Platform, LANIPs: msg.LANIPs, PeerIP: msg.PeerIP}
		case "locked":
			return ProbeResult{State: "桌面已锁", Platform: msg.Platform, LANIPs: msg.LANIPs, PeerIP: msg.PeerIP}
		}
	}
	return ProbeResult{State: "不可用"}
}

// CanReach 用指定的本地 IPv4 快速探测目标主机端口，用于决定优先走局域网直连。
func CanReach(local, ip string, timeout time.Duration) bool {
	if IPv4(local) != local || IPv4(ip) != ip || local == ip {
		return false
	}
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(local)}, Timeout: timeout}
	c, err := d.Dial("tcp4", fmt.Sprintf("%s:%d", ip, Port))
	if err != nil {
		return false
	}
	c.Close()
	return true
}
