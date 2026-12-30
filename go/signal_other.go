//go:build !linux || android

// SPDX-License-Identifier: AGPL-3.0-only
package main

import "hppet/internal/core"

func installSignalCleanup(*core.Engine) {}
