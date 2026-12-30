//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"hppet/internal/remote"
	"hppet/internal/remote/filetransfer"
)

type ftEntry struct {
	Name    string
	Path    string
	Dir     bool
	Link    bool
	Size    int64
	ModTime int64
}

type ftLocation struct {
	Name string
	Path string
}

type ftTask struct {
	Name       string
	Detail     string
	Status     string
	Done       int64
	Total      int64
	FilesDone  int
	FilesTotal int
	Skipped    int
	Failed     int
	Speed      int64
	Active     bool
}

type ftConflict struct {
	Kind        string // file or folder
	Name        string
	Detail      string
	ExistingDir bool
	AtLocal     bool // true when the conflict is at the local download destination
	Remember    *ui.Signal[bool]
	Choice      chan string
}

type fileViewer struct {
	cmd       remote.Command
	win       *mygo.Window
	ctx       context.Context
	route     *ui.Signal[string]
	password  *ui.Signal[string]
	status    *ui.Signal[string]
	retry     *ui.Signal[bool]
	connected *ui.Signal[bool]

	localPath      *ui.Signal[string]
	localParent    *ui.Signal[string]
	localLocations *ui.Signal[[]ftLocation]
	localRecent    *ui.Signal[[]ftLocation]
	localPathOpen  *ui.Signal[bool]
	localEntries   *ui.Signal[[]ftEntry]
	selected       *ui.Signal[map[string]bool]
	summary        *ui.Signal[string]

	remotePath      *ui.Signal[string]
	remoteParent    *ui.Signal[string]
	remoteLocations *ui.Signal[[]ftLocation]
	remoteEntries   *ui.Signal[[]ftEntry]
	remoteRecent    *ui.Signal[[]ftLocation]
	remotePathOpen  *ui.Signal[bool]
	remoteSelected  *ui.Signal[map[string]bool]
	remoteSummary   *ui.Signal[string]
	remoteLoading   *ui.Signal[bool]
	platform        *ui.Signal[string]

	tasks        *ui.Signal[[]ftTask]
	transferring *ui.Signal[bool]
	conflict     *ui.Signal[*ftConflict]
	newDirOpen   *ui.Signal[bool]
	newDirName   *ui.Signal[string]
	toast        *ui.Signal[string]

	loginCh       chan []byte
	scanSeq       atomic.Uint64
	remoteScanSeq atomic.Uint64
	remoteSeq     atomic.Uint64
	sessionID     atomic.Uint64
	canceling     atomic.Bool
	cancelCh      chan struct{}

	rpcMu  sync.Mutex
	mu     sync.Mutex
	client *filetransfer.Client
	conn   *tls.Conn
	failCh chan error
}

func newFTSliceSignal[T any](v []T) *ui.Signal[[]T] {
	return ui.NewSignalFunc(v, func(a, b []T) bool { return reflect.DeepEqual(a, b) })
}

func newFTMapSignal(v map[string]bool) *ui.Signal[map[string]bool] {
	return ui.NewSignalFunc(v, func(a, b map[string]bool) bool { return reflect.DeepEqual(a, b) })
}

func newFileViewer(c remote.Command) *fileViewer {
	return &fileViewer{
		cmd: c, route: ui.NewSignal(c.Route), password: ui.NewSignal(""),
		status: ui.NewSignal("请输入访问权限密码，开始传输文件"), retry: ui.NewSignal(true), connected: ui.NewSignal(false),
		localPath: ui.NewSignal(""), localParent: ui.NewSignal(""), localLocations: newFTSliceSignal[ftLocation](nil),
		localRecent: newFTSliceSignal[ftLocation](nil), localPathOpen: ui.NewSignal(false),
		localEntries: newFTSliceSignal[ftEntry](nil),
		selected:     newFTMapSignal(map[string]bool{}), summary: ui.NewSignal("未选择文件"),
		remotePath: ui.NewSignal(""), remoteParent: ui.NewSignal(""), remoteLocations: newFTSliceSignal[ftLocation](nil),
		remoteEntries: newFTSliceSignal[ftEntry](nil), remoteRecent: newFTSliceSignal[ftLocation](nil), remotePathOpen: ui.NewSignal(false),
		remoteSelected: newFTMapSignal(map[string]bool{}), remoteSummary: ui.NewSignal("未选择远程文件"),
		remoteLoading: ui.NewSignal(false), platform: ui.NewSignal(""),
		tasks: newFTSliceSignal([]ftTask{}), transferring: ui.NewSignal(false), conflict: ui.NewSignal[*ftConflict](nil),
		newDirOpen: ui.NewSignal(false), newDirName: ui.NewSignal(""), toast: ui.NewSignal(""),
		loginCh: make(chan []byte, 1), cancelCh: make(chan struct{}, 1), failCh: make(chan error, 1),
	}
}

func runFiles(parent context.Context, c remote.Command, cmds <-chan remote.Command) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	mygo.App.WhenReady(func() {
		v := newFileViewer(c)
		v.ctx = ctx
		v.win = mygo.NewWindow(mygo.WindowOptions{Title: c.Target.Name + "  ·  hppdesk 传输文件", Width: 1120, Height: 720, MinWidth: 900, MinHeight: 580, Content: ui.View(v.view)})
		_ = v.win.SetIcon(viewerIcon)
		v.win.OnClosed(cancel)
		go func() {
			for {
				select {
				case <-ctx.Done():
					v.win.Destroy()
					mygo.App.Quit()
					return
				case cmd, ok := <-cmds:
					if !ok {
						cancel()
						continue
					}
					switch cmd.Op {
					case "focus":
						v.win.Update(func() {
							v.win.Show()
							if v.win.IsMinimized() {
								v.win.Restore()
							}
							v.win.Focus()
						})
					case "route":
						v.win.Update(func() { v.route.Set(cmd.Route) })
					}
				}
			}
		}()
		v.loadLocal("")
		go v.connect(ctx)
	})
	return mygo.App.Run()
}

func (v *fileViewer) takeSavedPassword() string {
	password := v.cmd.DevicePassword
	v.cmd.DevicePassword = ""
	return password
}

func (v *fileViewer) post(fn func()) {
	if v.ctx != nil && v.ctx.Err() != nil {
		return
	}
	v.win.Update(func() {
		if v.ctx != nil && v.ctx.Err() != nil {
			return
		}
		fn()
	})
}

func (v *fileViewer) setToast(text string) {
	if text == "" {
		return
	}
	v.post(func() { v.toast.Set(text) })
	time.AfterFunc(4200*time.Millisecond, func() {
		v.post(func() {
			if v.toast.Peek() == text {
				v.toast.Set("")
			}
		})
	})
}

func (v *fileViewer) submitLogin() {
	if !v.retry.Peek() {
		return
	}
	value := v.password.Peek()
	if err := remote.ValidatePassword(value); err != nil {
		v.status.Set(err.Error())
		return
	}
	select {
	case v.loginCh <- []byte(value):
		v.password.Set("")
		v.retry.Set(false)
		v.status.Set("正在验证访问密码…")
	default:
	}
}

func (v *fileViewer) connect(ctx context.Context) {
	var notice string
	var clearSaved bool
	for ctx.Err() == nil {
		var password []byte
		saved := v.takeSavedPassword()
		if saved != "" {
			password = []byte(saved)
			v.post(func() {
				v.retry.Set(false)
				v.status.Set("正在使用已保存的访问密码连接…")
			})
		} else {
			notify(remote.Event{State: "password", Peer: v.cmd.Target, Detail: notice, ClearPassword: clearSaved})
			notice, clearSaved = "", false
			v.post(func() {
				v.retry.Set(true)
				if v.status.Peek() == "" {
					v.status.Set("请输入访问权限密码，开始传输文件")
				}
			})
			select {
			case <-ctx.Done():
				return
			case password = <-v.loginCh:
			}
		}
		notify(remote.Event{State: "connecting", Peer: v.cmd.Target})
		err := v.session(ctx, password)
		if ctx.Err() != nil {
			return
		}
		text := "文件传输会话已结束"
		if err != nil {
			text = err.Error()
		}
		if saved != "" && errors.Is(err, remote.ErrAuthentication) {
			notice = "已保存的访问密码已失效，请重新输入"
			clearSaved = true
			text = notice
		}
		v.post(func() {
			v.connected.Set(false)
			v.retry.Set(true)
			v.status.Set(text)
			v.transferring.Set(false)
			v.canceling.Store(false)
			v.remoteLoading.Set(false)
			v.remoteSelected.Set(map[string]bool{})
			v.remoteSummary.Set("未选择远程文件")
			v.remoteScanSeq.Add(1)
			v.abortConflict()
			v.newDirOpen.Set(false)
			select {
			case <-v.cancelCh:
			default:
			}
		})
	}
}

func (v *fileViewer) session(ctx context.Context, password []byte) error {
	defer clear(password)
	cfg, err := remote.TLSConfig(false)
	if err != nil {
		return err
	}
	conn, err := remote.Dial(ctx, cfg, v.cmd.Local, v.cmd.Target.IP)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	reader := remote.NewReader(conn)
	conn.SetDeadline(time.Now().Add(12 * time.Second))
	info, err := remote.LoginFiles(conn, reader, password)
	if err != nil {
		return err
	}
	v.post(func() { v.status.Set("验证通过，正在打开文件通道…") })
	if err = put(conn, remote.Message{Type: "files"}); err != nil {
		return &filetransfer.TransportError{Err: err}
	}
	ready, err := reader.Next()
	if err != nil {
		return errors.New("文件传输握手失败，请检查双方版本")
	}
	switch ready.Type {
	case "files-denied":
		return errors.New("对方未开启文件传输，请在对方「设置 → 远程访问」中允许文件传输")
	case "files-ready":
	default:
		return errors.New("不兼容的远程组件版本")
	}
	conn.SetDeadline(time.Time{})
	client := filetransfer.NewClient(filetransfer.NewConn(reader.Reader, conn))
	select {
	case <-v.failCh:
	default:
	}
	v.sessionID.Add(1)
	v.mu.Lock()
	v.client, v.conn = client, conn
	v.mu.Unlock()
	devicePassword := string(password)
	clear(password)
	notify(remote.Event{State: "files", Peer: v.cmd.Target, Platform: info.Platform, DevicePassword: devicePassword})
	devicePassword = ""
	if info.Platform != "" {
		v.post(func() { v.platform.Set(info.Platform) })
	}
	v.post(func() {
		v.connected.Set(true)
		v.retry.Set(false)
		v.status.Set("")
	})
	v.loadRemote("")
	defer func() {
		v.mu.Lock()
		v.client, v.conn = nil, nil
		v.mu.Unlock()
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err = <-v.failCh:
		if err == nil {
			return errors.New("文件传输连接已中断")
		}
		return err
	}
}

func (v *fileViewer) failSession(err error, sid uint64) {
	if err == nil || sid != v.sessionID.Load() {
		return
	}
	select {
	case v.failCh <- err:
	default:
	}
	v.mu.Lock()
	if v.conn != nil {
		_ = v.conn.Close()
	}
	v.mu.Unlock()
}

func (v *fileViewer) call(fn func(*filetransfer.Client) (filetransfer.Response, error)) (filetransfer.Response, error) {
	v.rpcMu.Lock()
	defer v.rpcMu.Unlock()
	v.mu.Lock()
	client := v.client
	v.mu.Unlock()
	if client == nil {
		return filetransfer.Response{}, &filetransfer.TransportError{Err: errors.New("未连接")}
	}
	return fn(client)
}

func (v *fileViewer) callFailure(err error, sid uint64) {
	if err == nil {
		return
	}
	var remoteErr *filetransfer.RemoteError
	if !errors.As(err, &remoteErr) {
		v.failSession(err, sid)
	}
}

func toFTEntries(entries []filetransfer.Entry, base string) []ftEntry {
	out := make([]ftEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, ftEntry{Name: e.Name, Path: filepath.Join(base, e.Name), Dir: e.Dir, Link: e.Link, Size: e.Size, ModTime: e.ModTime})
	}
	return out
}

func toFTLocations(locations []filetransfer.Location) []ftLocation {
	out := make([]ftLocation, 0, len(locations))
	for _, l := range locations {
		out = append(out, ftLocation{Name: l.Name, Path: l.Path})
	}
	return out
}

func (v *fileViewer) loadLocal(path string) {
	go func() {
		br, err := filetransfer.Browse(path)
		v.post(func() {
			if err != nil {
				v.setToast(err.Error())
				return
			}
			v.localPath.Set(br.Path)
			v.localParent.Set(br.Parent)
			v.localLocations.Set(toFTLocations(br.Locations))
			v.recordRecentDir(v.localRecent, br.Path)
			v.localEntries.Set(toFTEntries(br.Entries, br.Path))
		})
	}()
}

func (v *fileViewer) loadRemote(path string) {
	if v.ctx != nil && v.ctx.Err() != nil {
		return
	}
	seq := v.remoteSeq.Add(1)
	sid := v.sessionID.Load()
	v.post(func() { v.remoteLoading.Set(true) })
	go func() {
		resp, err := v.call(func(c *filetransfer.Client) (filetransfer.Response, error) { return c.List(path) })
		if err != nil {
			v.callFailure(err, sid)
			v.post(func() {
				if seq != v.remoteSeq.Load() {
					return
				}
				v.remoteLoading.Set(false)
				v.setToast(err.Error())
			})
			return
		}
		v.post(func() {
			if seq != v.remoteSeq.Load() {
				return
			}
			v.remotePath.Set(resp.Path)
			v.remoteParent.Set(resp.Parent)
			v.remoteLocations.Set(toFTLocations(resp.Locations))
			v.recordRecentDir(v.remoteRecent, resp.Path)
			v.remoteEntries.Set(toFTEntries(resp.Entries, resp.Path))
			if resp.Platform != "" {
				v.platform.Set(resp.Platform)
			}
			v.remoteLoading.Set(false)
		})
	}()
}

func (v *fileViewer) createRemoteDir() {
	if v.transferring.Peek() || !v.connected.Peek() {
		return
	}
	name := strings.TrimSpace(v.newDirName.Peek())
	if name == "" {
		v.setToast("请输入文件夹名称")
		return
	}
	if !filetransfer.ValidComponent(name) {
		v.setToast("文件夹名称包含不支持的字符")
		return
	}
	parent := v.remotePath.Peek()
	if parent == "" {
		v.setToast("请先打开远程目标目录")
		return
	}
	sid := v.sessionID.Load()
	go func() {
		resp, err := v.call(func(c *filetransfer.Client) (filetransfer.Response, error) {
			return c.NewDir(parent, name)
		})
		if err != nil {
			v.callFailure(err, sid)
			v.post(func() { v.setToast(err.Error()) })
			return
		}
		v.post(func() {
			v.newDirOpen.Set(false)
			v.newDirName.Set("")
			v.setToast("已创建文件夹 " + filepath.Base(resp.Path))
		})
		v.loadRemote(parent)
	}()
}

func (v *fileViewer) selectedPaths() []string {
	sel := v.selected.Peek()
	out := make([]string, 0, len(sel))
	for p, on := range sel {
		if on {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

func (v *fileViewer) isSelected(path string) bool {
	return v.selected.Get()[path]
}

func (v *fileViewer) toggleSelect(path string) {
	if v.transferring.Peek() {
		return
	}
	sel := mapsCloneBool(v.selected.Peek())
	if sel[path] {
		delete(sel, path)
	} else {
		sel[path] = true
	}
	v.selected.Set(sel)
	v.refreshSummary()
}

func (v *fileViewer) clearSelection() {
	if v.transferring.Peek() {
		return
	}
	v.selected.Set(map[string]bool{})
	v.scanSeq.Add(1)
	v.summary.Set("未选择文件")
}

func mapsCloneBool(src map[string]bool) map[string]bool {
	out := make(map[string]bool, len(src))
	for k, val := range src {
		out[k] = val
	}
	return out
}

func formatSize(n int64) string {
	if n < 0 {
		n = 0
	}
	const unit = int64(1024)
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	f := float64(n)
	idx := -1
	for f >= float64(unit) && idx < len(units)-1 {
		f /= float64(unit)
		idx++
	}
	return fmt.Sprintf("%.1f %s", f, units[idx])
}

func (v *fileViewer) refreshSummary() {
	paths := v.selectedPaths()
	seq := v.scanSeq.Add(1)
	if len(paths) == 0 {
		v.summary.Set("未选择文件")
		return
	}
	v.summary.Set("正在统计已选文件…")
	go func() {
		plan, err := filetransfer.ScanSelection(paths)
		text := ""
		if err != nil {
			text = "没有可传输的普通文件"
		} else {
			var size int64
			for _, f := range plan.Files {
				size += f.Size
			}
			text = fmt.Sprintf("已选 %d 项，共 %d 个文件 / %s", len(paths), len(plan.Files), formatSize(size))
			if plan.SkippedLinks > 0 {
				text += fmt.Sprintf("，跳过 %d 个链接或特殊文件", plan.SkippedLinks)
			}
			if len(plan.Errors) > 0 {
				text += fmt.Sprintf("，%d 项无法读取", len(plan.Errors))
			}
		}
		v.post(func() {
			if v.scanSeq.Load() == seq {
				v.summary.Set(text)
			}
		})
	}()
}

func (v *fileViewer) remoteSelectedPaths() []string {
	sel := v.remoteSelected.Peek()
	out := make([]string, 0, len(sel))
	for p, on := range sel {
		if on {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

func (v *fileViewer) isRemoteSelected(path string) bool {
	return v.remoteSelected.Get()[path]
}

func (v *fileViewer) toggleRemoteSelect(path string) {
	if v.transferring.Peek() {
		return
	}
	sel := mapsCloneBool(v.remoteSelected.Peek())
	if sel[path] {
		delete(sel, path)
	} else {
		sel[path] = true
	}
	v.remoteSelected.Set(sel)
	v.refreshRemoteSummary()
}

func (v *fileViewer) clearRemoteSelection() {
	if v.transferring.Peek() {
		return
	}
	v.remoteSelected.Set(map[string]bool{})
	v.remoteScanSeq.Add(1)
	v.remoteSummary.Set("未选择远程文件")
}

func (v *fileViewer) refreshRemoteSummary() {
	paths := v.remoteSelectedPaths()
	seq := v.remoteScanSeq.Add(1)
	if len(paths) == 0 {
		v.remoteSummary.Set("未选择远程文件")
		return
	}
	v.remoteSummary.Set("正在统计已选文件…")
	sid := v.sessionID.Load()
	go func() {
		var files int
		var size int64
		skipped, errorItems, failedScans := 0, 0, 0
		firstErr := ""
		for _, p := range paths {
			if seq != v.remoteScanSeq.Load() {
				return
			}
			resp, err := v.call(func(c *filetransfer.Client) (filetransfer.Response, error) { return c.Scan(p) })
			if err != nil {
				var re *filetransfer.RemoteError
				if errors.As(err, &re) {
					failedScans++
					if firstErr == "" {
						firstErr = re.Msg
					}
					continue
				}
				v.callFailure(err, sid)
				return
			}
			if resp.Manifest == nil {
				failedScans++
				continue
			}
			files += len(resp.Manifest.Files)
			for _, f := range resp.Manifest.Files {
				size += f.Size
			}
			skipped += resp.Manifest.SkippedLinks
			errorItems += len(resp.Manifest.Errors)
		}
		text := ""
		if failedScans > 0 && files == 0 && skipped == 0 && errorItems == 0 {
			text = "无法读取所选远程项目"
			if firstErr != "" {
				text = firstErr
			}
		} else {
			text = fmt.Sprintf("已选 %d 项，共 %d 个文件 / %s", len(paths), files, formatSize(size))
			if skipped > 0 {
				text += fmt.Sprintf("，跳过 %d 个链接或特殊文件", skipped)
			}
			if bad := errorItems + failedScans; bad > 0 {
				text += fmt.Sprintf("，%d 项无法读取", bad)
			}
		}
		v.post(func() {
			if seq == v.remoteScanSeq.Load() {
				v.remoteSummary.Set(text)
			}
		})
	}()
}

func (v *fileViewer) requestCancel() {
	if !v.transferring.Peek() {
		return
	}
	v.canceling.Store(true)
	select {
	case v.cancelCh <- struct{}{}:
	default:
	}
	v.setToast("正在取消传输…")
}

func (v *fileViewer) answerConflict(c *ftConflict, choice string) {
	select {
	case c.Choice <- choice:
	default:
	}
	if v.conflict.Peek() == c {
		v.conflict.Set(nil)
	}
}

func (v *fileViewer) abortConflict() {
	if c := v.conflict.Peek(); c != nil {
		select {
		case c.Choice <- "":
		default:
		}
	}
	v.conflict.Set(nil)
}

func (v *fileViewer) updateTask(idx int, fn func(*ftTask)) {
	v.post(func() {
		list := slices.Clone(v.tasks.Peek())
		if idx < 0 || idx >= len(list) {
			return
		}
		fn(&list[idx])
		v.tasks.Set(list)
	})
}

func (v *fileViewer) startUpload() {
	if !v.connected.Peek() || v.transferring.Peek() {
		return
	}
	if v.remoteLoading.Peek() {
		v.setToast("远程目录正在加载，请稍候")
		return
	}
	target := v.remotePath.Peek()
	if target == "" {
		v.setToast("请先在右侧选择远程目标目录")
		return
	}
	paths := v.selectedPaths()
	if len(paths) == 0 {
		v.setToast("请先在左侧选择要传输的文件或文件夹")
		return
	}
	v.canceling.Store(false)
	select {
	case <-v.cancelCh:
	default:
	}
	v.transferring.Set(true)
	idx := len(v.tasks.Peek())
	list := slices.Clone(v.tasks.Peek())
	list = append(list, ftTask{Name: "正在统计已选文件…", Status: "准备中", Active: true})
	v.tasks.Set(list)
	remoteEntries := slices.Clone(v.remoteEntries.Peek())
	go v.uploadBatch(v.ctx, target, paths, idx, remoteEntries)
}

func (v *fileViewer) startDownload() {
	if !v.connected.Peek() || v.transferring.Peek() {
		return
	}
	target := v.localPath.Peek()
	if target == "" {
		v.setToast("请先在左侧选择本机目标目录")
		return
	}
	paths := v.remoteSelectedPaths()
	if len(paths) == 0 {
		v.setToast("请先在右侧选择要下载的文件或文件夹")
		return
	}
	v.canceling.Store(false)
	select {
	case <-v.cancelCh:
	default:
	}
	v.transferring.Set(true)
	idx := len(v.tasks.Peek())
	list := slices.Clone(v.tasks.Peek())
	list = append(list, ftTask{Name: "正在统计已选文件…", Status: "准备中", Active: true})
	v.tasks.Set(list)
	localEntries := slices.Clone(v.localEntries.Peek())
	go v.downloadBatch(v.ctx, target, paths, idx, localEntries)
}

type ftMappedFile struct {
	spec filetransfer.FileSpec
	rel  string
}

type ftMappedDownload struct {
	manifestDir string
	remoteRel   string
	localRel    string
	size        int64
	modTime     int64
}

func uniqueLocalFolderName(target, base string, names map[string]bool) string {
	for i := 1; i < 10000; i++ {
		name := fmt.Sprintf("%s (%d)", base, i)
		if names[name] {
			continue
		}
		if _, err := os.Lstat(filepath.Join(target, name)); errors.Is(err, os.ErrNotExist) {
			return name
		}
	}
	return uniqueFolderName(base, names)
}

func uniqueFolderName(base string, names map[string]bool) string {
	for i := 1; i < 10000; i++ {
		name := fmt.Sprintf("%s (%d)", base, i)
		if !names[name] {
			return name
		}
	}
	return base + " (1)"
}

func (v *fileViewer) askConflict(ctx context.Context, c *ftConflict) (string, bool) {
	v.post(func() { v.conflict.Set(c) })
	var choice string
	select {
	case <-ctx.Done():
		v.post(func() {
			if v.conflict.Peek() == c {
				v.conflict.Set(nil)
			}
		})
		return "", false
	case <-v.cancelCh:
		v.canceling.Store(true)
		v.post(func() {
			if v.conflict.Peek() == c {
				v.conflict.Set(nil)
			}
		})
		return "", false
	case choice = <-c.Choice:
		v.post(func() {
			if v.conflict.Peek() == c {
				v.conflict.Set(nil)
			}
		})
		if choice == "" {
			return "", false
		}
		return choice, true
	}
}

func (v *fileViewer) uploadBatch(ctx context.Context, target string, selected []string, idx int, remoteEntries []ftEntry) {
	sid := v.sessionID.Load()
	plan, err := filetransfer.ScanSelection(selected)
	if v.canceling.Load() || ctx.Err() != nil {
		v.updateTask(idx, func(t *ftTask) {
			t.Status = "已取消"
			t.Detail = "已取消传输"
			t.Active = false
		})
		v.post(func() {
			v.transferring.Set(false)
			v.canceling.Store(false)
			select {
			case <-v.cancelCh:
			default:
			}
		})
		return
	}
	if err != nil {
		v.updateTask(idx, func(t *ftTask) {
			t.Status = "失败"
			t.Detail = err.Error()
			t.Active = false
		})
		v.post(func() {
			v.transferring.Set(false)
			v.canceling.Store(false)
		})
		v.setToast(err.Error())
		return
	}
	remoteNames := map[string]bool{}
	remoteDirs := map[string]bool{}
	for _, e := range remoteEntries {
		remoteNames[e.Name] = true
		if e.Dir {
			remoteDirs[e.Name] = true
		}
	}
	rootMap := map[string]string{}
	rootSkipped := 0
	canceledRoot := false
	for _, p := range selected {
		if v.canceling.Load() || ctx.Err() != nil {
			canceledRoot = true
			break
		}
		info, err := os.Lstat(p)
		if err != nil || !info.IsDir() {
			continue
		}
		base := filepath.Base(p)
		if !remoteNames[base] {
			continue
		}
		existingDir := remoteDirs[base]
		detail := "远程目录已存在同名文件夹，可合并目录、重命名后上传或跳过"
		if !existingDir {
			detail = "远程目录已存在同名文件，只能重命名后上传或跳过"
		}
		choice, ok := v.askConflict(ctx, &ftConflict{
			Kind: "folder", Name: base, Detail: detail, ExistingDir: existingDir,
			Choice: make(chan string, 1),
		})
		if !ok {
			canceledRoot = true
			break
		}
		switch choice {
		case "merge":
			if existingDir {
				rootMap[p] = base
			} else {
				rootMap[p] = ""
				rootSkipped++
			}
		case "rename":
			newName := uniqueFolderName(base, remoteNames)
			remoteNames[newName] = true
			rootMap[p] = newName
		default:
			rootMap[p] = ""
			rootSkipped++
		}
	}
	if canceledRoot {
		v.updateTask(idx, func(t *ftTask) {
			t.Status = "已取消"
			t.Detail = "已取消传输"
			t.Active = false
		})
		v.post(func() {
			v.transferring.Set(false)
			v.canceling.Store(false)
			select {
			case <-v.cancelCh:
			default:
			}
		})
		return
	}
	rootName := func(root string) string {
		if mapped, ok := rootMap[root]; ok {
			return mapped
		}
		return filepath.Base(root)
	}
	var dirs []string
	for _, d := range plan.Dirs {
		name := rootName(d.Root)
		if name == "" {
			continue
		}
		dirs = append(dirs, filetransfer.RemapRel(d.Rel, filepath.Base(d.Root), name))
	}
	var files []ftMappedFile
	var totalBytes int64
	for _, f := range plan.Files {
		name := rootName(f.Root)
		if name == "" {
			continue
		}
		rel := filetransfer.RemapRel(f.Rel, filepath.Base(f.Root), name)
		files = append(files, ftMappedFile{spec: f, rel: rel})
		totalBytes += f.Size
	}
	if len(files) == 0 && len(dirs) == 0 {
		detail := "没有可传输的内容"
		if rootSkipped > 0 {
			detail = "已跳过同名文件夹"
		}
		if len(plan.Errors) > 0 {
			detail += fmt.Sprintf("；%d 项无法读取", len(plan.Errors))
		}
		v.updateTask(idx, func(t *ftTask) {
			t.Status = "已完成"
			t.Detail = detail
			t.Skipped = rootSkipped
			t.Active = false
		})
		v.post(func() {
			v.transferring.Set(false)
			v.canceling.Store(false)
		})
		return
	}
	v.updateTask(idx, func(t *ftTask) {
		t.Name = fmt.Sprintf("传输 %d 个文件", len(files))
		t.Status = "上传中"
		t.Total = totalBytes
		t.FilesTotal = len(files)
		t.Skipped = rootSkipped
		t.Detail = "正在创建远程目录…"
	})
	batchStart := time.Now()
	var completedBytes int64
	var filesDone, skipped, failed int
	var failDetails []string
	addFail := func(name, msg string) {
		failed++
		if len(failDetails) < 3 {
			failDetails = append(failDetails, name+": "+msg)
		}
	}
	canceled := false
	for _, rel := range dirs {
		if canceled || v.canceling.Load() {
			canceled = true
			break
		}
		resp, err := v.call(func(c *filetransfer.Client) (filetransfer.Response, error) { return c.Mkdir(target, rel) })
		if err != nil {
			var te *filetransfer.TransportError
			if errors.As(err, &te) {
				v.failSession(err, sid)
				canceled = true
				break
			}
			addFail(rel, err.Error())
			continue
		}
		_ = resp
	}
	if !canceled {
		filePolicy := ""
		for i, mf := range files {
			if v.canceling.Load() {
				canceled = true
				break
			}
			v.updateTask(idx, func(t *ftTask) {
				t.Detail = fmt.Sprintf("%d/%d  %s", i+1, len(files), mf.rel)
			})
			fileStart := completedBytes
			var lastProgress time.Time
			progress := func(done, total int64) {
				if total <= 0 {
					return
				}
				now := time.Now()
				if now.Sub(lastProgress) < 120*time.Millisecond && done < total {
					return
				}
				lastProgress = now
				v.updateTask(idx, func(t *ftTask) {
					t.Done = fileStart + done
					if t.Total < t.Done {
						t.Total = t.Done
					}
					if elapsed := time.Since(batchStart).Seconds(); elapsed > 0 {
						t.Speed = int64(float64(t.Done) / elapsed)
					}
				})
			}
			doneFile := false
			for !doneFile {
				if v.canceling.Load() {
					canceled = true
					break
				}
				policy := filePolicy
				if policy == "" {
					policy = "ask"
				}
				resp, err := v.call(func(c *filetransfer.Client) (filetransfer.Response, error) {
					return c.UploadFile(target, mf.rel, policy, mf.spec.Local, mf.spec.Size, mf.spec.ModTime,
						progress, func() bool { return v.canceling.Load() || ctx.Err() != nil })
				})
				if err != nil {
					var te *filetransfer.TransportError
					if errors.As(err, &te) {
						v.failSession(err, sid)
						canceled = true
						break
					}
					var re *filetransfer.RemoteError
					if errors.As(err, &re) {
						addFail(mf.rel, re.Msg)
					} else {
						addFail(mf.rel, err.Error())
					}
					doneFile = true
					break
				}
				if resp.Canceled || v.canceling.Load() {
					canceled = true
					break
				}
				if resp.Conflict {
					conflict := &ftConflict{
						Kind: "file", Name: mf.rel, ExistingDir: resp.ExistingDir,
						Detail: "远程目录已存在同名文件", Remember: ui.NewSignal(false),
						Choice: make(chan string, 1),
					}
					choice, ok := v.askConflict(ctx, conflict)
					if !ok {
						canceled = true
						break
					}
					if conflict.Remember != nil && conflict.Remember.Peek() {
						filePolicy = choice
					}
					if choice == "skip" {
						skipped++
						doneFile = true
						break
					}
					continue
				}
				if resp.Skipped {
					skipped++
					doneFile = true
					break
				}
				if resp.OK {
					filesDone++
					completedBytes += mf.spec.Size
					progress(mf.spec.Size, mf.spec.Size)
					doneFile = true
					break
				}
				addFail(mf.rel, "上传失败")
				doneFile = true
			}
			if canceled {
				break
			}
		}
	}
	status := "已完成"
	if canceled {
		status = "已取消"
	} else if failed > 0 {
		status = "部分失败"
	}
	detail := fmt.Sprintf("成功 %d 个，跳过 %d 个，失败 %d 个", filesDone, skipped+rootSkipped, failed)
	if len(failDetails) > 0 {
		detail += "；" + strings.Join(failDetails, "；")
		if failed > len(failDetails) {
			detail += fmt.Sprintf(" 等 %d 个失败", failed)
		}
	}
	if plan.SkippedLinks > 0 {
		detail += fmt.Sprintf("；跳过 %d 个链接或特殊文件", plan.SkippedLinks)
	}
	if len(plan.Errors) > 0 {
		detail += fmt.Sprintf("；%d 项无法读取", len(plan.Errors))
	}
	v.updateTask(idx, func(t *ftTask) {
		t.Status = status
		t.Detail = detail
		t.Done = completedBytes
		if t.Total < t.Done {
			t.Total = t.Done
		}
		t.FilesDone = filesDone
		t.Skipped = skipped + rootSkipped
		t.Failed = failed
		t.Speed = 0
		t.Active = false
	})
	v.post(func() {
		v.transferring.Set(false)
		v.canceling.Store(false)
		select {
		case <-v.cancelCh:
		default:
		}
		if failed == 0 && !canceled {
			v.selected.Set(map[string]bool{})
			v.scanSeq.Add(1)
			v.summary.Set("未选择文件")
		}
	})
	if filesDone > 0 || len(dirs) > 0 {
		v.loadRemote(target)
	}
	if canceled {
		v.setToast("已取消传输")
	} else if failed > 0 {
		v.setToast(fmt.Sprintf("传输完成：成功 %d 个，失败 %d 个", filesDone, failed))
	} else {
		v.setToast(fmt.Sprintf("传输完成：成功 %d 个", filesDone))
	}
}

func (v *fileViewer) downloadBatch(ctx context.Context, localTarget string, selected []string, idx int, localEntries []ftEntry) {
	sid := v.sessionID.Load()
	localNames := map[string]bool{}
	for _, e := range localEntries {
		localNames[e.Name] = true
	}
	type downloadRoot struct {
		selected string
		m        filetransfer.Manifest
	}
	roots := make([]downloadRoot, 0, len(selected))
	skippedLinks, scanErrors, rootSkipped, skipped, failed := 0, 0, 0, 0, 0
	failDetails := []string{}
	addFail := func(name, msg string) {
		failed++
		if len(failDetails) < 3 {
			failDetails = append(failDetails, name+": "+msg)
		}
	}
	canceled := false
	for _, p := range selected {
		if v.canceling.Load() || ctx.Err() != nil {
			canceled = true
			break
		}
		resp, err := v.call(func(c *filetransfer.Client) (filetransfer.Response, error) {
			return c.Scan(p)
		})
		if err != nil {
			var te *filetransfer.TransportError
			if errors.As(err, &te) {
				v.failSession(err, sid)
				canceled = true
				break
			}
			var re *filetransfer.RemoteError
			if errors.As(err, &re) {
				addFail(p, re.Msg)
			} else {
				addFail(p, err.Error())
			}
			continue
		}
		if resp.Manifest == nil {
			addFail(p, "远程主机返回了无效的目录清单")
			continue
		}
		roots = append(roots, downloadRoot{selected: p, m: *resp.Manifest})
		skippedLinks += resp.Manifest.SkippedLinks
		scanErrors += len(resp.Manifest.Errors)
	}

	rootMap := map[string]string{}
	if !canceled {
		for _, item := range roots {
			if v.canceling.Load() || ctx.Err() != nil {
				canceled = true
				break
			}
			if !item.m.IsDir {
				continue
			}
			base := item.m.Base
			existingInfo, statErr := os.Lstat(filepath.Join(localTarget, base))
			if errors.Is(statErr, os.ErrNotExist) {
				continue
			}
			if statErr != nil {
				addFail(base, "无法检查本机目标目录："+statErr.Error())
				continue
			}
			existingDir := existingInfo.IsDir() && existingInfo.Mode()&os.ModeSymlink == 0
			detail := "本机目录已存在同名文件夹，可合并目录、重命名后下载或跳过"
			if !existingDir {
				detail = "本机目录已存在同名文件，只能重命名后下载或跳过"
			}
			choice, ok := v.askConflict(ctx, &ftConflict{
				Kind: "folder", Name: base, Detail: detail, ExistingDir: existingDir, AtLocal: true,
				Choice: make(chan string, 1),
			})
			if !ok {
				canceled = true
				break
			}
			switch choice {
			case "merge":
				if existingDir {
					rootMap[item.selected] = base
				} else {
					rootMap[item.selected] = ""
					rootSkipped++
				}
			case "rename":
				newName := uniqueLocalFolderName(localTarget, base, localNames)
				localNames[newName] = true
				rootMap[item.selected] = newName
			default:
				rootMap[item.selected] = ""
				rootSkipped++
			}
		}
	}

	var dirs []string
	var files []ftMappedDownload
	if !canceled {
		for _, item := range roots {
			m := item.m
			name := m.Base
			if mapped, ok := rootMap[item.selected]; ok {
				name = mapped
			}
			if name == "" {
				continue
			}
			if m.IsDir {
				for _, d := range m.Dirs {
					dirs = append(dirs, filetransfer.RemapRel(d, m.Base, name))
				}
			}
			for _, f := range m.Files {
				files = append(files, ftMappedDownload{
					manifestDir: m.Dir, remoteRel: f.Rel,
					localRel: filetransfer.RemapRel(f.Rel, m.Base, name),
					size:     f.Size, modTime: f.ModTime,
				})
			}
		}
	}
	var totalBytes int64
	for _, f := range files {
		totalBytes += f.size
	}
	taskName := fmt.Sprintf("下载 %d 个文件", len(files))
	if len(files) == 0 && len(dirs) == 0 {
		taskName = "下载文件"
	}
	var completedBytes int64
	var filesDone int
	if !canceled && (len(files) > 0 || len(dirs) > 0) {
		v.updateTask(idx, func(t *ftTask) {
			t.Name = taskName
			t.Status = "下载中"
			t.Total = totalBytes
			t.FilesTotal = len(files)
			t.Skipped = rootSkipped
			t.Detail = "正在创建本机目录…"
		})
	}
	batchStart := time.Now()
	for _, rel := range dirs {
		if canceled || v.canceling.Load() || ctx.Err() != nil {
			canceled = true
			break
		}
		if err := filetransfer.EnsureDir(localTarget, rel); err != nil {
			addFail(rel, err.Error())
		}
	}
	if !canceled {
		filePolicy := ""
		for i, mf := range files {
			if v.canceling.Load() || ctx.Err() != nil {
				canceled = true
				break
			}
			v.updateTask(idx, func(t *ftTask) {
				t.Detail = fmt.Sprintf("%d/%d  %s", i+1, len(files), mf.localRel)
			})
			fileStart := completedBytes
			var lastProgress time.Time
			progress := func(done, total int64) {
				if total <= 0 {
					return
				}
				now := time.Now()
				if now.Sub(lastProgress) < 120*time.Millisecond && done < total {
					return
				}
				lastProgress = now
				v.updateTask(idx, func(t *ftTask) {
					t.Done = fileStart + done
					if t.Total < t.Done {
						t.Total = t.Done
					}
					if elapsed := time.Since(batchStart).Seconds(); elapsed > 0 {
						t.Speed = int64(float64(t.Done) / elapsed)
					}
				})
			}
			doneFile := false
			for !doneFile {
				if v.canceling.Load() || ctx.Err() != nil {
					canceled = true
					break
				}
				policy := filePolicy
				if policy == "" {
					policy = "ask"
				}
				resp, err := v.call(func(c *filetransfer.Client) (filetransfer.Response, error) {
					return c.DownloadFile(mf.manifestDir, mf.remoteRel, mf.size, mf.modTime, localTarget, mf.localRel, policy,
						progress, func() bool { return v.canceling.Load() || ctx.Err() != nil })
				})
				if err != nil {
					var te *filetransfer.TransportError
					if errors.As(err, &te) {
						v.failSession(err, sid)
						canceled = true
						break
					}
					var re *filetransfer.RemoteError
					if errors.As(err, &re) {
						addFail(mf.localRel, re.Msg)
					} else {
						addFail(mf.localRel, err.Error())
					}
					doneFile = true
					break
				}
				if resp.Canceled || v.canceling.Load() || ctx.Err() != nil {
					canceled = true
					break
				}
				if resp.Conflict {
					detail := "本机目录已存在同名文件"
					if resp.ExistingDir {
						detail = "本机目录已存在同名文件夹，只能重命名后下载或跳过"
					}
					conflict := &ftConflict{
						Kind: "file", Name: mf.localRel, ExistingDir: resp.ExistingDir, Detail: detail, AtLocal: true,
						Remember: ui.NewSignal(false), Choice: make(chan string, 1),
					}
					choice, ok := v.askConflict(ctx, conflict)
					if !ok {
						canceled = true
						break
					}
					if conflict.Remember != nil && conflict.Remember.Peek() {
						filePolicy = choice
					}
					if choice == "skip" {
						skipped++
						doneFile = true
						break
					}
					continue
				}
				if resp.Skipped {
					skipped++
					doneFile = true
					break
				}
				if resp.OK {
					filesDone++
					completedBytes += mf.size
					progress(mf.size, mf.size)
					doneFile = true
					break
				}
				addFail(mf.localRel, "下载失败")
				doneFile = true
			}
			if canceled {
				break
			}
		}
	}
	status := "已完成"
	if canceled {
		status = "已取消"
	} else if failed > 0 {
		if filesDone == 0 {
			status = "失败"
		} else {
			status = "部分失败"
		}
	}
	detail := fmt.Sprintf("成功 %d 个，跳过 %d 个，失败 %d 个", filesDone, skipped+rootSkipped, failed)
	if len(failDetails) > 0 {
		detail += "；" + strings.Join(failDetails, "；")
		if failed > len(failDetails) {
			detail += fmt.Sprintf(" 等 %d 个失败", failed)
		}
	}
	if skippedLinks > 0 {
		detail += fmt.Sprintf("；跳过 %d 个链接或特殊文件", skippedLinks)
	}
	if scanErrors > 0 {
		detail += fmt.Sprintf("；%d 项无法读取", scanErrors)
	}
	v.updateTask(idx, func(t *ftTask) {
		t.Name = taskName
		t.Status = status
		t.Detail = detail
		t.Done = completedBytes
		if t.Total < t.Done {
			t.Total = t.Done
		}
		t.FilesDone = filesDone
		t.Skipped = skipped + rootSkipped
		t.Failed = failed
		t.Speed = 0
		t.Active = false
	})
	v.post(func() {
		v.transferring.Set(false)
		v.canceling.Store(false)
		select {
		case <-v.cancelCh:
		default:
		}
		if failed == 0 && !canceled {
			v.remoteSelected.Set(map[string]bool{})
			v.remoteScanSeq.Add(1)
			v.remoteSummary.Set("未选择远程文件")
		}
	})
	if filesDone > 0 || len(dirs) > 0 {
		v.loadLocal(localTarget)
	}
	if canceled {
		v.setToast("已取消下载")
	} else if failed > 0 {
		v.setToast(fmt.Sprintf("下载完成：成功 %d 个，失败 %d 个", filesDone, failed))
	} else {
		v.setToast(fmt.Sprintf("下载完成：成功 %d 个", filesDone))
	}
}
