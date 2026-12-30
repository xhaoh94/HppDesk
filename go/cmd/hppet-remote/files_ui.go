//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	ftTransferGlyph    = loginIcon(`<path d="M4 7V5a2 2 0 0 1 2-2h3l2 2h7a2 2 0 0 1 2 2v2"/><path d="M2 9a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2l-1.2 9.2a2 2 0 0 1-2 1.8H5.2a2 2 0 0 1-2-1.8z"/><path d="M8 13v4m0 0-2-2m2 2 2-2M16 17v-4m0 0-2 2m2-2 2 2"/>`)
	ftFolderGlyph      = loginIcon(`<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`)
	ftFileGlyph        = loginIcon(`<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6"/>`)
	ftCheckGlyph       = loginIcon(`<path d="M20 6 9 17l-5-5"/>`)
	ftUpGlyph          = loginIcon(`<path d="m18 15-6-6-6 6"/>`)
	ftChevronDownGlyph = loginIcon(`<path d="m6 9 6 6 6-6"/>`)
	ftRefreshGlyph     = loginIcon(`<path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/>`)
	ftPlusGlyph        = loginIcon(`<path d="M5 12h14"/><path d="M12 5v14"/>`)
	ftCloseGlyph       = loginIcon(`<path d="M5 5l14 14M19 5 5 19"/>`)
	ftComputerGlyph    = loginIcon(`<rect x="2" y="4" width="20" height="14" rx="2"/><path d="M8 22h8m-4-4v4"/>`)
	ftUploadGlyph      = loginIcon(`<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="m17 8-5-5-5 5"/><path d="M12 3v13"/>`)

	ftActionStyle = s.Of(s.Height(30), s.Padding(0, 10), s.Radius(9), s.Gap(6), s.Align(s.Center), s.Justify(s.Center),
		s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(loginInk), s.Background(s.Hex("#eef3f8")), s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.Hex("#e1eaf3"))), s.Disabled(s.Opacity(.45)))
	ftSmallStyle = s.Of(s.Height(26), s.Padding(0, 8), s.Radius(7), s.Gap(5), s.Align(s.Center), s.Justify(s.Center),
		s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(loginMuted), s.Background(s.Hex("#eef3f8")), s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.Hex("#e1eaf3"))), s.Disabled(s.Opacity(.45)))
	ftPrimaryStyle = s.Of(s.Height(36), s.Padding(0, 16), s.Radius(10), s.Gap(8), s.Align(s.Center), s.Justify(s.Center),
		s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(loginWhite), s.Background(loginTeal), s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.Hex("#0d7462"))), s.Disabled(s.Opacity(.42)))
	ftDangerStyle  = s.Of(ftPrimaryStyle, s.Background(s.Hex("#d94c57")), s.Hover(s.Background(s.Hex("#c43f4a"))))
	ftRowNameStyle = s.Of(s.Grow(1), s.MinWidth(0), s.Height(30), s.Padding(0, 4), s.Gap(7), s.Align(s.Center), s.Justify(s.Start),
		s.Background(s.Transparent), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Hex("#eef5f9"))), s.Disabled(s.Opacity(.5)))
	ftQuickStyle = s.Of(s.Height(24), s.Padding(0, 8), s.Radius(7), s.FontSize(11.5), s.TextColor(loginMuted),
		s.Background(s.Hex("#f1f5fa")), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Hex("#e4eef7")), s.TextColor(loginTeal)))
	ftPathStyle = s.Of(s.Grow(1), s.MinWidth(0), s.Height(32), s.Padding(0, 2), s.Radius(8), s.Background(s.Hex("#f4f7fb")),
		s.Align(s.Center), s.Gap(2), s.BorderWidth(1), s.BorderColor(s.Hex("#e7edf5")))
	ftPathCrumbStyle = s.Of(s.Height(24), s.Padding(0, 5), s.Radius(6), s.Gap(4), s.Align(s.Center), s.Justify(s.Center),
		s.Background(s.Transparent), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Hex("#e4eef7"))), s.Disabled(s.Opacity(.5)))
	ftPathMenuBtnStyle = s.Of(s.Width(26), s.Height(24), s.Padding(0), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
		s.Background(s.Transparent), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Hex("#e4eef7"))))
	ftPathOptionStyle = s.Of(s.Width(s.Fill), s.Height(44), s.Padding(0, 8), s.Radius(8), s.Gap(8), s.Align(s.Center),
		s.Justify(s.Start), s.Background(s.Transparent), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Hex("#eef5f9"))), s.Disabled(s.Opacity(.5)))
	ftPathSectionStyle = s.Of(s.Width(s.Fill), s.Padding(6, 8, 3, 8), s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(s.Hex("#8a98ab")))
)

func ftButton(label string, style s.Attr, click func()) ui.Element {
	return ui.ButtonBase().Label(label).Style(style).OnClick(click).Children(func() {
		ui.Text(label)
	})
}

func ftPlatformName(p string) string {
	switch p {
	case "windows":
		return "Windows"
	case "linux":
		return "Linux"
	default:
		return p
	}
}

func (v *fileViewer) view() {
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Position(s.Relative), s.Background(s.Hex("#f4f7fb"))).Children(func() {
		ui.Show(func() bool { return !v.connected.Get() }, v.loginPanel)
		ui.Show(v.connected.Get, func() { v.connectedContent() })
		ui.Show(func() bool { return v.connected.Get() && v.conflict.Get() != nil }, v.conflictOverlay)
	})
}

func (v *fileViewer) loginPanel() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(20)).
		Draw(loginBackdrop).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(14)).Children(func() {
			ui.Image(viewerBrandIcon()).Fit(ui.Contain).Style(s.Of(s.Width(38), s.Height(38), s.NoShrink(true)))
			ui.Text("hppdesk").Style(s.FontWeight(s.Bold), s.FontSize(22), s.TextColor(loginInk))
			ui.Box().Style(s.Width(1), s.Height(22), s.MarginLeft(6), s.Background(s.Hex("#acb7cd")))
			ui.Text("传输文件").Style(s.FontSize(18), s.TextColor(loginMuted))
		})
		ui.Column().Style(s.Width(504), s.MaxWidth(s.Percent(92)), s.Gap(12), s.Padding(24, 30, 28, 30),
			s.Background(loginWhite), s.Radius(18), s.BorderWidth(1), s.BorderColor(loginLine),
			s.Shadow(s.BoxShadow{Y: 9, Blur: 26, Color: s.RGBA(43, 69, 112, .10)})).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
				ui.Text("传输文件").Style(s.TextColor(loginInk), s.FontSize(26), s.FontWeight(s.Bold))
				ui.Text(v.status).Style(s.Width(s.Fill), s.FontSize(14), s.TextColor(func() s.Color {
					if v.retry.Get() && v.status.Get() != "请输入访问权限密码，开始传输文件" {
						return s.Hex("#ba3a43")
					}
					return loginMuted
				}))
			})
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.MarginTop(2), s.Background(loginLine))
			ui.Row().Style(s.Width(s.Fill), s.Height(30), s.Gap(10), s.Align(s.Center), s.Padding(0, 4)).Children(func() {
				ui.Icon(loginNetwork).Style(s.FontSize(19), s.TextColor(loginMuted))
				ui.Text(v.cmd.Target.Name).Style(s.Grow(1), s.MinWidth(0), s.MaxLines(1), s.FontSize(14), s.TextColor(loginInk), s.FontWeight(s.Medium))
				ui.Text(v.cmd.Target.IP).Style(s.FontSize(13), s.TextColor(loginMuted))
			})
			ui.Dynamic(func() {
				if v.retry.Get() {
					loginField(v.password, "访问密码（至少 6 个字符）", v.submitLogin)
					loginPrimary("验证并连接", v.submitLogin)
				} else {
					ui.Box().Style(s.Width(s.Fill), s.Height(107), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Spinner().Style(s.Width(26), s.Height(26), s.TextColor(loginTeal))
					})
				}
			})
			ui.ButtonBase().Label("关闭连接窗口").Style(s.Position(s.Absolute), s.Top(16), s.Right(16), s.Width(34), s.Height(34),
				s.Cursor(s.CursorPointer), s.Align(s.Center), s.Justify(s.Center), s.Radius(10), s.TextColor(loginMuted),
				s.Hover(s.Background(s.Hex("#fff0ef")), s.TextColor(s.Hex("#c63942")))).
				OnClick(func() { v.win.Close() }).Children(func() { ui.Icon(ftCloseGlyph).Style(s.FontSize(18)) })
		})
	})
}

func (v *fileViewer) connectedContent() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// 顶栏
		ui.Row().Style(s.Width(s.Fill), s.Height(56), s.Padding(0, 18), s.Gap(10), s.Align(s.Center),
			s.Background(loginWhite), s.BorderWidth(0, 0, 1, 0), s.BorderColor(loginLine)).Children(func() {
			ui.Box().Style(s.Width(32), s.Height(32), s.Radius(9), s.Background(s.Hex("#e3f6f1")), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(ftTransferGlyph).Style(s.FontSize(18), s.TextColor(loginTeal))
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				ui.Text("传输文件 · "+v.cmd.Target.Name).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(loginInk), s.MaxLines(1))
				ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
					ui.Text(v.cmd.Target.IP).Style(s.FontSize(11.5), s.TextColor(loginMuted))
					ui.Dynamic(func() {
						if p := v.platform.Get(); p != "" {
							ui.Text("· "+ftPlatformName(p)).Style(s.FontSize(11.5), s.TextColor(loginMuted))
						}
					})
					ui.Dynamic(func() {
						if route := v.route.Get(); route != "" {
							ui.Text("· "+route).Style(s.FontSize(11.5), s.TextColor(loginMuted))
						}
					})
				})
			})
			ftButton("关闭", ftActionStyle, func() { v.win.Close() })
		})

		// 双栏
		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(14, 16), s.Gap(12)).Children(func() {
			v.localPane()
			v.remotePane()
		})

		// 传输任务
		ui.Show(func() bool { return len(v.tasks.Get()) > 0 }, func() {
			ui.Box().Style(s.Width(s.Fill), s.Padding(0, 16, 0, 16)).Children(func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(124)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
						ui.Dynamic(func() {
							tasks := v.tasks.Get()
							start := 0
							if len(tasks) > 4 {
								start = len(tasks) - 4
							}
							for _, t := range tasks[start:] {
								v.taskRow(t)
							}
						})
					})
				})
			})
		})

		// 底部汇总与操作
		ui.Row().Style(s.Width(s.Fill), s.Height(66), s.Padding(0, 18), s.Gap(10), s.Align(s.Center),
			s.Background(loginWhite), s.BorderWidth(1, 0, 0, 0), s.BorderColor(loginLine)).Children(func() {
			ui.Icon(ftUploadGlyph).Style(s.FontSize(18), s.TextColor(loginTeal), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Text(func() string { return "本机：" + v.summary.Get() }).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12.5), s.TextColor(loginInk), s.MaxLines(1))
					ui.Text(func() string { return "远程：" + v.remoteSummary.Get() }).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12.5), s.TextColor(loginInk), s.MaxLines(1))
				})
				ui.Dynamic(func() {
					if toast := v.toast.Get(); toast != "" {
						ui.Text(toast).Style(s.FontSize(11.5), s.TextColor(loginTeal), s.MaxLines(1))
					} else {
						ui.Text("左侧勾选本机文件可上传到右侧，右侧勾选远程文件可下载到左侧").Style(s.FontSize(11.5), s.TextColor(loginMuted), s.MaxLines(1))
					}
				})
			})
			ui.Show(func() bool { return len(v.selected.Get()) > 0 && !v.transferring.Get() }, func() {
				ftButton("清空本机选择", ftActionStyle, v.clearSelection)
			})
			ui.Show(func() bool { return len(v.remoteSelected.Get()) > 0 && !v.transferring.Get() }, func() {
				ftButton("清空远程选择", ftActionStyle, v.clearRemoteSelection)
			})
			ui.Show(v.transferring.Get, func() {
				ftButton("取消传输", s.Of(ftPrimaryStyle, s.Background(s.Hex("#d94c57")), s.Hover(s.Background(s.Hex("#c43f4a")))), v.requestCancel)
			})
			ui.Show(func() bool { return !v.transferring.Get() }, func() {
				ui.ButtonBase().Label("传输到右侧目录").Style(ftPrimaryStyle).Disabled(func() bool {
					return v.remotePath.Get() == "" || len(v.selected.Get()) == 0
				}).OnClick(v.startUpload).Children(func() { ui.Text("传输到右侧目录") })
				ui.ButtonBase().Label("下载到左侧目录").Style(ftPrimaryStyle).Disabled(func() bool {
					return v.localPath.Get() == "" || len(v.remoteSelected.Get()) == 0
				}).OnClick(v.startDownload).Children(func() { ui.Text("下载到左侧目录") })
			})
		})
	})
}

func (v *fileViewer) localPane() {
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill), s.Background(loginWhite), s.Radius(14),
		s.BorderWidth(1), s.BorderColor(loginLine), s.Overflow(s.Clip)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(12, 14, 12, 8), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(28), s.Height(28), s.Radius(8), s.Background(s.Hex("#e3f6f1")), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(ftComputerGlyph).Style(s.FontSize(15), s.TextColor(loginTeal))
			})
			ui.Text("本机").Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(loginInk))
			ui.Spacer()
			ui.Text("勾选可上传，当前目录为下载目标").Style(s.FontSize(11.5), s.TextColor(loginMuted))
		})
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, 12, 0, 8), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.ButtonBase().Label("上级目录").Style(ftSmallStyle).Disabled(func() bool {
				return v.localParent.Get() == "" || v.transferring.Get()
			}).OnClick(func() {
				if !v.transferring.Peek() {
					v.loadLocal(v.localParent.Get())
				}
			}).Children(func() {
				ui.Icon(ftUpGlyph).Style(s.FontSize(14))
				ui.Text("上级")
			})
			v.pathBar(ftPathBarConfig{
				path: v.localPath, locations: v.localLocations, recent: v.localRecent, open: v.localPathOpen,
				menuLabel: "选择本机目录",
				goTo: func(path string) {
					if !v.transferring.Peek() {
						v.loadLocal(path)
					}
				},
			})
			ui.ButtonBase().Label("刷新本机目录").Style(ftSmallStyle).Disabled(func() bool { return v.transferring.Get() }).OnClick(func() {
				if !v.transferring.Peek() {
					v.loadLocal(v.localPath.Get())
				}
			}).Children(func() {
				ui.Icon(ftRefreshGlyph).Style(s.FontSize(13))
			})
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Hex("#eef2f7")))
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(4, 8)).Children(func() {
			ui.Dynamic(func() {
				entries := v.localEntries.Get()
				if len(entries) == 0 {
					ui.Box().Style(s.Width(s.Fill), s.Padding(20, 0)).Children(func() {
						ui.Text("此文件夹为空").Style(s.FontSize(12.5), s.TextColor(loginMuted))
					})
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
					for _, e := range entries {
						v.localRow(e)
					}
				})
			})
		})
	})
}

func (v *fileViewer) localRow(e ftEntry) {
	ui.Row().Style(s.Width(s.Fill), s.Height(34), s.Padding(0, 6), s.Gap(6), s.Align(s.Center),
		s.Radius(7), s.Hover(s.Background(s.Hex("#f4f8fb")))).Children(func() {
		ui.ButtonBase().Label("选择 "+e.Name).Style(s.Width(24), s.Height(24), s.Padding(0), s.Radius(6),
			s.Align(s.Center), s.Justify(s.Center), s.Background(s.Transparent), s.Cursor(s.CursorPointer)).
			Disabled(func() bool { return v.transferring.Get() }).OnClick(func() { v.toggleSelect(e.Path) }).Children(func() {
			ui.Dynamic(func() {
				if v.isSelected(e.Path) {
					ui.Box().Style(s.Width(17), s.Height(17), s.Radius(5), s.Background(loginTeal), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Icon(ftCheckGlyph).Style(s.FontSize(12), s.TextColor(loginWhite))
					})
				} else {
					ui.Box().Style(s.Width(17), s.Height(17), s.Radius(5), s.BorderWidth(1), s.BorderColor(s.Hex("#b9c5d6")), s.Background(loginWhite))
				}
			})
		})
		action := func() {
			if v.transferring.Peek() {
				return
			}
			if e.Dir {
				v.loadLocal(e.Path)
			} else {
				v.toggleSelect(e.Path)
			}
		}
		label := e.Name
		if e.Dir {
			label = "打开文件夹 " + e.Name
		}
		ui.ButtonBase().Label(label).Style(ftRowNameStyle).Disabled(func() bool { return v.transferring.Get() }).OnClick(action).Children(func() {
			icon := ftFileGlyph
			color := s.Hex("#7b8ca4")
			if e.Dir {
				icon = ftFolderGlyph
				color = s.Hex("#e0a83a")
			}
			ui.Icon(icon).Style(s.FontSize(16), s.TextColor(color), s.NoShrink(true))
			ui.Text(e.Name).Style(s.FontSize(12.5), s.TextColor(loginInk), s.MaxLines(1))
		})
		ui.Text(func() string {
			if e.Link {
				return "链接"
			}
			if e.Dir {
				return "文件夹"
			}
			return formatSize(e.Size)
		}()).Style(s.Width(76), s.FontSize(11.5), s.TextColor(loginMuted), s.MaxLines(1), s.AlignSelf(s.Center))
		ui.Text(func() string {
			if e.ModTime <= 0 {
				return ""
			}
			return time.Unix(e.ModTime, 0).Format("01-02 15:04")
		}()).Style(s.Width(88), s.FontSize(11), s.TextColor(s.Hex("#94a2b4")), s.MaxLines(1), s.AlignSelf(s.Center))
	})
}

func (v *fileViewer) remotePane() {
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill), s.Background(loginWhite), s.Radius(14),
		s.BorderWidth(1), s.BorderColor(loginLine), s.Overflow(s.Clip)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(12, 14, 12, 8), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(28), s.Height(28), s.Radius(8), s.Background(s.Hex("#eaf1ff")), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Icon(loginNetwork).Style(s.FontSize(15), s.TextColor(s.Hex("#3d7ae5")))
			})
			ui.Text("远程电脑").Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(loginInk))
			ui.Spacer()
			ui.Dynamic(func() {
				if v.remoteLoading.Get() {
					ui.Row().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
						ui.Spinner().Style(s.Width(13), s.Height(13), s.TextColor(loginTeal))
						ui.Text("读取中…").Style(s.FontSize(11.5), s.TextColor(loginMuted))
					})
				} else {
					ui.Text("当前目录为上传目标，勾选可下载").Style(s.FontSize(11.5), s.TextColor(loginMuted))
				}
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, 12, 0, 8), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.ButtonBase().Label("远程上级目录").Style(ftSmallStyle).Disabled(func() bool {
				return v.remoteParent.Get() == "" || v.transferring.Get()
			}).OnClick(func() {
				if !v.transferring.Peek() {
					v.loadRemote(v.remoteParent.Get())
				}
			}).Children(func() {
				ui.Icon(ftUpGlyph).Style(s.FontSize(14))
				ui.Text("上级")
			})
			v.pathBar(ftPathBarConfig{
				path: v.remotePath, locations: v.remoteLocations, recent: v.remoteRecent, open: v.remotePathOpen,
				menuLabel: "选择远程目录",
				goTo: func(path string) {
					if !v.transferring.Peek() {
						v.loadRemote(path)
					}
				},
			})
			ui.ButtonBase().Label("刷新远程目录").Style(ftSmallStyle).Disabled(func() bool { return v.transferring.Get() }).OnClick(func() {
				if !v.transferring.Peek() {
					v.loadRemote(v.remotePath.Get())
				}
			}).Children(func() {
				ui.Icon(ftRefreshGlyph).Style(s.FontSize(13))
			})
			ui.ButtonBase().Label("新建远程文件夹").Style(ftSmallStyle).Disabled(func() bool { return v.transferring.Get() }).OnClick(func() {
				if v.transferring.Peek() {
					return
				}
				v.newDirOpen.Set(!v.newDirOpen.Peek())
				v.newDirName.Set("")
			}).Children(func() {
				ui.Icon(ftPlusGlyph).Style(s.FontSize(13))
				ui.Text("新建")
			})
		})
		ui.Show(v.newDirOpen.Get, func() {
			ui.Row().Style(s.Width(s.Fill), s.Padding(0, 12, 0, 8), s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					field := ui.TextInput(v.newDirName)
					field.Placeholder("输入新文件夹名称")
					field.OnSubmit(v.createRemoteDir)
					field.Style(s.Width(s.Fill), s.Height(30), s.Padding(0, 8), s.Radius(7), s.FontSize(12.5),
						s.Background(s.Hex("#f4f7fb")), s.BorderWidth(1), s.BorderColor(s.Hex("#d6ddea")))
					field.AutoFocus()
				})
				ftButton("创建", s.Of(ftSmallStyle, s.Background(loginTeal), s.TextColor(loginWhite)), v.createRemoteDir)
				ftButton("取消", ftSmallStyle, func() { v.newDirOpen.Set(false); v.newDirName.Set("") })
			})
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(s.Hex("#eef2f7")))
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(4, 8)).Children(func() {
			ui.Dynamic(func() {
				if v.remotePath.Get() == "" {
					return
				}
				entries := v.remoteEntries.Get()
				if len(entries) == 0 {
					ui.Box().Style(s.Width(s.Fill), s.Padding(20, 0)).Children(func() {
						ui.Text("此文件夹为空").Style(s.FontSize(12.5), s.TextColor(loginMuted))
					})
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
					for _, e := range entries {
						v.remoteRow(e)
					}
				})
			})
		})
	})
}

func (v *fileViewer) remoteRow(e ftEntry) {
	ui.Row().Style(s.Width(s.Fill), s.Height(34), s.Padding(0, 6), s.Gap(6), s.Align(s.Center),
		s.Radius(7), s.Hover(s.Background(s.Hex("#f4f8fb")))).Children(func() {
		ui.ButtonBase().Label("选择远程 "+e.Name).Style(s.Width(24), s.Height(24), s.Padding(0), s.Radius(6),
			s.Align(s.Center), s.Justify(s.Center), s.Background(s.Transparent), s.Cursor(s.CursorPointer)).
			Disabled(func() bool { return e.Link || v.transferring.Get() }).OnClick(func() { v.toggleRemoteSelect(e.Path) }).Children(func() {
			ui.Dynamic(func() {
				if v.isRemoteSelected(e.Path) {
					ui.Box().Style(s.Width(17), s.Height(17), s.Radius(5), s.Background(loginTeal), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Icon(ftCheckGlyph).Style(s.FontSize(12), s.TextColor(loginWhite))
					})
				} else {
					ui.Box().Style(s.Width(17), s.Height(17), s.Radius(5), s.BorderWidth(1), s.BorderColor(s.Hex("#b9c5d6")), s.Background(loginWhite))
				}
			})
		})
		if e.Dir {
			ui.ButtonBase().Label("打开远程文件夹 " + e.Name).Style(ftRowNameStyle).Disabled(func() bool { return v.transferring.Get() }).OnClick(func() {
				if !v.transferring.Peek() {
					v.loadRemote(e.Path)
				}
			}).Children(func() {
				ui.Icon(ftFolderGlyph).Style(s.FontSize(16), s.TextColor(s.Hex("#e0a83a")), s.NoShrink(true))
				ui.Text(e.Name).Style(s.FontSize(12.5), s.TextColor(loginInk), s.MaxLines(1))
			})
		} else {
			ui.ButtonBase().Label("下载远程文件 " + e.Name).Style(ftRowNameStyle).
				Disabled(func() bool { return e.Link || v.transferring.Get() }).OnClick(func() { v.toggleRemoteSelect(e.Path) }).Children(func() {
				ui.Icon(ftFileGlyph).Style(s.FontSize(16), s.TextColor(s.Hex("#7b8ca4")), s.NoShrink(true))
				ui.Text(e.Name).Style(s.FontSize(12.5), s.TextColor(loginInk), s.MaxLines(1))
			})
		}
		ui.Text(func() string {
			if e.Link {
				return "链接"
			}
			if e.Dir {
				return "文件夹"
			}
			return formatSize(e.Size)
		}()).Style(s.Width(76), s.FontSize(11.5), s.TextColor(loginMuted), s.MaxLines(1), s.AlignSelf(s.Center))
		ui.Text(func() string {
			if e.ModTime <= 0 {
				return ""
			}
			return time.Unix(e.ModTime, 0).Format("01-02 15:04")
		}()).Style(s.Width(88), s.FontSize(11), s.TextColor(s.Hex("#94a2b4")), s.MaxLines(1), s.AlignSelf(s.Center))
	})
}

func (v *fileViewer) taskRow(t ftTask) {
	pct := float32(0)
	if t.Total > 0 {
		pct = float32(t.Done) * 100 / float32(t.Total)
		if pct > 100 {
			pct = 100
		}
		if pct < 0 {
			pct = 0
		}
	}
	progressColor := loginTeal
	if t.Status == "部分失败" || t.Status == "失败" {
		progressColor = s.Hex("#d94c57")
	} else if t.Status == "已取消" {
		progressColor = s.Hex("#9aa8ba")
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(t.Name+" · "+t.Status).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(loginInk), s.Grow(1), s.MinWidth(0), s.MaxLines(1))
			ui.Text(fmt.Sprintf("%d%%", int(pct))).Style(s.FontSize(11.5), s.TextColor(loginMuted))
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(5), s.Radius(3), s.Background(s.Hex("#e8eef5"))).Children(func() {
			ui.Box().Style(s.Height(5), s.Radius(3), s.Background(progressColor), s.Width(s.Percent(pct)))
		})
		if t.Detail != "" || t.Total > 0 || t.Done > 0 {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(t.Detail).Style(s.Grow(1), s.MinWidth(0), s.FontSize(11.5), s.TextColor(loginMuted), s.MaxLines(2))
				ui.Text(func() string {
					if t.Total <= 0 && t.Done <= 0 {
						return ""
					}
					text := formatSize(t.Done)
					if t.Total > 0 {
						text += " / " + formatSize(t.Total)
					}
					if t.Speed > 0 && t.Status == "上传中" {
						text += " · " + formatSize(t.Speed) + "/s"
					}
					return text
				}()).Style(s.FontSize(11.5), s.TextColor(loginMuted), s.NoShrink(true))
			})
		}
	})
}

func (v *fileViewer) conflictOverlay() {
	ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill),
		s.Background(s.RGBA(18, 34, 54, .28)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Dynamic(func() {
			c := v.conflict.Get()
			if c == nil {
				return
			}
			prefix := "远程"
			if c.AtLocal {
				prefix = "本机"
			}
			title := prefix + "存在同名文件"
			if c.ExistingDir {
				title = prefix + "存在同名文件夹"
			}
			if c.Kind == "folder" && !c.ExistingDir {
				title = prefix + "存在同名文件"
			}
			ui.Column().Style(s.Width(430), s.Padding(22), s.Gap(12), s.Radius(16), s.Background(loginWhite),
				s.BorderWidth(1), s.BorderColor(loginLine), s.Shadow(s.BoxShadow{Y: 12, Blur: 34, Color: s.RGBA(20, 42, 72, .20)})).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(9)).Children(func() {
					ui.Icon(ftFolderGlyph).Style(s.FontSize(19), s.TextColor(s.Hex("#e0a83a")))
					ui.Text(title).Style(s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(loginInk))
				})
				ui.Text(c.Name).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(loginInk), s.MaxLines(2))
				ui.Text(c.Detail).Style(s.FontSize(12.5), s.TextColor(loginMuted), s.LineHeight(1.4))
				if c.Kind == "folder" {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.PaddingTop(4)).Children(func() {
						if c.ExistingDir {
							ftButton("合并目录", s.Of(ftActionStyle, s.Background(loginTeal), s.TextColor(loginWhite)), func() { v.answerConflict(c, "merge") })
						}
						ftButton("重命名", ftActionStyle, func() { v.answerConflict(c, "rename") })
						ftButton("跳过", ftActionStyle, func() { v.answerConflict(c, "skip") })
					})
				} else {
					if c.Remember != nil {
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Checkbox(c.Remember, "")
							ui.Text("对其余文件使用相同处理方式").Style(s.FontSize(12.5), s.TextColor(loginMuted))
						})
					}
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.PaddingTop(4)).Children(func() {
						if !c.ExistingDir {
							ftButton("覆盖", s.Of(ftActionStyle, s.Background(s.Hex("#fcecee")), s.TextColor(s.Hex("#c63942"))), func() { v.answerConflict(c, "overwrite") })
						}
						ftButton("跳过", ftActionStyle, func() { v.answerConflict(c, "skip") })
						ftButton("自动重命名", s.Of(ftActionStyle, s.Background(loginTeal), s.TextColor(loginWhite)), func() { v.answerConflict(c, "rename") })
					})
				}
			})
		})
	})
}
