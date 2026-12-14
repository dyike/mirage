package audio

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

const inputBufferBytes = 640 // 20 ms, mono 16 kHz signed PCM
type inputChunk struct {
	data [inputBufferBytes]byte
	size int
}

type Microphone struct {
	ctx       context.Context
	queue, id uintptr
	release   func()
	once      sync.Once
	chunks    chan inputChunk
	failed    chan int32
	pending   []byte // only the reader accesses pending
}

var inputs sync.Map // native callback context ID -> *Microphone
var inputID atomic.Uintptr
var inputCallback = sync.OnceValue(func() uintptr { return purego.NewCallback(receiveMicrophone) })

func requestMicrophone(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	granted := make(chan bool, 1)
	err := withOutputSession(func(_ objc.ID) error {
		app := objc.ID(objc.GetClass("AVAudioApplication"))
		if app == 0 {
			return errors.New("audio: microphone permissions unavailable")
		}
		var reply objc.Block
		reply = objc.NewBlock(func(_ objc.Block, ok bool) { granted <- ok; reply.Release() })
		app.Send(objc.RegisterName("requestRecordPermissionWithCompletionHandler:"), reply)
		return nil
	})
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case ok := <-granted:
		if !ok {
			return errors.New("allow microphone access in Settings > Privacy & Security > Microphone")
		}
		return ctx.Err()
	}
}

func OpenMicrophone(ctx context.Context) (*Microphone, error) {
	if err := requestMicrophone(ctx); err != nil {
		return nil, err
	}
	if err := load(); err != nil {
		return nil, err
	}
	release, err := acquireInput()
	if err != nil {
		return nil, err
	}
	m := &Microphone{ctx: ctx, id: inputID.Add(1), release: release, chunks: make(chan inputChunk, 4), failed: make(chan int32, 1)}
	inputs.Store(m.id, m)
	format := streamDescription{SampleRate: 16000, FormatID: formatLPCM, FormatFlags: pcmFlags, BytesPerPacket: 2, FramesPerPacket: 1, BytesPerFrame: 2, ChannelsPerFrame: 1, BitsPerChannel: 16}
	status := aq.newInput(unsafe.Pointer(&format), inputCallback(), m.id, 0, 0, 0, &m.queue)
	for i := 0; i < 3 && status == 0; i++ {
		var buf uintptr
		status = aq.allocBuffer(m.queue, inputBufferBytes, 0, &buf)
		if status == 0 {
			status = aq.enqueue(m.queue, buf, 0, 0)
		}
	}
	if err := ctx.Err(); err != nil {
		m.Close()
		return nil, err
	}
	if status == 0 {
		status = aq.start(m.queue, 0)
	}
	if status != 0 {
		m.Close()
		return nil, fmt.Errorf("audio: microphone queue setup failed (%d)", status)
	}
	return m, nil
}

func receiveMicrophone(id, queue, buf, _ uintptr, _ uint32, _ uintptr) {
	v, ok := inputs.Load(id)
	if !ok {
		return
	}
	m := v.(*Microphone)
	if m.ctx.Err() != nil {
		return
	}
	n := *(*uint32)(ptr(buf + offByteSize))
	if n > 0 && n <= inputBufferBytes {
		data := *(*unsafe.Pointer)(ptr(buf + offData))
		var chunk inputChunk
		chunk.size = copy(chunk.data[:], unsafe.Slice((*byte)(data), int(n)))
		// Never block the audio thread on network I/O.
		select {
		case m.chunks <- chunk:
		default:
		}
	}
	if st := aq.enqueue(queue, buf, 0, 0); st != 0 {
		select {
		case m.failed <- st:
		default:
		}
	}
}

func (m *Microphone) Read(dst []byte) (int, error) {
	if err := m.ctx.Err(); err != nil {
		return 0, err
	}
	if len(m.pending) == 0 {
		select {
		case <-m.ctx.Done():
			return 0, m.ctx.Err()
		case st := <-m.failed:
			return 0, fmt.Errorf("audio: microphone queue stopped (%d)", st)
		case <-time.After(3 * time.Second):
			return 0, errors.New("microphone interrupted; start sharing again")
		case chunk := <-m.chunks:
			m.pending = chunk.data[:chunk.size]
		}
	}
	n := copy(dst, m.pending)
	m.pending = m.pending[n:]
	return n, nil
}

func (m *Microphone) Close() {
	m.once.Do(func() {
		inputs.Delete(m.id)
		if m.queue != 0 {
			aq.dispose(m.queue, true)
		}
		m.release()
	})
}
