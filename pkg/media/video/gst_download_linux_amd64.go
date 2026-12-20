//go:build !android

package video

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/cpu"
)

// vulkandownload exposes write-combined GPU mappings. The many narrow
// reads done by videoconvert on those mappings can take longer than the
// entire frame budget. Stage each plane in ordinary RAM once, before
// conversion. Preserve GstBuffer timing, strides, offsets and colorimetry.
var download struct {
	sync.Once
	handoff     uintptr
	writable    func(uintptr) bool
	count       func(uintptr) uint32
	allocate    func(uintptr, uintptr, uintptr) uintptr
	replace     func(uintptr, uint32, uintptr)
	mapMemory   func(uintptr, *gstMapInfo, uint32) bool
	unmapMemory func(uintptr, *gstMapInfo)
}

func configureDownload(pipeline uintptr) {
	download.Do(func() {
		if !cpu.X86.HasSSE41 {
			return
		}
		gstDMA.Do(loadGStreamerDMA)
		if gstDMA.err != nil {
			return
		}
		lib, err := gstLibrary("libgstreamer-1.0.so.0")
		if err != nil {
			return
		}
		for name, target := range map[string]any{
			"gst_mini_object_is_writable": &download.writable,
			"gst_buffer_n_memory":         &download.count,
			"gst_allocator_alloc":         &download.allocate,
			"gst_buffer_replace_memory":   &download.replace,
			"gst_memory_map":              &download.mapMemory,
			"gst_memory_unmap":            &download.unmapMemory,
		} {
			addr, err := purego.Dlsym(lib, name)
			if err != nil {
				return
			}
			purego.RegisterFunc(target, addr)
		}
		download.handoff = purego.NewCallback(stageDownload)
	})
	if download.handoff == 0 {
		return
	}
	if stage := gst.get(pipeline, "stage"); stage != 0 {
		gstDMA.connect(stage, "handoff", download.handoff, 0, 0, 0)
		gst.objectUnref(stage)
	}
}

func stageDownload(_ uintptr, buffer uintptr, _ uintptr) {
	if !download.writable(buffer) {
		return
	}
	for i := range download.count(buffer) {
		mem := gstDMA.peekMemory(buffer, i)
		var src, dst gstMapInfo
		if mem == 0 || !download.mapMemory(mem, &src, 1) {
			continue
		}
		// Fall back to normal conversion if the allocator cannot supply a
		// replacement. Never replace a plane until its full copy succeeded.
		next := download.allocate(0, src.Size, 0)
		if next == 0 || !download.mapMemory(next, &dst, 2) {
			download.unmapMemory(mem, &src)
			if next != 0 {
				gst.miniUnref(next)
			}
			continue
		}
		ok := src.Data != nil && dst.Data != nil && src.Size <= dst.Size && src.Size <= 256<<20
		if ok {
			copyDownload(unsafe.Slice(dst.Data, src.Size), unsafe.Slice(src.Data, src.Size))
		}
		download.unmapMemory(next, &dst)
		download.unmapMemory(mem, &src)
		if ok {
			download.replace(buffer, i, next)
		} else {
			gst.miniUnref(next)
		}
	}
}

func copyDownload(dst, src []byte) {
	// MOVNTDQA requires aligned input. Use ordinary copies for both edges.
	head := min(len(src), int(-uintptr(unsafe.Pointer(unsafe.SliceData(src)))&63))
	copy(dst[:head], src[:head])
	n := (len(src) - head) &^ 63
	if n != 0 {
		copyLines(&dst[head], &src[head], uintptr(n))
	}
	copy(dst[head+n:], src[head+n:])
}

//go:noescape
func copyLines(dst, src *byte, n uintptr)
