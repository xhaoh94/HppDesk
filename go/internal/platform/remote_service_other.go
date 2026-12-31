//go:build !windows

// SPDX-License-Identifier: AGPL-3.0-only

package platform

import "errors"

// RemoteServiceStatus reports whether the Windows high-privilege remote
// service is installed and running. Other platforms have no such service.
func RemoteServiceStatus() (installed, running bool) { return false, false }

// RemoteServiceAvailable reports whether the Windows high-privilege remote
// service is currently running.
func RemoteServiceAvailable() bool { return false }

// EnsureRemoteServiceEnabled is a no-op on platforms without the Windows
// high-privilege remote service.
func EnsureRemoteServiceEnabled() error { return nil }

// SetRemoteServiceEnabled installs/starts or stops/removes the Windows
// high-privilege remote service. It is unavailable on other platforms.
func SetRemoteServiceEnabled(bool) error { return errRemoteServiceUnsupported }

// HandleRemoteServiceMaintenance handles installer maintenance commands.
func HandleRemoteServiceMaintenance(string) bool { return false }

var errRemoteServiceUnsupported = errors.New("此平台不支持高权限远程服务")
