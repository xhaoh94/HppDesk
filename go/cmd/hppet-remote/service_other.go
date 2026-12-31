//go:build !(windows && amd64 && cgo)

// SPDX-License-Identifier: AGPL-3.0-only
package main

func maybeRunService() bool { return false }
