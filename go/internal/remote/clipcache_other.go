//go:build !windows

// SPDX-License-Identifier: AGPL-3.0-only

package remote

import "os"

func clipCacheDir() (string, error) { return os.UserCacheDir() }
