// SPDX-License-Identifier: AGPL-3.0-only

package filetransfer

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// BrowseResult is one directory listing plus the browser's quick locations.
type BrowseResult struct {
	Path      string
	Parent    string
	Entries   []Entry
	Locations []Location
	Platform  string
	Truncated bool
}

// HomeDir returns the current user's home directory.
func HomeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", errors.New("无法确定用户主目录")
	}
	return filepath.Clean(home), nil
}

// Locations returns existing quick-access locations for the current platform.
func Locations() []Location { return LocationsWithHome("") }

// LocationsWithHome returns quick-access locations using home when provided.
func LocationsWithHome(home string) []Location {
	if strings.TrimSpace(home) == "" {
		var err error
		home, err = HomeDir()
		if err != nil {
			return nil
		}
	}
	home = filepath.Clean(home)
	var out []Location
	seen := map[string]bool{}
	add := func(name, path string) {
		if path == "" {
			return
		}
		path = filepath.Clean(path)
		if seen[path] {
			return
		}
		if st, err := os.Stat(path); err != nil || !st.IsDir() {
			return
		}
		seen[path] = true
		out = append(out, Location{Name: name, Path: path})
	}
	add("主目录", home)
	add("桌面", filepath.Join(home, "Desktop"))
	add("下载", filepath.Join(home, "Downloads"))
	add("文档", filepath.Join(home, "Documents"))
	if runtime.GOOS == "windows" {
		for c := byte('A'); c <= 'Z'; c++ {
			root := string(c) + `:\`
			if st, err := os.Stat(root); err == nil && st.IsDir() {
				add(string(c)+" 盘", root)
			}
		}
	} else {
		add("根目录", "/")
	}
	return out
}

// Browse lists a directory. An empty path starts at the user's home directory.
func Browse(path string) (BrowseResult, error) { return BrowseWithHome(path, "") }

// BrowseWithHome lists a directory, using home when path is empty.
func BrowseWithHome(path, home string) (BrowseResult, error) {
	res := BrowseResult{Platform: runtime.GOOS, Locations: LocationsWithHome(home)}
	if strings.TrimSpace(path) == "" {
		if strings.TrimSpace(home) == "" {
			var err error
			home, err = HomeDir()
			if err != nil {
				return res, err
			}
		}
		path = filepath.Clean(home)
	}
	if !filepath.IsAbs(path) {
		return res, errors.New("目录路径必须是绝对路径")
	}
	path = filepath.Clean(path)
	st, err := os.Stat(path)
	if err != nil {
		return res, friendlyPathError(err)
	}
	if !st.IsDir() {
		return res, errors.New("所选路径不是目录")
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return res, friendlyPathError(err)
	}
	res.Path = path
	if parent := filepath.Dir(path); parent != path {
		res.Parent = parent
	}
	if len(entries) > maxEntries {
		entries = entries[:maxEntries]
		res.Truncated = true
	}
	out := make([]Entry, 0, len(entries))
	for _, de := range entries {
		name := de.Name()
		if name == "" || !utf8.ValidString(name) {
			continue
		}
		info, err := de.Info()
		if err != nil {
			continue
		}
		link := de.Type()&os.ModeSymlink != 0
		dir := de.IsDir()
		entry := Entry{Name: name, Dir: dir, Link: link}
		if !dir {
			entry.Size = info.Size()
		}
		if mt := info.ModTime(); !mt.IsZero() {
			entry.ModTime = mt.Unix()
		}
		out = append(out, entry)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	res.Entries = out
	return res, nil
}

func friendlyPathError(err error) error {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return errors.New("目录不存在")
	case errors.Is(err, os.ErrPermission):
		return errors.New("没有权限访问该目录")
	default:
		return errors.New("无法访问目录：" + err.Error())
	}
}

// ValidComponent reports whether a single file or directory name is safe to
// use on both Windows and Linux.
func ValidComponent(name string) bool {
	if name == "" || name == "." || name == ".." || !utf8.ValidString(name) || len(name) > 240 {
		return false
	}
	if strings.TrimRight(name, " .") != name {
		return false
	}
	if strings.ContainsAny(name, "/\\<>:\"|?*\x00\r\n") {
		return false
	}
	return strings.IndexFunc(name, unicode.IsControl) < 0
}

// ValidateRel validates a slash-separated relative path below a base directory.
func ValidateRel(rel string) ([]string, error) {
	if rel == "" || len(rel) > maxRelPath || strings.ContainsRune(rel, 0) || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) {
		return nil, errors.New("文件相对路径无效")
	}
	parts := strings.Split(rel, "/")
	for _, part := range parts {
		if !ValidComponent(part) {
			return nil, errors.New("文件名包含不支持的字符或路径")
		}
	}
	return parts, nil
}

// JoinInside joins a validated relative path below base and verifies that the
// result cannot escape base through ".." components.
func JoinInside(base, rel string) (string, string, error) {
	base = filepath.Clean(base)
	if !filepath.IsAbs(base) {
		return "", "", errors.New("目标目录必须是绝对路径")
	}
	parts, err := ValidateRel(rel)
	if err != nil {
		return "", "", err
	}
	joined := filepath.Join(append([]string{base}, parts...)...)
	r, err := filepath.Rel(base, joined)
	if err != nil || r == "." || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
		return "", "", errors.New("目标路径超出所选目录")
	}
	return joined, strings.Join(parts, "/"), nil
}

// EnsureDir creates rel (slash separated) below base, creating missing
// directories and rejecting symlinks or files in the path.
func EnsureDir(base, rel string) error {
	base = filepath.Clean(base)
	st, err := os.Stat(base)
	if err != nil {
		return friendlyPathError(err)
	}
	if !st.IsDir() {
		return errors.New("目标路径不是目录")
	}
	// Empty rel means the base directory itself.
	if rel == "" || rel == "." {
		return nil
	}
	parts, err := ValidateRel(rel)
	if err != nil {
		return err
	}
	cur := base
	for _, part := range parts {
		cur = filepath.Join(cur, part)
		st, err := os.Lstat(cur)
		if err == nil {
			if st.Mode()&os.ModeSymlink != 0 {
				return errors.New("路径中包含符号链接")
			}
			if !st.IsDir() {
				return errors.New("目标位置存在同名文件")
			}
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			return friendlyPathError(err)
		}
		if err = os.Mkdir(cur, 0755); err != nil {
			return friendlyPathError(err)
		}
	}
	return nil
}

// EnsureParent creates the parent directories of rel below base without
// following symlinks.
func EnsureParent(base, rel string) error {
	parts, err := ValidateRel(rel)
	if err != nil {
		return err
	}
	if len(parts) <= 1 {
		return EnsureDir(base, "")
	}
	return EnsureDir(base, strings.Join(parts[:len(parts)-1], "/"))
}
