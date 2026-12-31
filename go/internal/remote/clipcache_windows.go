//go:build windows

// SPDX-License-Identifier: AGPL-3.0-only

package remote

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// clipCacheDir stores received clipboard files inside the interactive user's
// profile even when the host worker runs as SYSTEM. The local clipboard file
// list must remain readable by the logged-in user's desktop.
func clipCacheDir() (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err == nil && user.User.Sid != nil && user.User.Sid.IsWellKnown(windows.WinLocalSystemSid) {
		session := windows.WTSGetActiveConsoleSessionId()
		if session != 0xFFFFFFFF {
			var token windows.Token
			if err := windows.WTSQueryUserToken(session, &token); err == nil {
				defer token.Close()
				if path, pathErr := token.KnownFolderPath(windows.FOLDERID_LocalAppData, 0); pathErr == nil && path != "" {
					return path, nil
				}
			}
		}
		return "", errors.New("无法确定当前用户缓存目录")
	}
	return os.UserCacheDir()
}
