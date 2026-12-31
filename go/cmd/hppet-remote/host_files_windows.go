//go:build windows && amd64 && cgo

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"bufio"
	"context"
	"errors"
	"io"

	"hppet/internal/remote/filetransfer"
)

func serveHostFiles(ctx context.Context, r *bufio.Reader, w io.Writer) error {
	if !windowsSystemWorker() {
		return filetransfer.Serve(ctx, r, w)
	}
	home, err := sessionUserHome()
	if err != nil {
		return err
	}
	revert, err := impersonateActiveUser()
	if err != nil {
		return errors.New("无法以当前登录用户执行文件传输：" + err.Error())
	}
	defer revert()
	return filetransfer.ServeWithHome(ctx, r, w, home)
}
