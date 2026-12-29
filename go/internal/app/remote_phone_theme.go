package app

import s "github.com/egoist/mygo/style"

// 安卓远控浮层配色：跟随主应用的浅色/深色主题与主题颜色（强调色）。
// 面板、文字、边框直接用 Palette 令牌，切换主题或强调色时自动生效；
// 需要固定色阶的只在这里用 LightDark 配对一次，避免在渲染期反复注册。
var (
	// phoneLetterbox 是远程画面比例与屏幕不符时四周留边的底色。
	// 它是视频画布的一部分，无论浅色/深色主题都固定纯黑，不跟随主题。
	phoneLetterbox = s.Hex("#000000")

	phonePanelBg     = s.Palette.Surface
	phonePanelBorder = s.Palette.Border
	phonePanelShadow = s.LightDark(s.RGBA(15, 23, 42, .18), s.RGBA(0, 0, 0, .46))
	phoneScrim       = s.LightDark(s.RGBA(15, 23, 42, .32), s.RGBA(0, 0, 0, .46))

	phoneCardBg     = s.Palette.Background
	phoneCardBorder = s.Palette.Border
	phoneInk        = s.Palette.Text
	phoneMuted      = s.Palette.TextMuted
	phoneAccent     = s.Palette.Accent
	phoneAccentInk  = s.Palette.AccentText
	phoneAccentSoft = s.Palette.Accent.Alpha(.12)
	phoneAccentLine = s.Palette.Accent.Alpha(.48)

	phoneDanger      = s.Palette.Danger
	phoneDangerSoft  = s.Palette.Danger.Alpha(.12)
	phoneDangerLine  = s.Palette.Danger.Alpha(.30)
	phoneDangerHover = s.Palette.Danger.Alpha(.20)

	// 悬浮在画面上的玻璃控件（鼠标键、滚轮、横屏操作按钮）。
	phoneGlassBg      = s.LightDark(s.RGBA(255, 255, 255, .88), s.RGBA(18, 24, 34, .86))
	phoneGlassHover   = s.LightDark(s.RGBA(255, 255, 255, .98), s.RGBA(30, 38, 50, .94))
	phoneGlassPressed = s.LightDark(s.Hex("#dbe8ff"), s.Hex("#33455f"))
	phoneGlassBorder  = s.LightDark(s.RGBA(190, 205, 225, .78), s.RGBA(120, 140, 166, .34))
	phoneGlassInk     = s.LightDark(s.Hex("#233450"), s.Hex("#e6eef9"))
	phoneGlassShadow  = s.LightDark(s.RGBA(15, 23, 42, .22), s.RGBA(0, 0, 0, .42))
	phoneKnobBg       = s.LightDark(s.Hex("#ffffff"), s.Hex("#263244"))
	phoneKnobBorder   = s.LightDark(s.Hex("#becde1"), s.Hex("#3b4c65"))
)
