package rdp

import (
	"github.com/dyike/mirage/pkg/media/video"
	"sync/atomic"
	"testing"
	"time"
)

type deferredAVC struct {
	push   func()
	called chan struct{}
}

func (d *deferredAVC) Decode([][]byte) error { d.push(); return nil }
func (*deferredAVC) Close()                  {}
func (*deferredAVC) SetCPUFrames(bool)       {}
func (*deferredAVC) Status() video.DecoderStatus {
	return video.DecoderStatus{HardwareKnown: true, Hardware: true}
}

func TestOrderedAVCWaitsForBorrowedPixels(t *testing.T) {
	var called atomic.Int32
	d := &orderedAVCDecoder{ready: make(chan struct{}, 1), wait: time.Second, onFrame: func(f video.Frame) {
		if f.Pix[0] != 42 {
			t.Error("pixels expired before composition")
		}
		called.Add(1)
	}}
	allow, submitted := make(chan struct{}), make(chan struct{})
	d.inner = &deferredAVC{push: func() {
		close(submitted)
		go func() {
			<-allow
			pixels := []byte{42, 0, 0, 255}
			d.frame(video.Frame{W: 1, H: 1, Stride: 4, Pix: pixels})
			clear(pixels)
		}()
	}}
	finished := make(chan error, 1)
	go func() { finished <- d.Decode(nil) }()
	<-submitted
	select {
	case <-finished:
		t.Fatal("Decode returned before its picture")
	default:
	}
	close(allow)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if called.Load() != 1 {
		t.Fatal("frame not composed exactly once")
	}
	d.Close()
}

func TestOrderedAVCTimeoutRejectsLatePicture(t *testing.T) {
	called := 0
	d := &orderedAVCDecoder{ready: make(chan struct{}, 1), wait: time.Millisecond, onFrame: func(video.Frame) { called++ }, inner: &deferredAVC{push: func() {}}}
	if err := d.Decode(nil); err == nil {
		t.Fatal("missing picture did not time out")
	}
	d.frame(video.Frame{})
	if called != 0 {
		t.Fatal("late picture was applied to expired metadata")
	}
	if err := d.Decode(nil); err == nil {
		t.Fatal("failed decoder accepted the next packet")
	}
	d.Close()
}
