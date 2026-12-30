//go:build linux && !android

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"os"
	"os/signal"
	"syscall"

	"hppet/internal/core"
)

// installSignalCleanup stops the managed EasyTier kernel before the app exits
// on desktop session logout or SIGTERM, avoiding orphaned TUN/RPC processes.
func installSignalCleanup(engine *core.Engine) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	go func() {
		<-ch
		engine.Stop("应用退出")
		os.Exit(0)
	}()
}
