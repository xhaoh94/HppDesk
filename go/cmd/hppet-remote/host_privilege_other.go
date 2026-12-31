//go:build !(windows && amd64 && cgo)

// SPDX-License-Identifier: AGPL-3.0-only
package main

import "errors"

func privilegedHost() bool { return false }

func sendHostSAS() error { return errors.New("此平台不支持发送 Ctrl+Alt+Del") }
