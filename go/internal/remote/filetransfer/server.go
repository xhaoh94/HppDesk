// SPDX-License-Identifier: AGPL-3.0-only

package filetransfer

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

type fileServer struct {
	conn *Conn
	seq  uint32
}

// Serve handles one authenticated file-transfer session until the peer closes
// the connection or ctx is canceled.
func Serve(ctx context.Context, r *bufio.Reader, w io.Writer) error {
	s := &fileServer{conn: NewConn(r, w)}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		req, err := s.conn.ReadRequest()
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return nil
			}
			return err
		}
		if err := s.handle(ctx, req); err != nil {
			return err
		}
	}
}

func (s *fileServer) handle(ctx context.Context, req Request) error {
	switch req.Op {
	case "list":
		br, err := Browse(req.Path)
		if err != nil {
			return s.conn.WriteResponse(Response{Op: "list", Error: err.Error()})
		}
		return s.conn.WriteResponse(Response{
			Op: "list", OK: true, Path: br.Path, Parent: br.Parent, Platform: br.Platform,
			Locations: br.Locations, Entries: br.Entries, Truncated: br.Truncated,
		})
	case "newdir":
		path, err := newDirectory(req.Path, req.Name)
		if err != nil {
			return s.conn.WriteResponse(Response{Op: "newdir", Error: err.Error()})
		}
		return s.conn.WriteResponse(Response{Op: "newdir", OK: true, Path: path})
	case "mkdir":
		if err := EnsureDir(req.Dir, req.Rel); err != nil {
			return s.conn.WriteResponse(Response{Op: "mkdir", Error: err.Error()})
		}
		return s.conn.WriteResponse(Response{Op: "mkdir", OK: true})
	case "upload_begin":
		return s.uploadBegin(ctx, req)
	default:
		return s.conn.WriteResponse(Response{Op: req.Op, Error: "不支持的文件传输操作"})
	}
}

func newDirectory(parent, name string) (string, error) {
	parent = filepath.Clean(parent)
	if !filepath.IsAbs(parent) {
		return "", errors.New("目标目录必须是绝对路径")
	}
	if !ValidComponent(name) {
		return "", errors.New("文件夹名称无效")
	}
	st, err := os.Stat(parent)
	if err != nil {
		return "", friendlyPathError(err)
	}
	if !st.IsDir() {
		return "", errors.New("目标路径不是目录")
	}
	target := filepath.Join(parent, name)
	if _, err := os.Lstat(target); err == nil {
		return "", errors.New("同名文件或文件夹已存在")
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", friendlyPathError(err)
	}
	if err := os.Mkdir(target, 0755); err != nil {
		return "", writePathError(err)
	}
	return target, nil
}

func (s *fileServer) uploadBegin(ctx context.Context, req Request) error {
	if req.Size < 0 || req.Size > 1<<42 {
		return s.conn.WriteResponse(Response{Op: "upload_result", Error: "文件大小无效"})
	}
	base := filepath.Clean(req.Dir)
	st, err := os.Stat(base)
	if err != nil {
		return s.conn.WriteResponse(Response{Op: "upload_result", Error: friendlyPathError(err).Error()})
	}
	if !st.IsDir() {
		return s.conn.WriteResponse(Response{Op: "upload_result", Error: "目标路径不是目录"})
	}
	final, rel, err := JoinInside(base, req.Rel)
	if err != nil {
		return s.conn.WriteResponse(Response{Op: "upload_result", Error: err.Error()})
	}
	if err = EnsureParent(base, rel); err != nil {
		return s.conn.WriteResponse(Response{Op: "upload_result", Error: err.Error()})
	}
	conflict := req.Conflict
	if conflict == "" {
		conflict = "ask"
	}
	if conflict != "ask" && conflict != "overwrite" && conflict != "skip" && conflict != "rename" {
		return s.conn.WriteResponse(Response{Op: "upload_result", Error: "重名处理方式无效"})
	}
	existing, statErr := os.Lstat(final)
	exists := statErr == nil
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return s.conn.WriteResponse(Response{Op: "upload_result", Error: friendlyPathError(statErr).Error()})
	}
	switch {
	case exists && conflict == "ask":
		return s.conn.WriteResponse(Response{
			Op: "upload_result", Conflict: true, ExistingDir: existing.IsDir(),
			Error: "目标位置已存在同名文件",
		})
	case exists && conflict == "skip":
		return s.conn.WriteResponse(Response{Op: "upload_result", OK: true, Skipped: true, FinalPath: final, FinalName: filepath.Base(final)})
	case exists && conflict == "rename":
		final, err = uniqueTarget(final)
		if err != nil {
			return s.conn.WriteResponse(Response{Op: "upload_result", Error: err.Error()})
		}
	case exists && existing.IsDir():
		return s.conn.WriteResponse(Response{Op: "upload_result", Error: "目标位置存在同名文件夹"})
	}
	if existing != nil && !existing.IsDir() && existing.Mode()&os.ModeSymlink != 0 && conflict == "overwrite" {
		// os.Rename replaces the link itself on Unix and Windows.
	}
	tmp, err := os.CreateTemp(filepath.Dir(final), ".hppet-part-*")
	if err != nil {
		return s.conn.WriteResponse(Response{Op: "upload_result", Error: writePathError(err).Error()})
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
	s.seq++
	if s.seq == 0 {
		s.seq++
	}
	id := s.seq
	if err = s.conn.WriteResponse(Response{
		Op: "upload_result", OK: true, ID: id, FinalPath: final, FinalName: filepath.Base(final),
	}); err != nil {
		return err
	}
	h := sha256.New()
	var received, expected int64
	expected = req.Size
	var failErr error
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		kind, body, err := s.conn.readFrame()
		if err != nil {
			return err
		}
		switch kind {
		case FrameData:
			if len(body) < 12 {
				return errors.New("上传数据帧无效")
			}
			frameID := binary.BigEndian.Uint32(body[0:4])
			offset := binary.BigEndian.Uint64(body[4:12])
			chunk := body[12:]
			if frameID != id || offset != uint64(received) || len(chunk) == 0 || received+int64(len(chunk)) > expected {
				return errors.New("上传数据块顺序无效")
			}
			if failErr == nil {
				if _, err = tmp.Write(chunk); err != nil {
					failErr = writePathError(err)
				} else {
					_, _ = h.Write(chunk)
				}
			}
			received += int64(len(chunk))
		case FrameRequest:
			var commit Request
			if json.Unmarshal(body, &commit) != nil || commit.Op != "upload_commit" || commit.ID != id {
				return errors.New("上传结束帧无效")
			}
			if failErr != nil {
				return s.conn.WriteResponse(Response{Op: "upload_result", Error: failErr.Error()})
			}
			if received != expected || commit.Size != expected {
				return s.conn.WriteResponse(Response{Op: "upload_result", Error: "文件传输不完整"})
			}
			if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), commit.SHA256) {
				return s.conn.WriteResponse(Response{Op: "upload_result", Error: "文件校验失败，已丢弃"})
			}
			if err = tmp.Close(); err != nil {
				tmp = nil
				return s.conn.WriteResponse(Response{Op: "upload_result", Error: writePathError(err).Error()})
			}
			tmp = nil
			if req.ModTime > 0 {
				t := time.Unix(req.ModTime, 0)
				_ = os.Chtimes(tmpName, t, t)
			}
			if err = os.Rename(tmpName, final); err != nil {
				return s.conn.WriteResponse(Response{Op: "upload_result", Error: writePathError(err).Error()})
			}
			tmpName = ""
			return s.conn.WriteResponse(Response{
				Op: "upload_result", OK: true, ID: id, FinalPath: final, FinalName: filepath.Base(final),
			})
		case FrameCancel:
			if len(body) >= 4 {
				frameID := binary.BigEndian.Uint32(body[0:4])
				if frameID != id {
					return errors.New("取消帧无效")
				}
			}
			return s.conn.WriteResponse(Response{Op: "upload_result", Canceled: true, Error: "已取消"})
		default:
			return errors.New("上传帧类型无效")
		}
	}
}

func uniqueTarget(path string) (string, error) {
	dir, file := filepath.Split(path)
	ext := filepath.Ext(file)
	base := strings.TrimSuffix(file, ext)
	if base == "" {
		base, ext = file, ""
	}
	for i := 1; i < 10000; i++ {
		suffix := fmt.Sprintf(" (%d)%s", i, ext)
		name := truncateUTF8(base, 240-len(suffix))
		name = strings.TrimRight(name, " .")
		if name == "" {
			continue
		}
		candidate := filepath.Join(dir, name+suffix)
		if _, err := os.Lstat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate, nil
		} else if err != nil {
			return "", friendlyPathError(err)
		}
	}
	return "", errors.New("无法生成不重复的文件名")
}

func truncateUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(s) <= maxBytes {
		return s
	}
	s = s[:maxBytes]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

func writePathError(err error) error {
	if errors.Is(err, os.ErrPermission) {
		return errors.New("没有写入权限")
	}
	if errors.Is(err, os.ErrExist) {
		return errors.New("目标位置已存在同名文件")
	}
	return errors.New("写入失败：" + err.Error())
}
