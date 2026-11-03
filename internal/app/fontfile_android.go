package app

import (
	"fmt"
	"os"

	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/gio/font/opentype"
	"golang.org/x/sys/unix"
)

// System font files are immutable. Keep successful mappings for the lifetime
// of the app's global shaper; the kernel can reclaim unused clean pages without
// keeping a second copy in the Go heap or swapping private font bytes.
func loadSystemFont(path string) ([]font.FontFace, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.Size() <= 0 || st.Size() > 256<<20 {
		return nil, fmt.Errorf("invalid system font size: %d", st.Size())
	}
	data, err := unix.Mmap(int(f.Fd()), 0, int(st.Size()), unix.PROT_READ, unix.MAP_PRIVATE)
	if err != nil {
		return nil, err
	}
	faces, err := opentype.ParseCollectionShared(data)
	if err != nil {
		_ = unix.Munmap(data)
	}
	return faces, err
}
