// SPDX-License-Identifier: AGPL-3.0-only

// Package audio implements the compact system-audio stream carried over the
// remote desktop data channel. Audio is captured at 48 kHz stereo, downsampled
// to 24 kHz and encoded as IMA ADPCM (20 ms packets). Each packet carries its
// per-channel predictor state so a dropped or late packet cannot desynchronise
// the decoder.
package audio

import (
	"encoding/binary"
	"errors"
)

const (
	// Opcode is the host-to-viewer DataChannel message type for audio packets.
	// Cursor messages use 0x10/0x11, viewer input messages use 0x00-0x09.
	Opcode byte = 0x20
	// Version is the packet header version.
	Version byte = 1

	// CaptureRate is the PCM rate produced by host capture backends.
	CaptureRate = 48000
	// SampleRate is the PCM rate carried in audio packets and played locally.
	SampleRate = 24000
	// Channels is the fixed stereo layout.
	Channels = 2
	// FrameSamples is 20 ms at SampleRate.
	FrameSamples = SampleRate / 50
	// PacketSize is the complete DataChannel binary message size.
	PacketSize = headerSize + FrameSamples*Channels/2
	// MaxPacketSize is the upper bound accepted by the Android receiver pipe.
	MaxPacketSize = PacketSize

	headerSize = 2 + Channels*4
)

// ErrInvalidPacket is returned for malformed audio packets.
var ErrInvalidPacket = errors.New("无效的音频数据包")

var stepTable = [89]int{
	7, 8, 9, 10, 11, 12, 13, 14, 16, 17, 19, 21, 23, 25, 28, 31,
	34, 37, 41, 45, 50, 55, 60, 66, 73, 80, 88, 97, 107, 118, 130,
	143, 157, 173, 190, 209, 230, 253, 279, 307, 337, 371, 408, 449,
	494, 544, 598, 658, 724, 796, 876, 963, 1060, 1166, 1282, 1411,
	1552, 1707, 1878, 2066, 2272, 2499, 2749, 3024, 3327, 3660, 4026,
	4428, 4871, 5358, 5894, 6484, 7132, 7845, 8630, 9493, 10442, 11487,
	12635, 13899, 15289, 16818, 18500, 20350, 22385, 24623, 27086, 29794,
	32767,
}

var indexTable = [8]int{-1, -1, -1, -1, 2, 4, 6, 8}

type channelState struct {
	predictor int16
	index     int
}

// Encoder converts 48 kHz stereo int16 PCM into 20 ms ADPCM packets.
type Encoder struct {
	state  [Channels]channelState
	carry  []int16 // leftover 48 kHz stereo frame
	acc    []int16 // accumulated 24 kHz stereo samples
	packet []byte
}

// NewEncoder returns a fresh encoder.
func NewEncoder() *Encoder {
	return &Encoder{
		carry:  make([]int16, 0, Channels),
		acc:    make([]int16, 0, FrameSamples*Channels*2),
		packet: make([]byte, PacketSize),
	}
}

// Feed48k consumes interleaved 48 kHz stereo int16 samples and calls emit for
// every complete 20 ms packet. emit may be nil to discard output.
func (e *Encoder) Feed48k(pcm []int16, emit func([]byte)) {
	if len(pcm) == 0 {
		return
	}
	// Keep only whole stereo frames; capture backends always return aligned data.
	if rem := len(pcm) % Channels; rem != 0 {
		pcm = pcm[:len(pcm)-rem]
	}
	if len(e.carry) > 0 {
		// Combine a leftover frame with the first frame of this call.
		if len(pcm) < Channels {
			e.carry = append(e.carry, pcm...)
			return
		}
		a := e.carry
		for ch := 0; ch < Channels; ch++ {
			e.acc = append(e.acc, int16((int32(a[ch])+int32(pcm[ch]))/2))
		}
		e.carry = e.carry[:0]
		pcm = pcm[Channels:]
	}
	for len(pcm) >= Channels*2 {
		for ch := 0; ch < Channels; ch++ {
			e.acc = append(e.acc, int16((int32(pcm[ch])+int32(pcm[Channels+ch]))/2))
		}
		pcm = pcm[Channels*2:]
	}
	if len(pcm) == Channels {
		e.carry = append(e.carry[:0], pcm...)
	}
	frameLen := FrameSamples * Channels
	for len(e.acc) >= frameLen {
		e.encodeFrame(e.acc[:frameLen], e.packet)
		if emit != nil {
			pkt := make([]byte, PacketSize)
			copy(pkt, e.packet)
			emit(pkt)
		}
		n := copy(e.acc, e.acc[frameLen:])
		e.acc = e.acc[:n]
	}
}

func (e *Encoder) encodeFrame(pcm []int16, out []byte) {
	out[0] = Opcode
	out[1] = Version
	for ch := 0; ch < Channels; ch++ {
		state := &e.state[ch]
		off := 2 + ch*4
		binary.LittleEndian.PutUint16(out[off:], uint16(state.predictor))
		binary.LittleEndian.PutUint16(out[off+2:], uint16(state.index))
		payload := out[headerSize+ch*(FrameSamples/2):]
		for i := 0; i < FrameSamples; i += 2 {
			lo := encodeSample(state, pcm[i*Channels+ch])
			hi := encodeSample(state, pcm[(i+1)*Channels+ch])
			payload[i/2] = lo | hi<<4
		}
	}
}

func encodeSample(state *channelState, sample int16) byte {
	step := stepTable[state.index]
	diff := int(sample) - int(state.predictor)
	nibble := byte(0)
	if diff < 0 {
		nibble = 8
		diff = -diff
	}
	if diff >= step {
		nibble |= 4
		diff -= step
	}
	if diff >= step/2 {
		nibble |= 2
		diff -= step / 2
	}
	if diff >= step/4 {
		nibble |= 1
	}
	vpdiff := step >> 3
	if nibble&4 != 0 {
		vpdiff += step
	}
	if nibble&2 != 0 {
		vpdiff += step >> 1
	}
	if nibble&1 != 0 {
		vpdiff += step >> 2
	}
	value := int(state.predictor)
	if nibble&8 != 0 {
		value -= vpdiff
	} else {
		value += vpdiff
	}
	if value > 32767 {
		value = 32767
	} else if value < -32768 {
		value = -32768
	}
	state.predictor = int16(value)
	state.index += indexTable[nibble&7]
	if state.index < 0 {
		state.index = 0
	} else if state.index > 88 {
		state.index = 88
	}
	return nibble
}

// Decode converts one complete packet into interleaved 24 kHz stereo int16 PCM.
// The result has FrameSamples*Channels samples.
func Decode(data []byte) ([]int16, error) {
	if len(data) != PacketSize || data[0] != Opcode || data[1] != Version {
		return nil, ErrInvalidPacket
	}
	pcm := make([]int16, FrameSamples*Channels)
	for ch := 0; ch < Channels; ch++ {
		off := 2 + ch*4
		predictor := int16(binary.LittleEndian.Uint16(data[off:]))
		index := int(binary.LittleEndian.Uint16(data[off+2:]))
		if index > 88 {
			return nil, ErrInvalidPacket
		}
		payload := data[headerSize+ch*(FrameSamples/2):]
		for i := 0; i < FrameSamples; i++ {
			b := payload[i/2]
			nibble := b & 0x0f
			if i%2 == 1 {
				nibble = b >> 4
			}
			step := stepTable[index]
			diff := step >> 3
			if nibble&4 != 0 {
				diff += step
			}
			if nibble&2 != 0 {
				diff += step >> 1
			}
			if nibble&1 != 0 {
				diff += step >> 2
			}
			value := int(predictor)
			if nibble&8 != 0 {
				value -= diff
			} else {
				value += diff
			}
			if value > 32767 {
				value = 32767
			} else if value < -32768 {
				value = -32768
			}
			predictor = int16(value)
			index += indexTable[nibble&7]
			if index < 0 {
				index = 0
			} else if index > 88 {
				index = 88
			}
			pcm[i*Channels+ch] = predictor
		}
	}
	return pcm, nil
}

// PCM16Bytes converts interleaved int16 PCM to little-endian bytes.
func PCM16Bytes(pcm []int16) []byte {
	out := make([]byte, len(pcm)*2)
	for i, sample := range pcm {
		binary.LittleEndian.PutUint16(out[i*2:], uint16(sample))
	}
	return out
}
