package rdp

import "testing"

func TestProgressiveContextReferencesPreserveDiffingState(t *testing.T) {
	s := progressiveStore{}
	p, a, err := s.context(1, 128, 128, 11)
	if err != nil {
		t.Fatal(err)
	}
	_, b, err := s.context(1, 128, 128, 12)
	if err != nil {
		t.Fatal(err)
	}
	tile, err := s.tile(p, a, 0)
	if err != nil {
		t.Fatal(err)
	}
	tile.initialized = true
	tile.current[0][0] = 123
	other, err := s.tile(p, b, 0)
	if err != nil || tile != other || tile.state.refs != 2 {
		t.Fatal("shared tile contexts", err)
	}
	used := s.used
	if _, err := s.tile(p, a, 0); err != nil || s.used != used || tile.state.refs != 2 {
		t.Fatal("duplicate context reference charged twice")
	}
	if err := s.deleteContext(1, 11); err != nil || tile.state == nil || tile.state.refs != 1 || tile.current[0][0] != 123 {
		t.Fatal("premature state release", err)
	}
	if err := s.deleteContext(1, 12); err != nil || tile.state != nil || tile.current[0][0] != 123 || !tile.initialized {
		t.Fatal("encoding context deleted the persistent DWT reference", err)
	}
	if s.used != progressiveSurfaceCharge+progressiveTileCharge {
		t.Fatal("state quota not released", s.used)
	}
	if s.deleteContext(1, 12) == nil {
		t.Fatal("missing context ignored")
	}
	s.deleteSurface(1)
	if s.used != 0 || len(s.surfaces) != 0 {
		t.Fatal("surface deletion did not release DWT reference", s.used)
	}
	s.close()
	s.close()
}

func TestProgressiveStateBudgetAndLazyAllocation(t *testing.T) {
	s := progressiveStore{limit: progressiveSurfaceCharge + progressiveContextCharge + progressiveTileCharge + progressiveStateCharge + progressiveReferenceCharge}
	p, c, err := s.context(1, 3840, 2160, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.tiles) != 0 || s.used != progressiveSurfaceCharge+progressiveContextCharge {
		t.Fatal("eager tile allocation")
	}
	if _, err := s.tile(p, c, 0); err != nil {
		t.Fatal(err)
	}
	used := s.used
	if _, err := s.tile(p, c, 1); err == nil || s.used != used {
		t.Fatal("tile budget overrun")
	}
	if _, _, err := s.context(2, 1, 1, 1); err == nil || s.used != used {
		t.Fatal("metadata budget overrun")
	}
	s.close()
	if s.used != 0 {
		t.Fatal("close retained tile-state budget")
	}
}

func TestProgressiveBudgetFailureDuringTileConstructionCleansUp(t *testing.T) {
	for _, extra := range []uint64{0, progressiveStateCharge} {
		s := progressiveStore{limit: progressiveSurfaceCharge + progressiveContextCharge + progressiveTileCharge + extra}
		p, c, err := s.context(1, 64, 64, 1)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.tile(p, c, 0); err == nil {
			t.Fatal("partially constructed tile bypassed budget")
		}
		s.close()
		if s.used != 0 {
			t.Fatal("partial tile retained budget", s.used)
		}
	}
}
