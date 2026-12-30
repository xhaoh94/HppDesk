//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"reflect"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type ftCrumb struct {
	Name string
	Path string
	Omit bool
}

type ftPathBarConfig struct {
	path      *ui.Signal[string]
	locations *ui.Signal[[]ftLocation]
	recent    *ui.Signal[[]ftLocation]
	open      *ui.Signal[bool]
	menuLabel string
	goTo      func(string)
}

func ftPathCrumbs(path string) []ftCrumb {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	if strings.HasPrefix(path, "/") {
		if path == "/" {
			return []ftCrumb{{Name: "/", Path: "/"}}
		}
		parts := strings.Split(strings.Trim(path, "/"), "/")
		out := []ftCrumb{{Name: "/", Path: "/"}}
		cur := ""
		for _, part := range parts {
			if part == "" || part == "." {
				continue
			}
			cur += "/" + part
			out = append(out, ftCrumb{Name: part, Path: cur})
		}
		return out
	}
	if strings.HasPrefix(path, `\\`) || strings.HasPrefix(path, "//") {
		normalized := strings.ReplaceAll(path, "/", `\`)
		trimmed := strings.TrimPrefix(normalized, `\\`)
		parts := strings.Split(strings.TrimRight(trimmed, `\`), `\`)
		if len(parts) >= 2 && parts[0] != "" && parts[1] != "" {
			root := `\\` + parts[0] + `\` + parts[1]
			out := []ftCrumb{{Name: root, Path: root}}
			cur := root
			for _, part := range parts[2:] {
				if part == "" {
					continue
				}
				cur += `\` + part
				out = append(out, ftCrumb{Name: part, Path: cur})
			}
			return out
		}
	}
	if len(path) >= 2 && path[1] == ':' {
		root := path[:2] + `\`
		out := []ftCrumb{{Name: root, Path: root}}
		rest := strings.TrimLeft(path[2:], `\/`)
		parts := strings.FieldsFunc(rest, func(r rune) bool { return r == '\\' || r == '/' })
		cur := root
		for _, part := range parts {
			if part == "" {
				continue
			}
			cur = strings.TrimRight(cur, `\/`) + `\` + part
			out = append(out, ftCrumb{Name: part, Path: cur})
		}
		return out
	}
	return []ftCrumb{{Name: path, Path: path}}
}

func ftVisibleCrumbs(path string) []ftCrumb {
	crumbs := ftPathCrumbs(path)
	if len(crumbs) <= 3 && len(path) <= 50 {
		return crumbs
	}
	if len(crumbs) <= 2 {
		return crumbs
	}
	return []ftCrumb{
		crumbs[0],
		{Name: "…", Omit: true},
		crumbs[len(crumbs)-2],
		crumbs[len(crumbs)-1],
	}
}

func ftPathName(path string) string {
	crumbs := ftPathCrumbs(path)
	if len(crumbs) == 0 {
		return path
	}
	name := crumbs[len(crumbs)-1].Name
	if strings.HasSuffix(name, `\`) {
		name = strings.TrimRight(name, `\`)
	}
	if name == "" {
		return path
	}
	return name
}

func ftAncestors(path string) []ftLocation {
	crumbs := ftPathCrumbs(path)
	if len(crumbs) < 2 {
		return nil
	}
	out := make([]ftLocation, 0, len(crumbs)-1)
	for i := len(crumbs) - 2; i >= 0; i-- {
		name := crumbs[i].Name
		if strings.HasSuffix(name, `\`) {
			name = strings.TrimRight(name, `\`)
		}
		if name == "" {
			name = crumbs[i].Path
		}
		out = append(out, ftLocation{Name: name, Path: crumbs[i].Path})
	}
	return out
}

func (v *fileViewer) recordRecentDir(sig *ui.Signal[[]ftLocation], path string) {
	if sig == nil || path == "" {
		return
	}
	old := sig.Peek()
	next := make([]ftLocation, 0, 8)
	next = append(next, ftLocation{Name: ftPathName(path), Path: path})
	for _, item := range old {
		if len(next) >= 8 {
			break
		}
		if item.Path == path {
			continue
		}
		next = append(next, item)
	}
	if !reflect.DeepEqual(old, next) {
		sig.Set(next)
	}
}

func (v *fileViewer) pathBar(cfg ftPathBarConfig) {
	ui.Row().Style(ftPathStyle).Children(func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(1), s.Align(s.Center), s.Overflow(s.Clip),
			s.Padding(0, 2, 0, 6)).Children(func() {
			ui.Dynamic(func() {
				crumbs := ftVisibleCrumbs(cfg.path.Get())
				if len(crumbs) == 0 {
					ui.Text("未选择目录").Style(s.FontSize(12), s.TextColor(loginMuted), s.MaxLines(1))
					return
				}
				for i, crumb := range crumbs {
					if i > 0 {
						ui.Text("›").Style(s.FontSize(12), s.TextColor(s.Hex("#9aa8ba")), s.NoShrink(true))
					}
					if crumb.Omit {
						ui.ButtonBase().Label("展开完整路径").Style(ftPathCrumbStyle).OnClick(func() {
							cfg.open.Set(true)
						}).Children(func() {
							ui.Text("…").Style(s.FontSize(12.5), s.TextColor(loginMuted))
						})
						continue
					}
					target := crumb.Path
					ui.ButtonBase().Label("路径 " + target).Style(ftPathCrumbStyle).
						Disabled(func() bool { return v.transferring.Get() }).OnClick(func() {
						if v.transferring.Peek() || target == cfg.path.Peek() {
							return
						}
						cfg.goTo(target)
					}).Children(func() {
						ui.Text(crumb.Name).Style(s.FontSize(12), s.TextColor(loginInk), s.MaxLines(1), s.MaxWidth(150))
					})
				}
			})
		})
		trigger := ui.ButtonBase().Label(cfg.menuLabel).Style(ftPathMenuBtnStyle).OnClick(func() {
			cfg.open.Set(!cfg.open.Peek())
		})
		trigger.Children(func() {
			ui.Icon(ftChevronDownGlyph).Style(s.FontSize(14), s.TextColor(loginMuted))
		})
		ui.Popover(trigger, cfg.open, func(panel ui.Element) {
			panel.Style(s.Width(440), s.MaxWidth(s.Percent(92)), s.Padding(6), s.Gap(2), s.Radius(12),
				s.Background(loginWhite), s.BorderWidth(1), s.BorderColor(loginLine),
				s.Shadow(s.BoxShadow{Y: 10, Blur: 28, Color: s.RGBA(20, 42, 72, .16)}))
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(420)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
					ui.Dynamic(func() {
						cfg.menu(v, panel)
					})
				})
			})
		})
	})
}

func (cfg ftPathBarConfig) menu(v *fileViewer, _ ui.Element) {
	current := cfg.path.Get()
	locations := cfg.locations.Get()
	recent := cfg.recent.Get()
	shownPaths := map[string]bool{}
	shown := false
	option := func(loc ftLocation) {
		target := loc.Path
		ui.ButtonBase().Label("选择目录 " + target).Style(ftPathOptionStyle).
			Disabled(func() bool { return v.transferring.Get() }).OnClick(func() {
			cfg.open.Set(false)
			if v.transferring.Peek() || target == cfg.path.Peek() {
				return
			}
			cfg.goTo(target)
		}).Children(func() {
			ui.Icon(ftFolderGlyph).Style(s.FontSize(15), s.TextColor(s.Hex("#e0a83a")), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(loc.Name).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(loginInk), s.MaxLines(1))
					if loc.Path == current {
						ui.Text("当前").Style(s.FontSize(10.5), s.FontWeight(s.Medium), s.TextColor(loginTeal),
							s.Background(s.Hex("#e3f6f1")), s.Padding(1, 5), s.Radius(5))
					}
				})
				ui.Text(loc.Path).Style(s.FontSize(11), s.TextColor(loginMuted), s.MaxLines(1))
			})
		})
	}
	if len(locations) > 0 {
		ui.Text("快速位置").Style(ftPathSectionStyle)
		for _, loc := range locations {
			if loc.Path == "" || shownPaths[loc.Path] {
				continue
			}
			shownPaths[loc.Path] = true
			option(loc)
			shown = true
		}
	}
	if ancestors := ftAncestors(current); len(ancestors) > 0 {
		if shown {
			ftPathMenuSeparator()
		}
		ui.Text("上级目录").Style(ftPathSectionStyle)
		for _, loc := range ancestors {
			if shownPaths[loc.Path] {
				continue
			}
			shownPaths[loc.Path] = true
			option(loc)
		}
		shown = true
	}
	recentShown := false
	var recentList []ftLocation
	for _, loc := range recent {
		if loc.Path == "" || loc.Path == current || shownPaths[loc.Path] {
			continue
		}
		shownPaths[loc.Path] = true
		recentList = append(recentList, loc)
	}
	if len(recentList) > 0 {
		if shown {
			ftPathMenuSeparator()
		}
		ui.Text("最近访问").Style(ftPathSectionStyle)
		for _, loc := range recentList {
			option(loc)
		}
		recentShown = true
	}
	if !shown && !recentShown {
		ui.Text("暂无可用目录").Style(s.FontSize(12), s.TextColor(loginMuted), s.Padding(8))
	}
}

func ftPathMenuSeparator() {
	ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Margin(4, 0), s.Background(s.Hex("#eef2f7")))
}
