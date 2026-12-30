// SPDX-License-Identifier: AGPL-3.0-only

// Package filetransfer implements the authenticated file-transfer protocol
// between a desktop controller and a remote desktop host.
package filetransfer

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

const (
	// ChunkSize is the maximum file payload carried by one upload data frame.
	ChunkSize = 64 << 10
	// DownloadChunkSize is the payload requested per download round trip.
	// A larger chunk keeps remote downloads fast on high-latency links while a
	// pull-style protocol keeps per-file cancellation simple and reliable.
	DownloadChunkSize = 1 << 20

	maxFrameSize      = 4 << 20
	maxRelPath        = 4096
	maxEntries        = 2000
	maxScanEntries    = 20000
	maxScanRelBytes   = 1 << 20
	maxScanErrorItems = 20
)

const (
	// FrameRequest and FrameResponse carry JSON control messages.
	FrameRequest byte = iota + 1
	FrameResponse
	FrameData
	FrameCancel
)

// Location is a quick-access directory shown in the file browser.
type Location struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// Entry describes one directory entry returned by the host or local browser.
type Entry struct {
	Name    string `json:"name"`
	Dir     bool   `json:"dir,omitempty"`
	Link    bool   `json:"link,omitempty"`
	Size    int64  `json:"size,omitempty"`
	ModTime int64  `json:"modTime,omitempty"`
}

// Request is a JSON control frame sent by the controller.
type Request struct {
	Op       string `json:"op"`
	Path     string `json:"path,omitempty"`
	Dir      string `json:"dir,omitempty"`
	Rel      string `json:"rel,omitempty"`
	Name     string `json:"name,omitempty"`
	Conflict string `json:"conflict,omitempty"`
	ID       uint32 `json:"id,omitempty"`
	Offset   uint64 `json:"offset,omitempty"`
	Size     int64  `json:"size,omitempty"`
	ModTime  int64  `json:"modTime,omitempty"`
	SHA256   string `json:"sha256,omitempty"`
}

// Response is a JSON control frame sent by the host.
type Response struct {
	Op          string     `json:"op,omitempty"`
	OK          bool       `json:"ok"`
	Error       string     `json:"error,omitempty"`
	Canceled    bool       `json:"canceled,omitempty"`
	Conflict    bool       `json:"conflict,omitempty"`
	ExistingDir bool       `json:"existingDir,omitempty"`
	Skipped     bool       `json:"skipped,omitempty"`
	Path        string     `json:"path,omitempty"`
	Parent      string     `json:"parent,omitempty"`
	Platform    string     `json:"platform,omitempty"`
	Locations   []Location `json:"locations,omitempty"`
	Entries     []Entry    `json:"entries,omitempty"`
	Truncated   bool       `json:"truncated,omitempty"`
	ID          uint32     `json:"id,omitempty"`
	FinalPath   string     `json:"finalPath,omitempty"`
	FinalName   string     `json:"finalName,omitempty"`
	Size        int64      `json:"size,omitempty"`
	ModTime     int64      `json:"modTime,omitempty"`
	SHA256      string     `json:"sha256,omitempty"`
	Manifest    *Manifest  `json:"manifest,omitempty"`
}

// ManifestFile is one regular file discovered below a selected remote path.
// Rel is slash-separated and starts with the selected root name.
type ManifestFile struct {
	Rel     string `json:"rel"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"modTime,omitempty"`
}

// Manifest describes a recursively scanned remote file or folder. Dir is the
// absolute parent directory of the selected root and Rel values are validated
// slash-separated paths below Dir.
type Manifest struct {
	Dir          string         `json:"dir"`
	Base         string         `json:"base"`
	IsDir        bool           `json:"isDir,omitempty"`
	Files        []ManifestFile `json:"files,omitempty"`
	Dirs         []string       `json:"dirs,omitempty"`
	SkippedLinks int            `json:"skippedLinks,omitempty"`
	Errors       []string       `json:"errors,omitempty"`
}

// TransportError marks a connection or framing failure that invalidates the
// authenticated file-transfer session.
type TransportError struct{ Err error }

func (e *TransportError) Error() string {
	if e.Err == nil {
		return "文件传输连接已中断"
	}
	return "文件传输连接已中断：" + e.Err.Error()
}

func (e *TransportError) Unwrap() error { return e.Err }

func transportErr(err error) error {
	if err == nil {
		return nil
	}
	var te *TransportError
	if errors.As(err, &te) {
		return err
	}
	return &TransportError{Err: err}
}

// RemoteError is an application-level failure reported by the remote host.
type RemoteError struct{ Msg string }

func (e *RemoteError) Error() string {
	if e.Msg == "" {
		return "文件传输请求失败"
	}
	return e.Msg
}

// Conn carries length-prefixed binary frames over the authenticated TLS
// connection. Frames are written atomically by a single writer at a time.
type Conn struct {
	r  *bufio.Reader
	w  io.Writer
	mu sync.Mutex
}

func NewConn(r *bufio.Reader, w io.Writer) *Conn {
	return &Conn{r: r, w: w}
}

func (c *Conn) writeFrame(kind byte, body []byte) error {
	if len(body) > maxFrameSize {
		return errors.New("文件帧过大")
	}
	var hdr [5]byte
	hdr[0] = kind
	binary.BigEndian.PutUint32(hdr[1:], uint32(len(body)))
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, err := c.w.Write(hdr[:]); err != nil {
		return transportErr(err)
	}
	if _, err := c.w.Write(body); err != nil {
		return transportErr(err)
	}
	return nil
}

func (c *Conn) readFrame() (byte, []byte, error) {
	var hdr [5]byte
	if _, err := io.ReadFull(c.r, hdr[:]); err != nil {
		return 0, nil, transportErr(err)
	}
	n := int(binary.BigEndian.Uint32(hdr[1:]))
	if n < 0 || n > maxFrameSize {
		return 0, nil, &TransportError{Err: fmt.Errorf("文件帧长度无效 (%d)", n)}
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(c.r, body); err != nil {
		return 0, nil, transportErr(err)
	}
	return hdr[0], body, nil
}

func (c *Conn) writeJSON(kind byte, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.writeFrame(kind, body)
}

func (c *Conn) WriteRequest(req Request) error {
	return c.writeJSON(FrameRequest, req)
}

func (c *Conn) WriteResponse(resp Response) error {
	return c.writeJSON(FrameResponse, resp)
}

func (c *Conn) ReadRequest() (Request, error) {
	kind, body, err := c.readFrame()
	if err != nil {
		return Request{}, err
	}
	if kind != FrameRequest {
		return Request{}, &TransportError{Err: errors.New("文件协议请求无效")}
	}
	var req Request
	if err := json.Unmarshal(body, &req); err != nil || req.Op == "" {
		return Request{}, &TransportError{Err: errors.New("文件协议请求无效")}
	}
	return req, nil
}

func (c *Conn) ReadResponse() (Response, error) {
	kind, body, err := c.readFrame()
	if err != nil {
		return Response{}, err
	}
	if kind != FrameResponse {
		return Response{}, &TransportError{Err: errors.New("文件协议响应无效")}
	}
	var resp Response
	if err := json.Unmarshal(body, &resp); err != nil {
		return Response{}, &TransportError{Err: errors.New("文件协议响应无效")}
	}
	return resp, nil
}

func (c *Conn) WriteData(id uint32, offset uint64, data []byte) error {
	if len(data) == 0 || len(data) > DownloadChunkSize {
		return errors.New("文件数据块长度无效")
	}
	body := make([]byte, 12+len(data))
	binary.BigEndian.PutUint32(body[0:4], id)
	binary.BigEndian.PutUint64(body[4:12], offset)
	copy(body[12:], data)
	return c.writeFrame(FrameData, body)
}

func (c *Conn) WriteCancel(id uint32) error {
	var body [4]byte
	binary.BigEndian.PutUint32(body[:], id)
	return c.writeFrame(FrameCancel, body[:])
}
