// Package video decodes H.264 and HEVC access units with the platform's
// hardware decoder (VideoToolbox on Apple devices, MediaCodec on Android), for macOS Screen
// Sharing's high-performance mode and RDP's H.264 graphics.
package video

import "errors"

// Codec is a video compression format.
type Codec int

const (
	H264 Codec = iota
	HEVC
)

func (c Codec) String() string {
	if c == HEVC {
		return "HEVC"
	}
	return "H.264"
}

// Frame is one decoded picture in BGRA. Pix holds its rows when the decoder
// gives CPU frames, and is only valid during the callback that receives it.
// Buffer (a CVPixelBuffer) and Surface (its IOSurface) let a renderer draw
// the picture without copying it; RetainBuffer keeps them valid after the
// callback, until ReleaseBuffer.
type Frame struct {
	W, H    int
	Stride  int
	Pix     []byte
	Buffer  uintptr
	Surface uintptr
}

// ErrUnsupported means this platform has no decoder.
var ErrUnsupported = errors.New("video: no hardware decoder on this platform")

// DecoderStatus distinguishes an observed software decoder from an unknown
// hardware state. Codec names or IOSurface output alone do not prove hardware use.
type DecoderStatus struct {
	Codec         string
	Backend       string
	Name          string
	HardwareKnown bool
	Hardware      bool
	Error         string
}

// NALType returns the type of a NAL unit (without start code).
func NALType(c Codec, nal []byte) int {
	if len(nal) == 0 {
		return -1
	}
	if c == HEVC {
		return int(nal[0]>>1) & 0x3f
	}
	return int(nal[0]) & 0x1f
}

// IsParameterSet reports whether nal is an SPS, PPS or (HEVC) VPS.
func IsParameterSet(c Codec, nal []byte) bool {
	t := NALType(c, nal)
	if c == HEVC {
		return t >= 32 && t <= 34 // VPS, SPS, PPS
	}
	return t == 7 || t == 8
}

// SplitAnnexB splits a byte stream at 3- and 4-byte start codes.
func SplitAnnexB(b []byte) [][]byte {
	var nals [][]byte
	start := -1
	for i := 0; i+2 < len(b); {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 {
			if start >= 0 {
				end := i
				if end > start && b[end-1] == 0 {
					end--
				}
				nals = append(nals, b[start:end])
			}
			i += 3
			start = i
			continue
		}
		i++
	}
	if start >= 0 && start < len(b) {
		nals = append(nals, b[start:])
	}
	return nals
}
