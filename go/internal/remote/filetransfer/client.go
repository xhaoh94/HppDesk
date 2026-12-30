// SPDX-License-Identifier: AGPL-3.0-only

package filetransfer

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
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
