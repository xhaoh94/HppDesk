// SPDX-License-Identifier: AGPL-3.0-only

package filetransfer

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// FileSpec is one regular file selected for upload.
type FileSpec struct {
	Local   string
	Rel     string
	Root    string
	Size    int64
	ModTime int64
}

// DirSpec is one directory selected for upload, including empty directories.
type DirSpec struct {
	Rel  string
	Root string
}

// Plan is the result of recursively scanning the controller's selection.
type Plan struct {
	Files        []FileSpec
	Dirs         []DirSpec
	SkippedLinks int
	Errors       []string
}

// ScanSelection expands selected local files and folders recursively.
// Symbolic links, junctions and non-regular files are skipped.
func ScanSelection(paths []string) (Plan, error) {
	var plan Plan
	if len(paths) == 0 {
		return plan, errors.New("请先选择要传输的文件或文件夹")
	}
	seenFiles := map[string]bool{}
	seenDirs := map[string]bool{}
	addDir := func(rel, root string) {
		if rel == "" || seenDirs[rel] {
			return
		}
		seenDirs[rel] = true
		plan.Dirs = append(plan.Dirs, DirSpec{Rel: rel, Root: root})
	}
	addFile := func(path, rel, root string, size, modTime int64) {
		key := filepath.Clean(path) + "\x00" + rel
		if seenFiles[key] {
			return
		}
		seenFiles[key] = true
		plan.Files = append(plan.Files, FileSpec{Local: path, Rel: rel, Root: root, Size: size, ModTime: modTime})
	}
	for _, raw := range paths {
		path := filepath.Clean(strings.TrimSpace(raw))
		if path == "" || path == "." || !filepath.IsAbs(path) {
			plan.Errors = append(plan.Errors, raw+": 路径无效")
			continue
		}
		info, err := os.Lstat(path)
		if err != nil {
			plan.Errors = append(plan.Errors, path+": "+friendlyPathError(err).Error())
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 {
			plan.SkippedLinks++
			continue
		}
		if info.Mode().IsRegular() {
			name := filepath.Base(path)
			if !ValidComponent(name) {
				plan.Errors = append(plan.Errors, path+": 文件名包含不支持的字符")
				continue
			}
			addFile(path, name, path, info.Size(), info.ModTime().Unix())
			continue
		}
		if !info.IsDir() {
			plan.SkippedLinks++
			continue
		}
		rootName := filepath.Base(path)
		if !ValidComponent(rootName) {
			plan.Errors = append(plan.Errors, path+": 文件夹名称包含不支持的字符")
			continue
		}
		addDir(rootName, path)
		root := path
		err = filepath.WalkDir(path, func(current string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				plan.Errors = append(plan.Errors, current+": "+friendlyPathError(walkErr).Error())
				if d != nil && d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if current == root {
				return nil
			}
			relWithin, err := filepath.Rel(root, current)
			if err != nil || relWithin == "." || relWithin == ".." || strings.HasPrefix(relWithin, ".."+string(filepath.Separator)) {
				return nil
			}
			rel := rootName + "/" + filepath.ToSlash(relWithin)
			if _, err := ValidateRel(rel); err != nil {
				plan.Errors = append(plan.Errors, current+": "+err.Error())
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				plan.SkippedLinks++
				return nil
			}
			if d.IsDir() {
				addDir(rel, root)
				return nil
			}
			info, err := d.Info()
			if err != nil {
				plan.Errors = append(plan.Errors, current+": "+friendlyPathError(err).Error())
				return nil
			}
			if !info.Mode().IsRegular() {
				plan.SkippedLinks++
				return nil
			}
			addFile(current, rel, root, info.Size(), info.ModTime().Unix())
			return nil
		})
		if err != nil {
			plan.Errors = append(plan.Errors, path+": "+err.Error())
		}
	}
	if len(plan.Files) == 0 && len(plan.Dirs) == 0 && len(plan.Errors) == 0 {
		return plan, errors.New("没有可传输的普通文件或文件夹")
	}
	return plan, nil
}

var errScanTooLarge = errors.New("文件夹内项目过多，无法一次传输")

// ScanRemote builds a recursive manifest for one selected remote path. The
// returned Rel values are relative to Manifest.Dir and start with Manifest.Base.
// Symbolic links and special files are skipped; unreadable entries are recorded
// in Errors without aborting the rest of the folder.
func ScanRemote(path string) (Manifest, error) {
	path = filepath.Clean(strings.TrimSpace(path))
	if path == "" || path == "." || !filepath.IsAbs(path) {
		return Manifest{}, errors.New("远程路径无效")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return Manifest{}, friendlyPathError(err)
	}
	if info.Mode()&os.ModeSymlink != 0 || (!info.Mode().IsRegular() && !info.IsDir()) {
		return Manifest{}, errors.New("不支持下载符号链接或特殊文件")
	}
	base := filepath.Base(path)
	if !ValidComponent(base) {
		return Manifest{}, errors.New("文件名包含不支持的字符")
	}
	m := Manifest{Dir: filepath.Dir(path), Base: base}
	if info.Mode().IsRegular() {
		m.Files = []ManifestFile{{Rel: base, Size: info.Size(), ModTime: info.ModTime().Unix()}}
		return m, nil
	}
	m.IsDir = true
	m.Dirs = []string{base}
	entryCount := 0
	relBytes := len(base)
	addError := func(text string) {
		if len(m.Errors) < maxScanErrorItems {
			m.Errors = append(m.Errors, text)
		}
	}
	root := path
	err = filepath.WalkDir(root, func(current string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			text := current + ": " + friendlyPathError(walkErr).Error()
			if d != nil && d.IsDir() {
				addError(text)
				return filepath.SkipDir
			}
			addError(text)
			return nil
		}
		if current == root {
			return nil
		}
		relWithin, relErr := filepath.Rel(root, current)
		if relErr != nil || relWithin == "." || relWithin == ".." || strings.HasPrefix(relWithin, ".."+string(filepath.Separator)) {
			return nil
		}
		rel := base + "/" + filepath.ToSlash(relWithin)
		if _, err := ValidateRel(rel); err != nil {
			addError(current + ": " + err.Error())
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		entryCount++
		relBytes += len(rel)
		if entryCount > maxScanEntries || relBytes > maxScanRelBytes {
			return errScanTooLarge
		}
		if d.Type()&os.ModeSymlink != 0 {
			m.SkippedLinks++
			return nil
		}
		if d.IsDir() {
			m.Dirs = append(m.Dirs, rel)
			return nil
		}
		fileInfo, err := d.Info()
		if err != nil {
			addError(current + ": " + friendlyPathError(err).Error())
			return nil
		}
		if !fileInfo.Mode().IsRegular() {
			m.SkippedLinks++
			return nil
		}
		m.Files = append(m.Files, ManifestFile{Rel: rel, Size: fileInfo.Size(), ModTime: fileInfo.ModTime().Unix()})
		return nil
	})
	if err != nil {
		if errors.Is(err, errScanTooLarge) {
			return Manifest{}, errScanTooLarge
		}
		return Manifest{}, err
	}
	return m, nil
}

// RemapRel replaces the leading selected-root name with newRoot when a remote
// folder name conflict is resolved by renaming the folder.
func RemapRel(rel, oldRoot, newRoot string) string {
	if newRoot == "" || oldRoot == "" || oldRoot == newRoot {
		return rel
	}
	if rel == oldRoot {
		return newRoot
	}
	if strings.HasPrefix(rel, oldRoot+"/") {
		return newRoot + rel[len(oldRoot):]
	}
	return rel
}
