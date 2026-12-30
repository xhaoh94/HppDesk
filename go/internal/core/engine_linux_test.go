//go:build linux && !android

// SPDX-License-Identifier: AGPL-3.0-only
package core

import "testing"

func TestIsHppetKernelArgs(t *testing.T) {
	valid := [][]string{
		{"/opt/hppet/easytier-core", "--network-name", "x", "--rpc-portal", kernelRPCPortal},
		{"easytier-core", "--rpc-portal=" + kernelRPCPortal},
	}
	for _, args := range valid {
		if !isHppetKernelArgs(args) {
			t.Fatalf("expected hppet kernel args: %v", args)
		}
	}
	invalid := [][]string{
		{"easytier-core", "--rpc-portal", "127.0.0.1:15889"},
		{"easytier-core", "--network-name", "x"},
		{},
	}
	for _, args := range invalid {
		if isHppetKernelArgs(args) {
			t.Fatalf("unexpected hppet kernel args: %v", args)
		}
	}
}
