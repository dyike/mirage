package audio

import (
	"encoding/binary"
	"fmt"
	"io"
	"sync"
)

const (
	pcmOutputRate  = 48000
	pcmFrameBytes  = 4                                  // stereo signed 16-bit
	pcmBlockBytes  = pcmOutputRate * pcmFrameBytes / 50 // 20 ms
	pcmQueueBlocks = 10                                 // bound network jitter to 200 ms
	pcmFadeFrames  = pcmOutputRate * 3 / 1000           // 3 ms de-click ramp
)

// pcmResampler keeps its phase across RDP packets. The shared output device
// stays at 48 kHz stereo even when a server changes its negotiated format.
type pcmResampler struct {
	rate, channels int
	previous       [2]int32
	phase          int
	havePrevious   bool
}

func (r *pcmResampler) convert(pcm []byte) ([]byte, error) {
	frameBytes := r.channels * 2
	if len(pcm)%frameBytes != 0 {
		return nil, fmt.Errorf("audio: incomplete %d-channel PCM frame", r.channels)
	}
	// The stream copies into its own queue. Native stereo needs no
	// interpolation or intermediate allocation.
	if r.rate == pcmOutputRate && r.channels == 2 {
		return pcm, nil
	}
	out := make([]byte, 0, (len(pcm)/frameBytes*pcmOutputRate/r.rate+1)*pcmFrameBytes)
	appendFrame := func(v [2]int32) {
		for _, sample := range v {
			out = binary.LittleEndian.AppendUint16(out, uint16(int16(sample)))
		}
	}
	for len(pcm) > 0 {
		sample := [2]int32{int32(int16(binary.LittleEndian.Uint16(pcm))), 0}
		sample[1] = sample[0]
		if r.channels == 2 {
			sample[1] = int32(int16(binary.LittleEndian.Uint16(pcm[2:])))
		}
		pcm = pcm[frameBytes:]
		if !r.havePrevious {
			r.previous, r.havePrevious, r.phase = sample, true, r.rate
			appendFrame(sample)
			continue
		}
		for r.phase <= pcmOutputRate {
			var interpolated [2]int32
			for ch := range interpolated {
				interpolated[ch] = int32((int64(r.previous[ch])*int64(pcmOutputRate-r.phase) + int64(sample[ch])*int64(r.phase)) / pcmOutputRate)
			}
			appendFrame(interpolated)
			r.phase += r.rate
		}
		r.phase -= pcmOutputRate
		r.previous = sample
	}
	return out, nil
}

// pcmStream never waits for the network in the audio callback. Underruns
// produce silence without EOF, so later packets resume on the same player.
// A slow device drops the oldest blocks instead of accumulating stale sound.
// In network-buffered mode (declick/preroll), underruns ramp smoothly to zero
// and re-prime an adaptive jitter cushion before fading back in, preventing
// audible clicks/pops across TCP video bursts.
type pcmStream struct {
	mu                                      sync.Mutex
	blocks                                  [pcmQueueBlocks][]byte
	head, count, offset                     int
	bufferedBytes                           int
	primeBytes, primeStep, primeLimit       int
	primed                                  bool
	declick                                 bool
	needFadeIn                              bool
	fadeInFrame                             int
	lastSample                              [2]int16
	closed                                  bool
	enqueued, completed, dropped, underruns int64
}

func (s *pcmStream) configureNetworkBuffer() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.declick = true
	s.primeBytes = 3 * pcmBlockBytes // 60 ms initial jitter cushion
	s.primeStep = 2 * pcmBlockBytes  // +40 ms after each underrun
	s.primeLimit = 8 * pcmBlockBytes // 160 ms ceiling (below 200 ms queue)
	s.primed = false
	s.needFadeIn = true
	s.fadeInFrame = 0
}

func (s *pcmStream) push(pcm []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	for len(pcm) > 0 {
		n := min(len(pcm), pcmBlockBytes)
		if s.count == len(s.blocks) {
			droppedLen := len(s.blocks[s.head]) - s.offset
			s.bufferedBytes -= droppedLen
			s.blocks[s.head] = nil
			s.head = (s.head + 1) % len(s.blocks)
			s.count--
			s.offset = 0
			s.dropped++
			if s.declick {
				s.needFadeIn = true
				s.fadeInFrame = 0
			}
		}
		tail := (s.head + s.count) % len(s.blocks)
		s.blocks[tail] = append([]byte(nil), pcm[:n]...)
		s.count++
		s.bufferedBytes += n
		s.enqueued++
		pcm = pcm[n:]
	}
	if s.primeBytes > 0 && !s.primed && s.bufferedBytes >= s.primeBytes {
		s.primed = true
		if s.declick {
			s.needFadeIn = true
			s.fadeInFrame = 0
		}
	}
}

func (s *pcmStream) Read(dst []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, io.EOF
	}
	if s.primeBytes > 0 && !s.primed {
		s.fadeOutSilence(dst)
		return len(dst), nil
	}
	read := 0
	for read < len(dst) && s.count > 0 {
		block := s.blocks[s.head]
		n := copy(dst[read:], block[s.offset:])
		read += n
		s.offset += n
		s.bufferedBytes -= n
		if s.offset == len(block) {
			s.blocks[s.head] = nil
			s.head = (s.head + 1) % len(s.blocks)
			s.offset = 0
			s.count--
			s.completed++
		}
	}
	if s.declick && read > 0 {
		if s.needFadeIn {
			frames := read / pcmFrameBytes
			for i := 0; i < frames && s.fadeInFrame < pcmFadeFrames; i++ {
				off := i * pcmFrameBytes
				l := int32(int16(binary.LittleEndian.Uint16(dst[off:])))
				r := int32(int16(binary.LittleEndian.Uint16(dst[off+2:])))
				l = l * int32(s.fadeInFrame) / pcmFadeFrames
				r = r * int32(s.fadeInFrame) / pcmFadeFrames
				binary.LittleEndian.PutUint16(dst[off:], uint16(int16(l)))
				binary.LittleEndian.PutUint16(dst[off+2:], uint16(int16(r)))
				s.fadeInFrame++
			}
			if s.fadeInFrame >= pcmFadeFrames {
				s.needFadeIn = false
			}
		}
		if read >= pcmFrameBytes {
			last := (read/pcmFrameBytes - 1) * pcmFrameBytes
			s.lastSample[0] = int16(binary.LittleEndian.Uint16(dst[last:]))
			s.lastSample[1] = int16(binary.LittleEndian.Uint16(dst[last+2:]))
		}
	}
	if read < len(dst) {
		if s.primeBytes > 0 && s.primed {
			s.underruns++
			s.primed = false
			s.primeBytes = min(s.primeLimit, s.primeBytes+s.primeStep)
		}
		s.fadeOutSilence(dst[read:])
	}
	return len(dst), nil
}

func (s *pcmStream) fadeOutSilence(dst []byte) {
	if !s.declick || (s.lastSample[0] == 0 && s.lastSample[1] == 0) {
		clear(dst)
		return
	}
	frames := min(len(dst)/pcmFrameBytes, pcmFadeFrames)
	for i := range frames {
		off := i * pcmFrameBytes
		rem := int32(frames - 1 - i)
		l := int32(s.lastSample[0]) * rem / int32(frames)
		r := int32(s.lastSample[1]) * rem / int32(frames)
		binary.LittleEndian.PutUint16(dst[off:], uint16(int16(l)))
		binary.LittleEndian.PutUint16(dst[off+2:], uint16(int16(r)))
	}
	s.lastSample = [2]int16{}
	clear(dst[frames*pcmFrameBytes:])
}

func (s *pcmStream) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	clear(s.blocks[:])
	s.count, s.offset, s.bufferedBytes = 0, 0, 0
	s.lastSample = [2]int16{}
}

func (s *pcmStream) status() PlaybackStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return PlaybackStatus{Enqueued: s.enqueued, Completed: s.completed, Dropped: s.dropped, Underruns: s.underruns}
}
