//go:build !android

package video

import (
	"bytes"
	"testing"

	"golang.org/x/sys/cpu"
)

func TestDownloadCopy(t *testing.T) {
	if !cpu.X86.HasSSE41 {
		t.Skip("SSE4.1 unavailable")
	}
	src := make([]byte, 2048)
	for i := range src {
		src[i] = byte(i*31 + 7)
	}
	for start := range 64 {
		for _, n := range []int{0, 1, 31, 63, 64, 65, 127, 128, 129, 1007} {
			dst := make([]byte, n+32)
			want := make([]byte, len(dst))
			copy(want[11:], src[start:start+n])
			copyDownload(dst[11:11+n], src[start:start+n])
			if !bytes.Equal(dst, want) {
				t.Fatalf("offset=%d size=%d", start, n)
			}
		}
	}
}
