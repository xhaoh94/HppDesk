//go:build !(windows && amd64 && cgo)

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"bufio"
	"context"
	"io"

	"hppet/internal/remote/filetransfer"
)

func serveHostFiles(ctx context.Context, r *bufio.Reader, w io.Writer) error {
	return filetransfer.Serve(ctx, r, w)
}
