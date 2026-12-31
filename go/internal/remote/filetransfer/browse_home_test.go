// SPDX-License-Identifier: AGPL-3.0-only

package filetransfer

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBrowseWithHome(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "Desktop"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "hello.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	res, err := BrowseWithHome("", root)
	if err != nil {
		t.Fatal(err)
	}
	if res.Path != filepath.Clean(root) {
		t.Fatalf("path = %q", res.Path)
	}
	foundDesktop := false
	for _, loc := range res.Locations {
		if loc.Name == "桌面" && loc.Path == filepath.Join(root, "Desktop") {
			foundDesktop = true
		}
	}
	if !foundDesktop {
		t.Fatalf("locations = %+v", res.Locations)
	}
}
