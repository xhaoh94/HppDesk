// Package remote describes the local worker messages and hppet remote desktop v2.
package remote

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/netip"
	"slices"
	"strings"
)

const Port = 17444

const CanView = Available

// 与 TailRTC 中的枚举对应。每次连接只协商一种编码。
type Codec uint8

const (
	H264 Codec = iota
	H265
	AV1
)

var Codecs = [...]Codec{H264, H265, AV1}

// CodecFallbacks 返回以 preferred 开始、再按兼容性优先级尝试的编码器顺序。
// 首选编码不可用时，控制端可以在发起媒体协商前降级到其他本地支持的编码。
func CodecFallbacks(preferred Codec) []Codec {
	result := make([]Codec, 0, len(Codecs))
	if slices.Contains(Codecs[:], preferred) {
		result = append(result, preferred)
	}
	for _, codec := range Codecs {
		if codec != preferred {
			result = append(result, codec)
		}
	}
	return result
}

func (c Codec) String() string {
	switch c {
	case H264:
		return "H.264"
	case H265:
		return "H.265"
	case AV1:
		return "AV1"
	}
	return "未知编码"
}

type Quality struct {
	Width, Height, FPS, Mbps int
	Codec                    Codec
}

const (
	// DefaultFPS 是默认首选帧率；60 FPS 能明显改善操作跟手度和动态画面流畅度。
	DefaultFPS     = 60
	MaxVideoWidth  = 3840
	MaxVideoHeight = 2160
	MaxFrameBytes  = MaxVideoWidth * MaxVideoHeight * 3 / 2
)

var Resolutions = [...]struct {
	Width, Height int
	Label         string
}{
	{1280, 720, "720p"}, {1920, 1080, "1080p"}, {2560, 1440, "2K"}, {MaxVideoWidth, MaxVideoHeight, "4K"},
}

func (q Quality) Resolution() string {
	for _, size := range Resolutions {
		if q.Width == size.Width && q.Height == size.Height {
			return size.Label
		}
	}
	return ""
}

var FrameRates = [...]int{24, 30, 60, 120}
var Presets = []Quality{{1280, 720, 60, 3, H264}, {1920, 1080, 60, 8, H264}, {1920, 1080, 60, 15, H264}}

func (q Quality) Valid() bool {
	return q.Codec <= AV1 && q.Resolution() != "" && slices.Contains(FrameRates[:], q.FPS) && q.Mbps >= 1 && q.Mbps <= 50
}

type DevicePrefs struct {
	Platform string  `json:"platform,omitempty"`
	Quality  Quality `json:"quality,omitzero"`
	Password string  `json:"password,omitempty"`
	// WakeMAC 与 WakeIP 是控制端保存的远程开机目标。WakeRelayIP 非空时
	// 由该组网节点代为发送唤醒包，留空表示由控制端本机发送。
	WakeMAC     string `json:"wakeMac,omitempty"`
	WakeIP      string `json:"wakeIp,omitempty"`
	WakeRelayIP string `json:"wakeRelayIp,omitempty"`
}

// WakeAdapter 描述被控端的一块物理网卡，供控制端保存后发送网络唤醒包。
type WakeAdapter struct {
	MAC  string `json:"mac"`
	IPv4 string `json:"ipv4"`
}

type Peer struct{ ID, IP, Name string }

func IPv4(s string) string {
	a, err := netip.ParseAddr(strings.SplitN(strings.TrimSpace(s), "/", 2)[0])
	if err != nil || !a.Is4() || !a.IsGlobalUnicast() {
		return ""
	}
	return a.String()
}

// ListenScope pins automatic resumption to the explicit choice on the host.
type ListenScope struct {
	Profile, Network string
	LAN              LAN
	Control          bool
}

// Pipe traffic only. Never forward an incoming network message to this interface.
type Command struct {
	Op                                    string
	Credential                            []byte
	// CredentialRecord 是仅供 SYSTEM worker 使用的本机解密后 OPAQUE 注册记录；
	// 普通用户 worker 仍使用当前用户 DPAPI 封装的 Credential。
	CredentialRecord                      []byte
	LAN                                   LAN
	Local                                 string
	Peers                                 []Peer
	Target                                Peer
	Quality                               Quality
	Request                               uint64
	Control                               bool
	Clipboard, Privacy, LockAfter, Unlock bool
	KeepAwake                             bool
	// Audio 为 true 时允许向控制端传输被控端系统声音；AudioMute 会在
	// 传输期间静音被控端本地播放，会话结束后恢复。
	Audio, AudioMute bool
	// Files 允许被控端接受文件传输会话，与控制会话相互独立。
	Files bool
	// Privileged 表示 Windows 被控端通过高权限服务启动交互式 SYSTEM worker。
	Privileged       bool
	DeviceKey, Route string
	DevicePassword   string
	Clip             *LocalClip
}

type Event struct {
	State, Detail  string
	Version        string
	Peer           Peer
	Request        uint64
	Control        bool
	Quality        Quality
	Platform       string
	DevicePassword string
	ClearPassword  bool
	Clip           *LocalClip
	// Wake 是成功会话中被控端上报的本机物理网卡信息（固定数组保持 Event 可比较）。
	Wake [8]WakeAdapter
}

// Screen identifies one attached output. Only the host resolves IDs to a capture target.
type Screen struct {
	ID      uint32 `json:"id"`
	Name    string `json:"name"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Primary bool   `json:"primary,omitempty"`
	Virtual bool   `json:"virtual,omitempty"`
	// Managed 表示这是本次远程会话创建并管理的虚拟桌面，可单独调整分辨率。
	Managed bool `json:"managed,omitempty"`
	// CanRemove 表示可移除；虚拟显示器驱动按创建顺序倒序移除，仅最后创建的桌面可移除。
	CanRemove bool `json:"canRemove,omitempty"`
}

// ScreenMode 是虚拟桌面支持的分辨率。
type ScreenMode struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

func (m ScreenMode) Valid() bool {
	return m.Width >= 640 && m.Width <= 7680 && m.Height >= 480 && m.Height <= 4320
}

// DefaultVirtualModes 是常见虚拟显示驱动支持的标准分辨率，
// 用于宿主未上报模式列表时作为回退。
func DefaultVirtualModes() []ScreenMode {
	return []ScreenMode{
		{1024, 768}, {1360, 768}, {1440, 900}, {1600, 900}, {1600, 1200},
		{1920, 1080}, {1920, 1200}, {2560, 1440}, {3840, 2160},
	}
}

// AdaptiveScreenMode 按控制端分辨率挑选最接近的虚拟桌面分辨率；
// 虚拟显示器驱动只有固定模式时，用于“自适应”选项。
func AdaptiveScreenMode(modes []ScreenMode, controlWidth, controlHeight int) ScreenMode {
	if len(modes) == 0 {
		modes = DefaultVirtualModes()
	}
	if controlWidth < 1 || controlHeight < 1 {
		return modes[0]
	}
	cw, ch := controlWidth, controlHeight
	if cw < ch {
		cw, ch = ch, cw
	}
	best := modes[0]
	bestScore := math.MaxFloat64
	for _, m := range modes {
		if !m.Valid() {
			continue
		}
		mw, mh := m.Width, m.Height
		if mw < mh {
			mw, mh = mh, mw
		}
		if mw == cw && mh == ch {
			return m
		}
		dl := float64(mw-cw) / float64(cw)
		ds := float64(mh-ch) / float64(ch)
		score := dl*dl + ds*ds
		if score < bestScore {
			best, bestScore = m, score
		}
	}
	return best
}

const MaxScreens = 8

// MaxVirtuals 是单次会话可创建的临时虚拟桌面上限。
const MaxVirtuals = 4

type DisplayList struct {
	Screens   []Screen     `json:"screens"`
	CanExtend bool         `json:"canExtend,omitempty"`
	Modes     []ScreenMode `json:"modes,omitempty"`
}

func (d *DisplayList) Valid() bool {
	if d == nil || len(d.Screens) == 0 || len(d.Screens) > MaxScreens {
		return false
	}
	seen := map[uint32]bool{}
	for i, s := range d.Screens {
		if s.ID == 0 || seen[s.ID] || s.Width <= 0 || s.Width > 32768 || s.Height <= 0 || s.Height > 32768 || len(s.Name) > 96 || (i == 0) != s.Primary {
			return false
		}
		seen[s.ID] = true
	}
	return true
}

// Wire messages are newline-delimited, bounded, and scoped to a single TLS connection.
type Message struct {
	Displays     *DisplayList `json:"displays,omitempty"`
	ScreenID     uint32       `json:"screenId,omitempty"`
	ActiveScreen uint32       `json:"activeScreen,omitempty"`
	StreamID     uint32       `json:"streamId,omitempty"`
	Width        int          `json:"width,omitempty"`
	Height       int          `json:"height,omitempty"`
	Extend       bool         `json:"extend,omitempty"`
	Reason       string       `json:"reason,omitempty"`
	Version      string       `json:"version,omitempty"`
	Proof        []byte       `json:"proof,omitempty"`
	Type         string       `json:"type"`
	// Purpose 在 login 中区分普通远程控制与文件传输会话。
	Purpose  string  `json:"purpose,omitempty"`
	SDP      string  `json:"sdp,omitempty"`
	Quality  Quality `json:"quality,omitzero"`
	Control  bool    `json:"control,omitempty"`
	Platform string  `json:"platform,omitempty"`
	// Privileged 表示 Windows 被控端由高权限服务启动，可操作管理员窗口、
	// UAC 和锁屏界面，并支持发送 Ctrl+Alt+Del。
	Privileged bool `json:"privileged,omitempty"`
	// ShowCursor 为 false 时宿主不把系统指针嵌入视频，由控制端本地绘制指针，
	// 消除视频帧队列造成的光标延迟（缺省 true 以兼容桌面查看端）。
	ShowCursor *bool `json:"showCursor,omitempty"`
	// LANIPs 是主机应答中上报的局域网 IPv4，供控制端优先直连局域网降延迟。
	LANIPs []string `json:"lanIps,omitempty"`
	// PeerIP 是主机探测时实际看到的连接来源 IPv4，用于控制端确认局域网直连未被 NAT 改写。
	PeerIP    string `json:"peerIp,omitempty"`
	Clipboard bool   `json:"clipboard,omitempty"`
	// 被控端在 answer 中声明当前桌面环境支持的会话设置。
	PrivacySupported   bool `json:"privacySupported,omitempty"`
	LockAfterSupported bool `json:"lockAfterSupported,omitempty"`
	// AudioSupported 表示被控端允许并支持传输系统声音；Audio 在 offer/prefs
	// 中是控制端请求，在 answer 中是当前是否已启用声音传输。使用指针以区分
	// 旧客户端未携带该字段（nil）和明确关闭（false）。
	AudioSupported bool  `json:"audioSupported,omitempty"`
	Audio          *bool `json:"audio,omitempty"`
	// Privacy 与 LockAfter 是控制端在 offer/prefs 中请求的会话选项，
	// 被控端仅在有键鼠控制权限时采纳，具体见 host.session。
	Privacy        bool       `json:"privacy,omitempty"`
	LockAfter      bool       `json:"lockAfter,omitempty"`
	Locked         bool       `json:"locked,omitempty"`
	SystemPassword []byte     `json:"systemPassword,omitempty"`
	Account        string     `json:"account,omitempty"`
	TextOnly       bool       `json:"textOnly,omitempty"`
	Block          *ClipBlock `json:"block,omitempty"`
	// Wake 是 answer 中上报的物理网卡信息；WakeMAC/WakeIP 是经密码认证后
	// 请求被控端或组网中继节点代发唤醒包的目标。
	Wake    []WakeAdapter `json:"wake,omitempty"`
	WakeMAC string        `json:"wakeMac,omitempty"`
	WakeIP  string        `json:"wakeIp,omitempty"`
}

type Reader struct{ *bufio.Reader }

func NewReader(r io.Reader) Reader { return Reader{bufio.NewReaderSize(r, 32*1024)} }
func (r Reader) Next() (Message, error) {
	var msg Message
	b, err := r.ReadSlice('\n')
	if err != nil {
		return msg, err
	}
	if err = json.Unmarshal(b, &msg); err != nil || msg.Type == "" || len(msg.Proof) > 1024 || len(msg.SDP) > 16384 || len(msg.PeerIP) > 64 || len(msg.Purpose) > 16 || strings.ContainsRune(msg.SDP, 0) {
		return Message{}, errors.New("远程端返回了无效的会话数据")
	}
	if !msg.validLANIPs() {
		return Message{}, errors.New("远程端返回了无效的局域网地址")
	}
	if !msg.validWake() {
		return Message{}, errors.New("远程端返回了无效的唤醒数据")
	}
	return msg, nil
}

// validLANIPs 限制主机上报的局域网 IPv4 候选数量与格式。
func (m Message) validLANIPs() bool {
	if len(m.LANIPs) > 8 {
		return false
	}
	for _, s := range m.LANIPs {
		a, err := netip.ParseAddr(s)
		if err != nil || !a.Is4() || !a.IsPrivate() {
			return false
		}
	}
	return true
}

// validWake 限制中途消息里携带的唤醒字段：answer 最多上报 8 块网卡，
// 请求字段则必须是规范化前的 MAC 与私有 IPv4。
func (m Message) validWake() bool {
	if len(m.Wake) > 8 || len(m.WakeMAC) > 32 || len(m.WakeIP) > 64 {
		return false
	}
	for _, a := range m.Wake {
		if _, ok := NormalizeMAC(a.MAC); !ok || IPv4(a.IPv4) == "" {
			return false
		}
	}
	return true
}
