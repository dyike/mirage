package app

import (
	"fmt"

	"github.com/klauspost/compress/zstd"
)

func decompressEmbeddedFont(compressed []byte) ([]byte, error) {
	dec, err := zstd.NewReader(nil)
	if err != nil {
		return nil, err
	}
	defer dec.Close()
	out, err := dec.DecodeAll(compressed, nil)
	if err != nil {
		return nil, fmt.Errorf("decompress embedded font: %w", err)
	}
	return out, nil
}
