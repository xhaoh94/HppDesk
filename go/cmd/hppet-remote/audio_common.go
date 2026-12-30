//go:build amd64 && cgo && (windows || (linux && !android && hppet_remote))

// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"errors"
	"time"

	"hppet/internal/remote/audio"
)

const (
	audioOpcode       = audio.Opcode
	audioPollInterval = 10 * time.Millisecond
)

// audioOutput is a platform AudioTrack / waveOut / paplay sink.
type audioOutput interface {
	WritePCM(pcm []int16) error
	Close() error
}

// hostAudioPump drains the native capture backend, resamples/encodes PCM and
// sends the resulting ADPCM packets over the host's DataChannel.
type hostAudioPump struct {
	enc *audio.Encoder
	buf []int16
}

func newHostAudioPump() *hostAudioPump {
	return &hostAudioPump{
		enc: audio.NewEncoder(),
		// 65536 int16 = 0.68 s of 48 kHz stereo, enough for one large WASAPI read.
		buf: make([]int16, 65536),
	}
}

func (h *hostAudioPump) pump(m *media) error {
	for {
		n, err := m.readAudio(h.buf)
		if err != nil {
			return err
		}
		if n <= 0 {
			return nil
		}
		if n > len(h.buf) {
			n = len(h.buf)
		}
		h.enc.Feed48k(h.buf[:n], func(pkt []byte) {
			m.sendHostData(pkt)
		})
	}
}

func decodeViewerAudioPacket(data []byte) ([]int16, error) {
	if len(data) == 0 || data[0] != audio.Opcode {
		return nil, errors.New("不是音频数据包")
	}
	return audio.Decode(data)
}
