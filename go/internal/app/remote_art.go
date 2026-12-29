package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 远程页配色对齐设计稿：蓝色 #2563eb、描边 #e5eaf3、画布 #f4f7fc。
// 设计稿按 1.5 倍导出，代码里的尺寸均已换算为逻辑像素。深色模式使用对应的
// 低亮度颜色，LightDark 的颜色再调用 Alpha 仍然会随主题切换。
var (
	remoteBlue      = s.LightDark(s.Hex("#2563eb"), s.Hex("#60a5fa"))
	remoteBlueHover = s.LightDark(s.Hex("#1d4ed8"), s.Hex("#3b82f6"))
	remoteInk       = s.LightDark(s.Hex("#0f172a"), s.Hex("#f1f5f9"))
	remoteBody      = s.LightDark(s.Hex("#475569"), s.Hex("#cbd5e1"))
	remoteMuted     = s.LightDark(s.Hex("#64748b"), s.Hex("#94a3b8"))
	remoteFaint     = s.LightDark(s.Hex("#94a3b8"), s.Hex("#64748b"))
	remoteCanvas    = s.LightDark(s.Hex("#f4f7fc"), s.Hex("#0b101a"))
	remoteLine      = s.LightDark(s.Hex("#e5eaf3"), s.Hex("#29374f"))
	remoteTrack     = s.LightDark(s.Hex("#e9eef9"), s.Hex("#162033"))
	remoteTint      = s.LightDark(s.Hex("#eff5ff"), s.Hex("#182235"))
	remoteField     = s.LightDark(s.Hex("#f7f9fd"), s.Hex("#131c2c"))
	remoteShadow    = s.LightDark(s.RGBA(15, 23, 42, .07), s.RGBA(0, 0, 0, .32))
	remoteGreen     = s.LightDark(s.Hex("#12b76a"), s.Hex("#34d399"))
	remoteGreenFg   = s.LightDark(s.Hex("#0b8a55"), s.Hex("#34d399"))
	remoteGreenBg   = s.LightDark(s.Hex("#e8f8f0"), s.Hex("#123326"))
	remoteRed       = s.LightDark(s.Hex("#ef4444"), s.Hex("#f87171"))
	remoteAmber     = s.LightDark(s.Hex("#d97706"), s.Hex("#fbbf24"))
	remoteIdleBg    = s.LightDark(s.Hex("#eef2f7"), s.Hex("#1c2430"))
)

var (
	iconWindows = icon(`<path stroke="none" fill="currentColor" d="M2 4.5 10.3 3.3v8H2zM11.6 3.1 22 1.6v9.7H11.6zM2 12.6h8.3v8.1L2 19.5zM11.6 12.6H22v9.8l-10.4-1.5z"/>`)
	iconAndroid = icon(`<path d="m5 4 2 3m12-3-2 3" stroke-width="1.3"/><path stroke="none" fill="currentColor" fill-rule="evenodd" d="M1 17C1 10.8 5.8 6 12 6s11 4.8 11 11ZM6.2 12.3a1.1 1.1 0 1 0 2.2 0 1.1 1.1 0 1 0-2.2 0m9.4 0a1.1 1.1 0 1 0 2.2 0 1.1 1.1 0 1 0-2.2 0"/>`)
	iconLinux   = icon(`<path stroke="none" fill="currentColor" fill-rule="evenodd" d="M12 1.2c-3 0-3.9 2.5-3.9 5.1 0 2.1-.9 3.6-2 5.5-1.2 2.2-1.8 4.3-1.3 6.2L3.5 19c-.8.5-.8 1.8.1 2.1l3.8 1.1c.9.3 1.6 0 2.1-.5 1.6.6 3.7.6 5.1 0 .6.6 1.4.7 2.2.4l3.5-1.4c1-.4 1-1.5.1-2.1l-1.4-.9c.5-2-.2-4.3-1.4-6.4C16.1 9.1 16 8.1 16 6c0-3.1-1.5-4.8-4-4.8ZM9.7 8.3c.4.5 1.7 1.2 2.3 1.2s1.7-.6 2.2-1.2c.2 2.3 2.9 5.3 2.6 8.4-.3 2.7-2.4 4.2-4.8 4.2s-4.6-1.7-4.8-4.2c-.2-2.9 2.1-5.6 2.5-8.4Zm-.4-2.5c0 1.5 1.9 1.5 1.9 0 0-1.8-1.9-1.8-1.9 0Zm3.2 0c0 1.5 2 1.5 2 0 0-1.8-2-1.8-2 0ZM10.4 7.4q1.5-1.2 3.2 0L12 8.5Z"/>`)
)

// devicePlatform 返回平台显示名、图标及图标底板的渐变起止色。
func devicePlatform(platform string) (string, *ui.SVG, s.Color, s.Color) {
	switch platform {
	case "windows":
		return "Windows", iconWindows, s.Hex("#5aa4ff"), s.Hex("#2563eb")
	case "linux":
		return "Linux", iconLinux, s.Hex("#fbbf24"), s.Hex("#f97316")
	case "android":
		return "Android", iconAndroid, s.Hex("#4ade80"), s.Hex("#16a34a")
	default:
		return "远程设备", iconMonitor, s.Hex("#cbd5e1"), s.Hex("#64748b")
	}
}

// platformTile 是设备行左侧的平台图标底板，带同色系柔和投影。
func platformTile(platform string, size float32) {
	_, glyph, top, bottom := devicePlatform(platform)
	ui.Box().Style(s.Width(size), s.Height(size), s.Radius(size*.28), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Shadow(s.BoxShadow{Y: 4, Blur: 10, Color: bottom.Alpha(.30)}),
		ui.GradientFill(ui.LinearGradient{From: top, To: bottom, Angle: 148})).Children(func() {
		ui.Icon(glyph).Style(s.FontSize(size*.56), s.TextColor(s.Hex("#ffffff")))
	})
}
