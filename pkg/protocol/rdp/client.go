package rdp

import (
	"log"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Client owns an RDP connection. Run has one reader owner; input and frame
// acknowledgements serialize complete writes independently of the UI.
type Client struct {
	Name            string
	transport       *transport
	frames          *frameControl
	closeOnce       sync.Once
	closeErr        error
	cfg             Config
	channels        mcsChannels
	activation      *activation
	gfx             *gfxEngine
	classic         *classicOutput
	static          staticChannel
	dvc             dvcManager
	sender          dvcSender
	display         displayControl
	clipboard       clipboardChannel
	devices         deviceRedirection
	soundStatic     audioOutput
	soundDVC        audioOutput
	controlQueue    [64][1600]byte
	controlSizes    [64]uint16
	controlCount    int
	fast            fastOutput
	gfxID           atomic.Uint64 // ID+1; zero means no graphics channel
	received        atomic.Int64
	active          atomic.Bool
	shareID         atomic.Uint32
	inputFlags      atomic.Uint32
	desktop         atomic.Uint64
	refreshRect     atomic.Bool
	suppressOutput  atomic.Bool
	paused          atomic.Bool
	outputMu        sync.Mutex
	suppressed      bool // guarded by outputMu
	inputMu         sync.Mutex
	buttons         uint8
	shift           uint8         // left/right Shift held; guarded by inputMu
	wheelRest       [2]float64    // unsent vertical/horizontal wheel units; inputMu
	wheelScale      atomic.Uint32 // desktop scale percent for wheel units
	mu              sync.Mutex
	running, closed bool
	failure         error
	graphics        graphicsCounters
	avcUnavailable  string // immutable capability-probe result
	reactivating    bool
	activationFlags byte
}

func (c *Client) SubmittedFrames() uint64 {
	if c.frames == nil {
		return 0
	}
	return c.frames.submitted.Load()
}

// FramesPresented retires every logical submission through seq, including
// pictures superseded by UI coalescing. It never performs network I/O.
func (c *Client) FramesPresented(seq uint64) {
	if c.frames != nil {
		c.frames.presentedThrough(seq)
	}
}

func (c *Client) FrameStats() FrameStats {
	if c.frames == nil {
		return FrameStats{}
	}
	return c.frames.stats()
}

func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		if c.cfg.ConnectionDiagnostics {
			go c.reportStuckRun()
		}
		c.mu.Lock()
		c.closed = true
		c.active.Store(false)
		c.mu.Unlock()
		if c.frames != nil {
			c.frames.stop()
		}
		// Release a blocked ACK write before waiting for its worker.
		if c.transport != nil {
			c.closeErr = c.transport.conn.NetConn().Close()
		}
		if c.frames != nil {
			<-c.frames.done
		}
		c.mu.Lock()
		if !c.running && c.gfx != nil {
			c.cleanupOwned()
		}
		c.mu.Unlock()
	})
	return c.closeErr
}

// Called only before Run starts or by its reader after all dispatch and
// native callbacks have stopped. A retained Client must not keep decoding
// scratch, partial network messages or issued license data alive.
func (c *Client) cleanupOwned() {
	c.gfx.close()
	if c.classic != nil {
		*c.classic = classicOutput{g: c.gfx}
	}
	c.static = staticChannel{}
	c.dvc = dvcManager{}
	c.display.mu.Lock()
	c.display.open, c.display.ready, c.display.pending = false, false, false
	c.display.mu.Unlock()
	c.devices, c.soundStatic, c.soundDVC = deviceRedirection{}, audioOutput{}, audioOutput{}
	c.clipboard.mu.Lock()
	c.clipboard.static = staticChannel{}
	c.clipboard.ready, c.clipboard.local, c.clipboard.hasLocal = false, "", false
	c.clipboard.mu.Unlock()
	c.fast = fastOutput{}
	clear(c.controlQueue[:])
	clear(c.controlSizes[:])
	c.controlCount = 0
	if c.activation != nil {
		c.activation.early = nil
		clear(c.activation.license.key[:])
		clear(c.activation.license.salt[:])
		clear(c.activation.license.license)
		c.activation.license = licenseExchange{}
	}
	c.cfg = Config{}
	c.gfx.cfg = Config{}
	c.publishGraphics()
}

// reportStuckRun logs every goroutine stack when Run has not returned
// shortly after Close. Diagnostics only: stacks hold no session content.
func (c *Client) reportStuckRun() {
	time.Sleep(3 * time.Second)
	c.mu.Lock()
	running := c.running
	c.mu.Unlock()
	if !running {
		return
	}
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	for _, line := range strings.Split(string(buf), "\n") {
		log.Printf("MIRAGE_STUCK_RUN %s", line)
	}
}
