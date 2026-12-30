// SPDX-License-Identifier: AGPL-3.0-only

package filetransfer

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Client sends file-transfer requests over one authenticated connection.
// It is not safe for concurrent use.
type Client struct {
	conn *Conn
}

func NewClient(conn *Conn) *Client { return &Client{conn: conn} }

// ResponseError converts a failed protocol response into an error.
func ResponseError(resp Response) error {
	if resp.OK {
		return nil
	}
	return &RemoteError{Msg: resp.Error}
}

// List asks the host to list a directory. An empty path starts at its home.
func (c *Client) List(path string) (Response, error) {
	if err := c.conn.WriteRequest(Request{Op: "list", Path: path}); err != nil {
		return Response{}, err
	}
	resp, err := c.conn.ReadResponse()
	if err != nil {
		return Response{}, err
	}
	if !resp.OK {
		return resp, ResponseError(resp)
	}
	return resp, nil
}

// NewDir creates a single new directory below parent.
func (c *Client) NewDir(parent, name string) (Response, error) {
	if err := c.conn.WriteRequest(Request{Op: "newdir", Path: parent, Name: name}); err != nil {
		return Response{}, err
	}
	resp, err := c.conn.ReadResponse()
	if err != nil {
		return Response{}, err
	}
	return resp, ResponseError(resp)
}

// Mkdir ensures a relative directory exists below target.
func (c *Client) Mkdir(dir, rel string) (Response, error) {
	if err := c.conn.WriteRequest(Request{Op: "mkdir", Dir: dir, Rel: rel}); err != nil {
		return Response{}, err
	}
	resp, err := c.conn.ReadResponse()
	if err != nil {
		return Response{}, err
	}
	return resp, ResponseError(resp)
}

// UploadFile uploads one local file to dir/rel. conflict is one of "ask",
// "overwrite", "skip" or "rename". A conflict response is returned with a
// nil error so the caller can ask the user and retry with a chosen policy.
func (c *Client) UploadFile(dir, rel, conflict, local string, size, modTime int64, progress func(done, total int64), canceled func() bool) (Response, error) {
	if size < 0 {
		return Response{}, errors.New("文件大小无效")
	}
	f, err := os.Open(local)
	if err != nil {
		return Response{}, errors.New("无法打开本地文件：" + err.Error())
	}
	defer f.Close()

	req := Request{Op: "upload_begin", Dir: dir, Rel: rel, Conflict: conflict, Size: size, ModTime: modTime}
	if err = c.conn.WriteRequest(req); err != nil {
		return Response{}, err
	}
	resp, err := c.conn.ReadResponse()
	if err != nil {
		return Response{}, err
	}
	if resp.Conflict {
		return resp, nil
	}
	if !resp.OK || resp.Skipped {
		return resp, ResponseError(resp)
	}
	id := resp.ID
	abort := func() (Response, error) {
		if err := c.conn.WriteCancel(id); err != nil {
			return Response{}, err
		}
		resp, err := c.conn.ReadResponse()
		if err != nil {
			return Response{}, err
		}
		if !resp.Canceled {
			resp.Canceled = true
			if resp.Error == "" {
				resp.Error = "已取消"
			}
		}
		return resp, nil
	}

	h := sha256.New()
	buf := make([]byte, ChunkSize)
	var offset int64
	for offset < size {
		if canceled != nil && canceled() {
			return abort()
		}
		n := int64(len(buf))
		if remain := size - offset; remain < n {
			n = remain
		}
		if _, err = io.ReadFull(f, buf[:n]); err != nil {
			_, _ = abort()
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return Response{}, errors.New("本地文件在传输过程中发生变化")
			}
			return Response{}, errors.New("读取本地文件失败：" + err.Error())
		}
		chunk := buf[:n]
		if err = c.conn.WriteData(id, uint64(offset), chunk); err != nil {
			return Response{}, err
		}
		_, _ = h.Write(chunk)
		offset += n
		if progress != nil {
			progress(offset, size)
		}
	}
	if canceled != nil && canceled() {
		return abort()
	}
	if st, err := f.Stat(); err != nil || st.Size() != size {
		_, _ = abort()
		return Response{}, errors.New("本地文件在传输过程中发生变化")
	}
	commit := Request{Op: "upload_commit", ID: id, Size: size, SHA256: hex.EncodeToString(h.Sum(nil))}
	if err = c.conn.WriteRequest(commit); err != nil {
		return Response{}, err
	}
	resp, err = c.conn.ReadResponse()
	if err != nil {
		return Response{}, err
	}
	return resp, ResponseError(resp)
}

// Scan asks the host to recursively scan one selected remote path for download.
func (c *Client) Scan(path string) (Response, error) {
	if err := c.conn.WriteRequest(Request{Op: "scan", Path: path}); err != nil {
		return Response{}, err
	}
	resp, err := c.conn.ReadResponse()
	if err != nil {
		return Response{}, err
	}
	if !resp.OK {
		return resp, ResponseError(resp)
	}
	if resp.Manifest == nil {
		return resp, errors.New("远程主机返回了无效的目录清单")
	}
	return resp, nil
}

// DownloadFile downloads dir/rel into destDir/destRel. As with UploadFile,
// conflict is "ask", "overwrite", "skip" or "rename"; a local conflict is
// returned with nil error so the caller can ask the user and retry.
func (c *Client) DownloadFile(dir, rel string, expectedSize, modTime int64, destDir, destRel, conflict string, progress func(done, total int64), canceled func() bool) (Response, error) {
	if expectedSize < 0 {
		return Response{}, errors.New("文件大小无效")
	}
	if conflict == "" {
		conflict = "ask"
	}
	if conflict != "ask" && conflict != "overwrite" && conflict != "skip" && conflict != "rename" {
		return Response{}, errors.New("重名处理方式无效")
	}
	destDir = filepath.Clean(destDir)
	st, err := os.Stat(destDir)
	if err != nil {
		return Response{}, friendlyPathError(err)
	}
	if !st.IsDir() {
		return Response{}, errors.New("本机目标路径不是目录")
	}
	final, destRelClean, err := JoinInside(destDir, destRel)
	if err != nil {
		return Response{}, &RemoteError{Msg: err.Error()}
	}
	if err = EnsureParent(destDir, destRelClean); err != nil {
		return Response{}, &RemoteError{Msg: err.Error()}
	}
	existing, statErr := os.Lstat(final)
	exists := statErr == nil
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return Response{}, friendlyPathError(statErr)
	}
	switch {
	case exists && conflict == "ask":
		return Response{
			Op: "download_result", Conflict: true, ExistingDir: existing.IsDir(),
			Error: "本机目录已存在同名文件",
		}, nil
	case exists && conflict == "skip":
		return Response{Op: "download_result", OK: true, Skipped: true, FinalPath: final, FinalName: filepath.Base(final)}, nil
	case exists && conflict == "rename":
		final, err = uniqueTarget(final)
		if err != nil {
			return Response{}, &RemoteError{Msg: err.Error()}
		}
	case exists && existing.IsDir():
		return Response{}, &RemoteError{Msg: "本机目标位置存在同名文件夹"}
	}

	if err = c.conn.WriteRequest(Request{Op: "download_begin", Dir: dir, Rel: rel, Size: expectedSize}); err != nil {
		return Response{}, err
	}
	resp, err := c.conn.ReadResponse()
	if err != nil {
		return Response{}, err
	}
	if !resp.OK {
		return resp, ResponseError(resp)
	}
	id := resp.ID
	remoteSize := resp.Size
	abort := func() (Response, error) {
		if err := c.conn.WriteRequest(Request{Op: "download_abort", ID: id}); err != nil {
			return Response{}, err
		}
		reply, err := c.conn.ReadResponse()
		if err != nil {
			return Response{}, err
		}
		if !reply.Canceled {
			reply.Canceled = true
			if reply.Error == "" {
				reply.Error = "已取消"
			}
		}
		return reply, nil
	}
	if remoteSize != expectedSize {
		_, _ = abort()
		return Response{}, &RemoteError{Msg: "远程文件已发生变化，请刷新后重试"}
	}
	tmp, err := os.CreateTemp(filepath.Dir(final), ".hppet-part-*")
	if err != nil {
		_, _ = abort()
		return Response{}, errors.New("无法在本机创建临时文件：" + err.Error())
	}
	_ = tmp.Chmod(0644)
	tmpName := tmp.Name()
	defer func() {
		if tmp != nil {
			_ = tmp.Close()
		}
		if tmpName != "" {
			_ = os.Remove(tmpName)
		}
	}()
	h := sha256.New()
	var offset int64
	for offset < remoteSize {
		if canceled != nil && canceled() {
			return abort()
		}
		want := int64(DownloadChunkSize)
		if remain := remoteSize - offset; remain < want {
			want = remain
		}
		if err = c.conn.WriteRequest(Request{Op: "download_read", ID: id, Offset: uint64(offset), Size: want}); err != nil {
			return Response{}, err
		}
		kind, body, err := c.conn.readFrame()
		if err != nil {
			return Response{}, err
		}
		switch kind {
		case FrameData:
			if len(body) < 12 {
				return Response{}, &TransportError{Err: errors.New("下载数据帧无效")}
			}
			frameID := binary.BigEndian.Uint32(body[0:4])
			frameOffset := binary.BigEndian.Uint64(body[4:12])
			chunk := body[12:]
			if frameID != id || frameOffset != uint64(offset) || len(chunk) == 0 || int64(len(chunk)) > remoteSize-offset {
				return Response{}, &TransportError{Err: errors.New("下载数据块顺序无效")}
			}
			if _, err = tmp.Write(chunk); err != nil {
				_, _ = abort()
				return Response{}, writePathError(err)
			}
			_, _ = h.Write(chunk)
			offset += int64(len(chunk))
			if progress != nil {
				progress(offset, remoteSize)
			}
		case FrameResponse:
			var er Response
			if json.Unmarshal(body, &er) != nil || er.Error == "" {
				er.Error = "远程文件下载失败"
			}
			_, _ = abort()
			return Response{}, &RemoteError{Msg: er.Error}
		default:
			return Response{}, &TransportError{Err: errors.New("下载协议帧无效")}
		}
	}
	if canceled != nil && canceled() {
		return abort()
	}
	if err = c.conn.WriteRequest(Request{Op: "download_finish", ID: id}); err != nil {
		return Response{}, err
	}
	resp, err = c.conn.ReadResponse()
	if err != nil {
		return Response{}, err
	}
	if !resp.OK {
		return resp, ResponseError(resp)
	}
	if resp.Size != remoteSize {
		return Response{}, &RemoteError{Msg: "远程文件大小发生变化，已丢弃"}
	}
	if !strings.EqualFold(resp.SHA256, hex.EncodeToString(h.Sum(nil))) {
		return Response{}, &RemoteError{Msg: "文件校验失败，已丢弃"}
	}
	if canceled != nil && canceled() {
		return Response{Op: "download_result", Canceled: true, Error: "已取消"}, nil
	}
	if err = tmp.Close(); err != nil {
		tmp = nil
		return Response{}, writePathError(err)
	}
	tmp = nil
	if modTime > 0 {
		t := time.Unix(modTime, 0)
		_ = os.Chtimes(tmpName, t, t)
	}
	if err = os.Rename(tmpName, final); err != nil {
		return Response{}, writePathError(err)
	}
	tmpName = ""
	return Response{
		Op: "download_result", OK: true, ID: id, FinalPath: final, FinalName: filepath.Base(final),
		Size: remoteSize, SHA256: resp.SHA256,
	}, nil
}
