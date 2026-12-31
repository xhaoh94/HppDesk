//go:build windows && amd64 && cgo

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"os"

	"hppet/internal/remotesvc"
)

// maybeRunService handles the SCM entry point before worker mode parsing.
func maybeRunService() bool {
	if len(os.Args) != 2 || os.Args[1] != "--service" {
		return false
	}
	_ = remotesvc.RunService()
	return true
}
