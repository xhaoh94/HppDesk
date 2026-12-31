//go:build windows

// SPDX-License-Identifier: AGPL-3.0-only

package platform

import (
	"path/filepath"
	"testing"
)

func TestRemoteServiceBinaryPath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ProgramData", dir)
	got, err := remoteServiceBinaryPath()
	if err != nil {
		t.Fatal(err)
	}
	if got != filepath.Join(dir, "hppdesk", "hppet-remote.exe") {
		t.Fatalf("service path = %q", got)
	}
}
