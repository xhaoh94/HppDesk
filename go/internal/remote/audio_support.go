// SPDX-License-Identifier: AGPL-3.0-only
package remote

import (
	"os/exec"
	"runtime"
)

// AudioHostSupported reports whether this platform build can capture system
// audio for a remote session. Linux uses the PulseAudio/PipeWire-pulse `parec`
// utility; Windows uses the native WASAPI loopback helper in hppet-media.dll.
func AudioHostSupported() bool {
	switch runtime.GOOS {
	case "windows":
		return true
	case "linux":
		_, err := exec.LookPath("parec")
		return err == nil
	default:
		return false
	}
}
