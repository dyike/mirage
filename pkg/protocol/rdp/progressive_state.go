package rdp

const (
	defaultProgressiveBudget uint64 = 128 << 20
	// Charges include the coefficient/sign arrays plus conservative space
	// for map entries, pointers and allocator rounding. All charges are
	// made before allocation, independently of GFX surface/cache budgets.
	progressiveSurfaceCharge   uint64 = 4096
	progressiveContextCharge   uint64 = 4096
	progressiveTileCharge      uint64 = 3*4096*4 + 256
	progressiveStateCharge     uint64 = 3*4096 + 3*10 + 256
	progressiveReferenceCharge uint64 = 128
)

type progressiveState struct {
	sign      [3][4096]int8
	positions [3][10]byte
	refs      int
	active    bool
}

type progressiveTile struct {
	current              [3][4096]int32
	state                *progressiveState
	initialized, reduced bool
	epoch                uint64
}

type progressiveContext struct {
	flags byte
	refs  map[uint32]*progressiveTile
}

type progressiveSurface struct {
	w, h     int
	tiles    map[uint32]*progressiveTile
	contexts map[uint32]*progressiveContext
}

type progressiveStore struct {
	used, limit uint64
	surfaces    map[uint16]*progressiveSurface
}

func (s *progressiveStore) reserve(bytes uint64) error {
	if s.limit == 0 {
		s.limit = defaultProgressiveBudget
	}
	if s.used > s.limit || bytes > s.limit-s.used {
		return &ProtocolError{"remote graphics memory exceeds the client Progressive tile-state limit"}
	}
	s.used += bytes
	return nil
}

func (s *progressiveStore) context(surface uint16, w, h int, id uint32) (*progressiveSurface, *progressiveContext, error) {
	p := s.surfaces[surface]
	if p == nil {
		if err := s.reserve(progressiveSurfaceCharge); err != nil {
			return nil, nil, err
		}
		p = &progressiveSurface{w: w, h: h, tiles: make(map[uint32]*progressiveTile), contexts: make(map[uint32]*progressiveContext)}
		if s.surfaces == nil {
			s.surfaces = make(map[uint16]*progressiveSurface)
		}
		s.surfaces[surface] = p
	}
	if p.w != w || p.h != h {
		return nil, nil, errProgressive
	}
	c := p.contexts[id]
	if c == nil {
		if err := s.reserve(progressiveContextCharge); err != nil {
			return nil, nil, err
		}
		c = &progressiveContext{refs: make(map[uint32]*progressiveTile)}
		p.contexts[id] = c
	}
	return p, c, nil
}

func (s *progressiveStore) tile(p *progressiveSurface, c *progressiveContext, index uint32) (*progressiveTile, error) {
	tile := p.tiles[index]
	if tile == nil {
		if err := s.reserve(progressiveTileCharge); err != nil {
			return nil, err
		}
		tile = &progressiveTile{}
		p.tiles[index] = tile
	}
	if tile.state == nil {
		if err := s.reserve(progressiveStateCharge); err != nil {
			return nil, err
		}
		tile.state = &progressiveState{}
	}
	if c.refs[index] == nil {
		if err := s.reserve(progressiveReferenceCharge); err != nil {
			return nil, err
		}
		c.refs[index] = tile
		tile.state.refs++
	}
	return tile, nil
}

func (s *progressiveStore) deleteContext(surface uint16, id uint32) error {
	p := s.surfaces[surface]
	if p == nil || p.contexts[id] == nil {
		return &ProtocolError{"server referenced a missing Progressive encoding context"}
	}
	c := p.contexts[id]
	for _, tile := range c.refs {
		tile.state.refs--
		s.used -= progressiveReferenceCharge
	}
	clear(c.refs)
	delete(p.contexts, id)
	s.used -= progressiveContextCharge
	// MS-RDPEGFX 3.3.1.3: the sub-band-diffing DWT reference belongs to
	// the surface and survives deletion of all encoding contexts. Windows
	// also upgrades tiles in a new context after deleting the one of their
	// first pass, so sign state stays with the tile until the surface goes.
	return nil
}

func (s *progressiveStore) deleteSurface(surface uint16) {
	p := s.surfaces[surface]
	if p == nil {
		return
	}
	for id := range p.contexts {
		_ = s.deleteContext(surface, id)
	}
	// A terminal budget failure can occur after allocating sign state but
	// before adding its first context reference. Release that state too.
	for _, tile := range p.tiles {
		if tile.state != nil {
			tile.state = nil
			s.used -= progressiveStateCharge
		}
	}
	s.used -= uint64(len(p.tiles))*progressiveTileCharge + progressiveSurfaceCharge
	clear(p.tiles)
	delete(s.surfaces, surface)
}

func (s *progressiveStore) close() {
	for id := range s.surfaces {
		s.deleteSurface(id)
	}
	s.surfaces = nil
}
