//go:build ios

package systemclipboard

import (
	"errors"
	"runtime"
	"sync"
	"unsafe"

	"github.com/dyike/mirage/internal/clip"
	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type iosClipboard struct {
	queue         uintptr
	dispatch      func(uintptr, objc.Block)
	png           func(objc.ID) objc.ID
	width, height func(uintptr) uintptr
	snapshot      clipboardSnapshot
}

var loadIOSClipboard = sync.OnceValues(func() (*iosClipboard, error) {
	uikit, err := purego.Dlopen("/System/Library/Frameworks/UIKit.framework/UIKit", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, err
	}
	dispatch, err := purego.Dlopen("/usr/lib/system/libdispatch.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, err
	}
	graphics, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, err
	}
	b := &iosClipboard{}
	b.queue, err = purego.Dlsym(dispatch, "_dispatch_main_q")
	if err != nil {
		return nil, err
	}
	purego.RegisterLibFunc(&b.dispatch, dispatch, "dispatch_sync")
	purego.RegisterLibFunc(&b.png, uikit, "UIImagePNGRepresentation")
	purego.RegisterLibFunc(&b.width, graphics, "CGImageGetWidth")
	purego.RegisterLibFunc(&b.height, graphics, "CGImageGetHeight")
	return b, nil
})

// UIKit clipboard access runs on the main thread; the input sender waits
// outside the UI lock and keeps clipboard publication ordered before paste.
func withIOSClipboard(fn func(*iosClipboard, objc.ID) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	b, err := loadIOSClipboard()
	if err != nil {
		return err
	}
	work := func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
		defer pool.Send(objc.RegisterName("drain"))
		board := objc.ID(objc.GetClass("UIPasteboard")).Send(objc.RegisterName("generalPasteboard"))
		if board == 0 {
			err = errors.New("iOS clipboard unavailable")
			return
		}
		err = fn(b, board)
	}
	if objc.Send[bool](objc.ID(objc.GetClass("NSThread")), objc.RegisterName("isMainThread")) {
		work()
	} else {
		block := objc.NewBlock(func(_ objc.Block) { work() })
		defer block.Release()
		b.dispatch(b.queue, block)
	}
	return err
}

func iosString(value string) objc.ID {
	return objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), value)
}

func Read() (clip.Content, error) {
	var content clip.Content
	err := withIOSClipboard(func(b *iosClipboard, board objc.ID) error {
		sel := objc.RegisterName
		revision := objc.Send[int](board, sel("changeCount"))
		var data objc.ID
		if objc.Send[bool](board, sel("hasImages")) {
			content.MIME = clip.PNG
			data = board.Send(sel("dataForPasteboardType:"), iosString("public.png"))
			if data == 0 {
				image := board.Send(sel("image"))
				cgImage := uintptr(image.Send(sel("CGImage")))
				if cgImage == 0 {
					return clip.ErrUnsupported
				}
				if uint64(b.width(cgImage))*uint64(b.height(cgImage)) > clip.MaxPixels {
					return errors.New("clipboard image exceeds 32 megapixels")
				}
				data = b.png(image)
			}
		} else if objc.Send[bool](board, sel("hasStrings")) {
			content.MIME = clip.Text
			data = board.Send(sel("string")).Send(sel("dataUsingEncoding:"), uintptr(4)) // NSUTF8StringEncoding
		}
		if data == 0 {
			return clip.ErrUnsupported
		}
		size := objc.Send[uintptr](data, sel("length"))
		if size > clip.MaxBytes {
			return errors.New("clipboard exceeds 32 MiB")
		}
		if size > 0 {
			pointer := uintptr(data.Send(sel("bytes")))
			if pointer == 0 {
				return errors.New("iOS clipboard bytes unavailable")
			}
			content.Data = append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(pointer)), int(size))...)
		}
		if revision == objc.Send[int](board, sel("changeCount")) {
			b.snapshot.remember(revision, content)
		}
		return nil
	})
	return content, err
}

// Inspect only revision metadata during focus, touches and remote updates.
// Reading string/image/data here can raise iPadOS's paste permission alert.
func ReadForSync() (clip.Content, error) {
	var content clip.Content
	err := withIOSClipboard(func(b *iosClipboard, board objc.ID) error {
		var err error
		content, err = b.snapshot.recall(objc.Send[int](board, objc.RegisterName("changeCount")), board.Send(objc.RegisterName("numberOfItems")) == 0)
		return err
	})
	return content, err
}

// Revision identifies local clipboard changes without reading their contents.
func Revision() (int, bool) {
	var revision int
	err := withIOSClipboard(func(_ *iosClipboard, board objc.ID) error {
		revision = objc.Send[int](board, objc.RegisterName("changeCount"))
		return nil
	})
	return revision, err == nil
}

func Write(content clip.Content) error {
	content, err := content.Normalize()
	if err != nil {
		return err
	}
	return withIOSClipboard(func(b *iosClipboard, board objc.ID) error {
		sel := objc.RegisterName
		pointer := unsafe.Pointer(unsafe.SliceData(content.Data))
		if content.MIME == clip.PNG {
			data := objc.ID(objc.GetClass("NSData")).Send(sel("dataWithBytes:length:"), pointer, uintptr(len(content.Data)))
			board.Send(sel("setData:forPasteboardType:"), data, iosString("public.png"))
		} else {
			text := objc.ID(objc.GetClass("NSString")).Send(sel("alloc")).Send(sel("initWithBytes:length:encoding:"), pointer, uintptr(len(content.Data)), uintptr(4))
			if text == 0 {
				return errors.New("clipboard is not UTF-8")
			}
			board.Send(sel("setString:"), text)
			text.Send(sel("release"))
		}
		b.snapshot.remember(objc.Send[int](board, sel("changeCount")), content)
		runtime.KeepAlive(content.Data)
		return nil
	})
}
