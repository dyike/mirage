package rdp

import (
	"encoding/binary"
	"image"
	"runtime"
	"sync"
	"sync/atomic"
)

type rfxJob struct {
	dst                gfxBitmap
	bounds, fallback   image.Rectangle
	clips, quant, data []byte
	entropy            byte
	progressive        *progressiveJob
}

type rfxWorker struct {
	coeff   [3][4096]int32
	scratch [4096]int32
}

func (w *rfxWorker) decode(j rfxJob) error {
	if j.progressive != nil {
		return w.decodeProgressive(j.progressive)
	}
	le := binary.LittleEndian
	at := 13
	for c := range 3 {
		n := int(le.Uint16(j.data[7+c*2:]))
		if err := decodeRLGR(w.coeff[c][:], j.data[at:at+n], j.entropy); err != nil {
			return err
		}
		q := int(j.data[c]) * 5
		if err := rfxDequant(w.coeff[c][:], j.quant[q:q+5]); err != nil {
			return err
		}
		rfxInverseDWT(w.coeff[c][:], w.scratch[:])
		at += n
	}
	left, top := int(le.Uint16(j.data[3:]))*64, int(le.Uint16(j.data[5:]))*64
	tile := image.Rect(left, top, left+64, top+64)
	if len(j.clips) == 0 {
		w.blit(j, tile.Intersect(j.fallback), tile.Min)
	} else {
		for data := j.clips; len(data) > 0; data = data[8:] {
			w.blit(j, tile.Intersect(rfxRect(data)), tile.Min)
		}
	}
	return nil
}

func (w *rfxWorker) blit(j rfxJob, r image.Rectangle, tile image.Point) {
	r = r.Intersect(image.Rectangle{Max: j.bounds.Size()})
	for y := r.Min.Y; y < r.Max.Y; y++ {
		out := j.dst.pix[((y+j.bounds.Min.Y)*j.dst.w+r.Min.X+j.bounds.Min.X)*4:][:r.Dx()*4]
		for x := r.Min.X; x < r.Max.X; x++ {
			i := (y-tile.Y)*64 + x - tile.X
			rfxColor(out[(x-r.Min.X)*4:], w.coeff[0][i], w.coeff[1][i], w.coeff[2][i])
		}
	}
}

// rfxDecoder reuses worker scratch, job descriptors and duplicate-tile bits.
// A whole TileSet is validated before starting workers. Each worker owns
// distinct tile coordinates, including when clip rectangles overlap.
type rfxDecoder struct {
	headers             byte
	width, height       int
	regions             int
	inFrame, awaitTiles bool
	clips               []byte
	jobs                []rfxJob
	seen                []uint64
	workers             []rfxWorker
	wake                []chan struct{} // one per helper; worker 0 is the caller
	exited              sync.WaitGroup
	// The current batch. Helpers claim jobs by index, so a batch costs one
	// wakeup per helper rather than two channel operations per tile.
	batch    []rfxJob
	next     atomic.Int64
	done     sync.WaitGroup
	errMu    sync.Mutex
	batchErr error
}

// rfxTilesPerWorker keeps tiny batches on the caller: waking a helper costs
// more than decoding one or two tiles.
const rfxTilesPerWorker = 2

func rfxRect(b []byte) image.Rectangle {
	le := binary.LittleEndian
	x, y := int(le.Uint16(b)), int(le.Uint16(b[2:]))
	return image.Rectangle{Min: image.Pt(x, y), Max: image.Pt(x+int(le.Uint16(b[4:])), y+int(le.Uint16(b[6:])))}
}

func (d *rfxDecoder) startWorkers() {
	if d.workers != nil {
		return
	}
	n := runtime.GOMAXPROCS(0)
	d.workers = make([]rfxWorker, n)
	d.wake = make([]chan struct{}, n-1)
	d.exited.Add(n - 1)
	for i := range d.wake {
		d.wake[i] = make(chan struct{}, 1)
		go func(w *rfxWorker, wake <-chan struct{}) {
			defer d.exited.Done()
			for range wake {
				d.drain(w)
				d.done.Done()
			}
		}(&d.workers[i+1], d.wake[i])
	}
}

// drain decodes jobs from the current batch until none are left.
func (d *rfxDecoder) drain(w *rfxWorker) {
	for {
		i := int(d.next.Add(1) - 1)
		if i >= len(d.batch) {
			return
		}
		if err := w.decode(d.batch[i]); err != nil {
			d.errMu.Lock()
			if d.batchErr == nil {
				d.batchErr = err
			}
			d.errMu.Unlock()
		}
	}
}

func (d *rfxDecoder) close() {
	for _, wake := range d.wake {
		close(wake)
	}
	d.exited.Wait()
	d.wake, d.batch = nil, nil
	d.workers, d.jobs, d.seen = nil, nil, nil
	d.clips = nil
	d.headers = 0
}

func (d *rfxDecoder) decode(dst gfxBitmap, r image.Rectangle, data []byte) error {
	if !dst.contains(r) || d.inFrame || len(data) == 0 {
		return errRemoteFX
	}
	le := binary.LittleEndian
	for len(data) > 0 {
		if len(data) < 6 {
			return errRemoteFX
		}
		typ, n := le.Uint16(data), uint64(le.Uint32(data[2:]))
		if n < 6 || n > uint64(len(data)) {
			return errRemoteFX
		}
		b := data[6:int(n)]
		data = data[int(n):]
		if typ != 0xccc0 && d.headers&1 == 0 {
			return errRemoteFX
		}
		if typ >= 0xccc3 && typ <= 0xccc7 {
			channel := byte(0)
			if typ == 0xccc3 {
				channel = 255
			}
			if len(b) < 2 || b[0] != 1 || b[1] != channel {
				return errRemoteFX
			}
			b = b[2:]
		}
		switch typ {
		case 0xccc0:
			if len(b) != 6 || le.Uint32(b) != 0xcaccacca || le.Uint16(b[4:]) != 0x100 || d.inFrame {
				return errRemoteFX
			}
			d.headers = 1
		case 0xccc1:
			if len(b) != 4 || b[0] != 1 || b[1] != 1 || le.Uint16(b[2:]) != 0x100 || d.inFrame {
				return errRemoteFX
			}
			d.headers |= 2
		case 0xccc2:
			if len(b) != 6 || b[0] != 1 || b[1] != 0 || d.inFrame {
				return errRemoteFX
			}
			d.width, d.height = int(le.Uint16(b[2:])), int(le.Uint16(b[4:]))
			if d.width == 0 || d.height == 0 || d.width > 32767 || d.height > 32767 {
				return errRemoteFX
			}
			d.headers |= 4
		case 0xccc3:
			if len(b) != 5 || le.Uint16(b[1:]) != 64 || (le.Uint16(b[3:])>>5)&15 != 1 || d.inFrame {
				return errRemoteFX
			}
			d.headers |= 8
		case 0xccc4:
			if len(b) != 6 || d.headers != 15 || d.inFrame || le.Uint16(b[4:]) > 32767 || d.width != r.Dx() || d.height != r.Dy() {
				return errRemoteFX
			}
			d.inFrame, d.regions = true, int(le.Uint16(b[4:]))
		case 0xccc5:
			if len(b) != 0 || !d.inFrame || d.awaitTiles || d.regions != 0 {
				return errRemoteFX
			}
			d.inFrame = false
		case 0xccc6:
			if len(b) < 7 || !d.inFrame || d.awaitTiles || d.regions == 0 {
				return errRemoteFX
			}
			count := int(le.Uint16(b[1:]))
			end := 3 + count*8
			if len(b) != end+4 || le.Uint16(b[end:]) != 0xcac1 || le.Uint16(b[end+2:]) != 1 {
				return errRemoteFX
			}
			d.clips = b[3:end]
			for clips := d.clips; len(clips) > 0; clips = clips[8:] {
				if clip := rfxRect(clips); clip.Empty() || !clip.In(image.Rect(0, 0, d.width, d.height)) {
					return errRemoteFX
				}
			}
			d.awaitTiles = true
			d.regions--
		case 0xccc7:
			if !d.inFrame || !d.awaitTiles {
				return errRemoteFX
			}
			if err := d.tileset(dst, r, b); err != nil {
				return err
			}
			d.awaitTiles = false
			d.clips = nil
		default:
			return errRemoteFX
		}
	}
	if d.inFrame {
		return errRemoteFX
	}
	return nil
}

func (d *rfxDecoder) tileset(dst gfxBitmap, r image.Rectangle, b []byte) error {
	le := binary.LittleEndian
	if len(b) < 14 || le.Uint16(b) != 0xcac2 {
		return errRemoteFX
	}
	entropy := byte(le.Uint16(b[4:])>>10) & 15
	if entropy != 1 && entropy != 4 {
		return errRemoteFX
	}
	nq, count := int(b[6]), int(le.Uint16(b[8:]))
	if nq == 0 || len(b) < 14+nq*5 || uint64(le.Uint32(b[10:])) != uint64(len(b)-14-nq*5) {
		return errRemoteFX
	}
	quant, data := b[14:14+nq*5], b[14+nq*5:]
	for _, q := range quant {
		if q&15 < 6 || q>>4 < 6 {
			return errRemoteFX
		}
	}
	cols, rows := (d.width+63)/64, (d.height+63)/64
	if count > cols*rows {
		return errRemoteFX
	}
	if cap(d.seen) < (cols*rows+63)/64 {
		d.seen = make([]uint64, (cols*rows+63)/64)
	} else {
		d.seen = d.seen[:(cols*rows+63)/64]
		clear(d.seen)
	}
	if cap(d.jobs) < count {
		d.jobs = make([]rfxJob, 0, count)
	} else {
		d.jobs = d.jobs[:0]
	}
	defer func() { clear(d.jobs); d.jobs = d.jobs[:0] }()
	for range count {
		if len(data) < 19 || le.Uint16(data) != 0xcac3 {
			return errRemoteFX
		}
		n := uint64(le.Uint32(data[2:]))
		if n < 19 || n > uint64(len(data)) {
			return errRemoteFX
		}
		tile := data[6:int(n)]
		data = data[int(n):]
		x, y := int(le.Uint16(tile[3:])), int(le.Uint16(tile[5:]))
		if x >= cols || y >= rows || tile[0] >= byte(nq) || tile[1] >= byte(nq) || tile[2] >= byte(nq) {
			return errRemoteFX
		}
		length := 13
		for i := range 3 {
			n := int(le.Uint16(tile[7+i*2:]))
			if n == 0 {
				return errRemoteFX
			}
			length += n
		}
		if length != len(tile) {
			return errRemoteFX
		}
		idx := y*cols + x
		mask := uint64(1) << (idx & 63)
		if d.seen[idx>>6]&mask != 0 {
			return &ProtocolError{"duplicate RemoteFX tile in a TileSet"}
		}
		d.seen[idx>>6] |= mask
		d.jobs = append(d.jobs, rfxJob{dst: dst, bounds: r, fallback: image.Rect(0, 0, d.width, d.height), clips: d.clips, quant: quant, data: tile, entropy: entropy})
	}
	if len(data) != 0 {
		return errRemoteFX
	}
	return d.executeJobs(d.jobs)
}

func (d *rfxDecoder) executeJobs(jobs []rfxJob) error {
	if len(jobs) == 0 {
		return nil
	}
	d.startWorkers()
	d.batch, d.batchErr = jobs, nil
	d.next.Store(0)
	helpers := max(0, min(len(d.wake), len(jobs)/rfxTilesPerWorker-1))
	d.done.Add(helpers)
	for _, wake := range d.wake[:helpers] {
		wake <- struct{}{}
	}
	d.drain(&d.workers[0])
	d.done.Wait()
	d.batch = nil
	return d.batchErr
}
