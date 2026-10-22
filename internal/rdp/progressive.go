package rdp

import (
	"encoding/binary"
	"image"
)

type progressiveJob struct {
	dst                                         gfxBitmap
	tile                                        *progressiveTile
	data                                        [6][]byte
	positions                                   [3][10]byte
	clips                                       []byte
	at                                          image.Point
	epoch                                       uint64
	reduced, difference, upgrade, reuse, active bool
}

func (w *rfxWorker) decodeProgressive(j *progressiveJob) error {
	tile := j.tile
	for c := range 3 {
		if !j.reuse {
			if j.upgrade {
				if err := upgradeProgressiveComponent(tile.current[c][:], tile.state.sign[c][:], tile.state.positions[c], j.positions[c], j.reduced, j.data[c*2], j.data[c*2+1]); err != nil {
					return err
				}
			} else {
				if err := decodeRLGR(w.coeff[c][:], j.data[c], 1); err != nil {
					return err
				}
				if err := firstProgressiveComponent(tile.current[c][:], tile.state.sign[c][:], w.coeff[c][:], j.positions[c], j.reduced, j.difference); err != nil {
					return err
				}
			}
		}
		copy(w.coeff[c][:], tile.current[c][:])
		if j.reduced {
			progressiveInverseDWT(w.coeff[c][:], w.scratch[:])
		} else {
			rfxInverseDWT(w.coeff[c][:], w.scratch[:])
		}
	}
	if !j.reuse {
		tile.state.positions = j.positions
		tile.state.active = j.active
	}
	tile.initialized, tile.reduced, tile.epoch = true, j.reduced, j.epoch
	base := rfxJob{dst: j.dst, bounds: j.dst.bounds(), clips: j.clips}
	for clips := j.clips; len(clips) > 0; clips = clips[8:] {
		w.blit(base, image.Rectangle{Min: j.at, Max: j.at.Add(image.Pt(64, 64))}.Intersect(rfxRect(clips)), j.at)
	}
	return nil
}

// progressiveDecoder keeps DWT reference data at surface lifetime and sign
// state at encoding-context lifetime. The worker pool is shared with CAVIDEO.
type progressiveDecoder struct {
	store            progressiveStore
	jobs             []progressiveJob
	work             []rfxJob
	needed, newTiles []uint64
}

func (d *progressiveDecoder) close() {
	d.store.close()
	d.jobs, d.work, d.needed, d.newTiles = nil, nil, nil, nil
}

func (d *progressiveDecoder) decode(pool *rfxDecoder, surface uint16, dst gfxBitmap, contextID uint32, epoch uint64, data []byte) (dirty image.Rectangle, err error) {
	if len(data) == 0 {
		return dirty, errProgressive
	}
	p, context, err := d.store.context(surface, dst.w, dst.h, contextID)
	if err != nil {
		return dirty, err
	}
	le := binary.LittleEndian
	inFrame := false
	for len(data) > 0 {
		if len(data) < 6 {
			return dirty, errProgressive
		}
		typ, n := le.Uint16(data), uint64(le.Uint32(data[2:]))
		if n < 6 || n > uint64(len(data)) {
			return dirty, errProgressive
		}
		b := data[6:int(n)]
		data = data[int(n):]
		switch typ {
		case 0xccc0:
			if len(b) != 6 {
				return dirty, errProgressive
			}
			// SYNC's magic, version and repeated/out-of-sequence occurrences
			// are ignored as specified in MS-RDPEGFX 2.2.4.2.1.1.
		case 0xccc1:
			if len(b) != 6 || inFrame {
				return dirty, errProgressive
			}
			inFrame = true
		case 0xccc2:
			if len(b) != 0 {
				return dirty, errProgressive
			}
			inFrame = false
		case 0xccc3:
			if len(b) != 4 || le.Uint16(b[1:]) != 64 {
				return dirty, errProgressive
			}
			context.flags = b[3]
		case 0xccc4:
			if !inFrame {
				continue
			} // regions outside a codec frame MUST be ignored
			changed, e := d.region(pool, p, context, dst, epoch, b)
			if e != nil {
				return dirty, e
			}
			dirty = dirty.Union(changed)
		default:
			// Unknown progressive extension blocks are ignorable, but their
			// envelope must still fit the received DVC message.
		}
	}
	if inFrame {
		return dirty, errProgressive
	}
	return dirty, nil
}

func progressiveQuant(q []byte, index int) byte { return q[index/2] >> ((index & 1) * 4) & 15 }

func (d *progressiveDecoder) region(pool *rfxDecoder, p *progressiveSurface, context *progressiveContext, dst gfxBitmap, epoch uint64, b []byte) (dirty image.Rectangle, err error) {
	le := binary.LittleEndian
	if len(b) < 12 || b[0] != 64 {
		return dirty, errProgressive
	}
	nr, nq, npq, count := int(le.Uint16(b[1:])), int(b[3]), int(b[4]), int(le.Uint16(b[6:]))
	reduced := b[5]&1 != 0
	start := 12 + nr*8 + nq*5 + npq*16
	if nr == 0 || nq > 7 || len(b) < start || uint64(le.Uint32(b[8:])) != uint64(len(b)-start) {
		return dirty, errProgressive
	}
	clips, quant, prog := b[12:12+nr*8], b[12+nr*8:12+nr*8+nq*5], b[12+nr*8+nq*5:start]
	for data := prog; len(data) > 0; data = data[16:] {
		for _, q := range data[1:16] {
			if q&15 > 8 || q>>4 > 8 {
				return dirty, errProgressive
			}
		}
	}
	cols, rows := (dst.w+63)/64, (dst.h+63)/64
	grid := cols * rows
	words := (grid + 63) / 64
	if count > grid {
		return dirty, errProgressive
	}
	if cap(d.needed) < words {
		d.needed = make([]uint64, words)
		d.newTiles = make([]uint64, words)
	} else {
		d.needed = d.needed[:words]
		d.newTiles = d.newTiles[:words]
		clear(d.needed)
		clear(d.newTiles)
	}
	for data := clips; len(data) > 0; data = data[8:] {
		r := rfxRect(data)
		if !dst.contains(r) {
			return dirty, errProgressive
		}
		dirty = dirty.Union(r)
		for y := r.Min.Y / 64; y <= (r.Max.Y-1)/64; y++ {
			for x := r.Min.X / 64; x <= (r.Max.X-1)/64; x++ {
				idx := y*cols + x
				d.needed[idx>>6] |= uint64(1) << (idx & 63)
			}
		}
	}
	if cap(d.jobs) < grid {
		d.jobs = make([]progressiveJob, 0, grid)
		d.work = make([]rfxJob, 0, grid)
	} else {
		d.jobs = d.jobs[:0]
		d.work = d.work[:0]
	}
	defer func() { clear(d.jobs); clear(d.work); d.jobs = d.jobs[:0]; d.work = d.work[:0] }()
	data := b[start:]
	for range count {
		if len(data) < 6 {
			return dirty, errProgressive
		}
		typ, n := le.Uint16(data), uint64(le.Uint32(data[2:]))
		if n < 6 || n > uint64(len(data)) {
			return dirty, errProgressive
		}
		body := data[6:int(n)]
		data = data[int(n):]
		job, e := d.tileJob(p, context, dst, epoch, typ, body, quant, prog, reduced)
		if e != nil {
			return dirty, e
		}
		index := job.at.Y/64*cols + job.at.X/64
		mask := uint64(1) << (index & 63)
		if d.newTiles[index>>6]&mask != 0 {
			return dirty, &ProtocolError{"duplicate Progressive tile in a region"}
		}
		d.newTiles[index>>6] |= mask
		job.clips = clips
		d.jobs = append(d.jobs, job)
	}
	if len(data) != 0 {
		return dirty, errProgressive
	}
	for index := 0; index < grid; index++ {
		mask := uint64(1) << (index & 63)
		if d.needed[index>>6]&mask == 0 || d.newTiles[index>>6]&mask != 0 {
			continue
		}
		// A region may cover tiles decoded by an earlier region of this
		// frame; redraw those clipped to it. Tiles from earlier frames (or
		// never sent) already show on the surface and are left alone.
		tile := p.tiles[uint32(index)]
		if tile == nil || !tile.initialized || tile.epoch != epoch {
			continue
		}
		d.jobs = append(d.jobs, progressiveJob{dst: dst, tile: tile, clips: clips, at: image.Pt(index%cols*64, index/cols*64), epoch: epoch, reduced: tile.reduced, reuse: true})
	}
	// Pointers enter channels only after the descriptor slice has its final
	// size, and every worker joins before descriptors or packet bytes expire.
	for i := range d.jobs {
		d.work = append(d.work, rfxJob{progressive: &d.jobs[i]})
	}
	if err := pool.executeJobs(d.work); err != nil {
		return dirty, err
	}
	return dirty, nil
}

func (d *progressiveDecoder) tileJob(p *progressiveSurface, context *progressiveContext, dst gfxBitmap, epoch uint64, typ uint16, b, quant, prog []byte, reduced bool) (j progressiveJob, err error) {
	le := binary.LittleEndian
	if len(b) < 8 {
		return j, errProgressive
	}
	x, y := int(le.Uint16(b[3:])), int(le.Uint16(b[5:]))
	cols, rows := (dst.w+63)/64, (dst.h+63)/64
	if x >= cols || y >= rows {
		return j, errProgressive
	}
	index := uint32(y*cols + x)
	j = progressiveJob{dst: dst, at: image.Pt(x*64, y*64), epoch: epoch, reduced: reduced}
	quality, offset, lengths := byte(255), 0, 0
	switch typ {
	case 0xccc5:
		offset, lengths = 8, 4
		j.difference = b[7]&1 != 0
	case 0xccc6:
		if len(b) < 9 {
			return j, errProgressive
		}
		quality, offset, lengths = b[8], 9, 4
		j.difference = b[7]&1 != 0
		j.active = quality != 255
	case 0xccc7:
		quality, offset, lengths = b[7], 8, 6
		j.upgrade = true
		j.active = quality != 255
	default:
		return j, errProgressive
	}
	if len(b) < offset+lengths*2 {
		return j, errProgressive
	}
	var progressive []byte
	if quality != 255 {
		at := int(quality) * 16
		if at+16 > len(prog) {
			return j, errProgressive
		}
		progressive = prog[at+1 : at+16]
	}
	for c := range 3 {
		at := int(b[c]) * 5
		if at+5 > len(quant) {
			return j, errProgressive
		}
		for band, span := range progressiveBands[0] {
			position := progressiveQuant(quant[at:at+5], span.q)
			if progressive != nil {
				position += progressiveQuant(progressive[c*5:c*5+5], span.q)
			}
			j.positions[c][band] = position
		}
	}
	at := offset + lengths*2
	for i := 0; i < lengths; i++ {
		n := int(le.Uint16(b[offset+i*2:]))
		if n > len(b)-at {
			return j, errProgressive
		}
		if j.upgrade || i < 3 {
			j.data[i] = b[at : at+n]
		}
		at += n
	}
	if at != len(b) {
		return j, errProgressive
	}
	tile := p.tiles[index]
	if j.upgrade {
		if tile == nil || !tile.initialized || tile.state == nil || !tile.state.active || tile.reduced != reduced {
			return j, errProgressive
		}
		// Sign state is shared by the tile. Windows may upgrade a tile in
		// another encoding context than its first pass; adopt it there.
		if context.refs[index] == nil {
			if tile, err = d.store.tile(p, context, index); err != nil {
				return j, err
			}
		}
	} else {
		// Windows sets RFX_TILE_DIFFERENCE regardless of the context's
		// RFX_SUBBAND_DIFFING, including for tiles it never sent; those
		// difference from zero coefficients.
		if j.difference && tile != nil && tile.initialized && tile.reduced != reduced {
			return j, errProgressive
		}
		tile, err = d.store.tile(p, context, index)
		if err != nil {
			return j, err
		}
	}
	j.tile = tile
	return j, nil
}
