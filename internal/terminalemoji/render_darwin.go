//go:build darwin || ios

package terminalemoji

import (
	"image"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

var (
	appleEmojiOnce  sync.Once
	appleEmojiReady bool

	cfStringCreateWithBytes func(allocator uintptr, bytes *byte, numBytes int, encoding uint32, isExternal bool) uintptr
	cfDictCreate            func(allocator uintptr, keys *uintptr, values *uintptr, numValues int, keyCallbacks, valueCallbacks uintptr) uintptr
	cfAttrStrCreate         func(allocator, str, attrs uintptr) uintptr
	cfRelease               func(uintptr)
	cfTypeDictKeyCB         uintptr
	cfTypeDictValCB         uintptr

	cgColorSpaceCreateRGB func() uintptr
	cgColorSpaceRelease   func(uintptr)
	cgBitmapCtxCreate     func(data unsafe.Pointer, width, height, bitsPerComponent, bytesPerRow uintptr, space uintptr, bitmapInfo uint32) uintptr
	cgCtxRelease          func(uintptr)
	cgCtxSetTextPos       func(ctx uintptr, x, y float64)

	ctFontCreateWithName func(name uintptr, size float64, matrix uintptr) uintptr
	ctLineCreate         func(attrStr uintptr) uintptr
	ctLineGetBounds      func(line uintptr, ascent, descent, leading *float64) float64
	ctLineDraw           func(line, ctx uintptr)
)

func initAppleEmoji() {
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil || cf == 0 {
		return
	}
	cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil || cg == 0 {
		return
	}
	ct, err := purego.Dlopen("/System/Library/Frameworks/CoreText.framework/CoreText", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil || ct == 0 {
		return
	}
	purego.RegisterLibFunc(&cfStringCreateWithBytes, cf, "CFStringCreateWithBytes")
	purego.RegisterLibFunc(&cfDictCreate, cf, "CFDictionaryCreate")
	purego.RegisterLibFunc(&cfAttrStrCreate, cf, "CFAttributedStringCreate")
	purego.RegisterLibFunc(&cfRelease, cf, "CFRelease")
	if sym, err := purego.Dlsym(cf, "kCFTypeDictionaryKeyCallBacks"); err == nil {
		cfTypeDictKeyCB = sym
	}
	if sym, err := purego.Dlsym(cf, "kCFTypeDictionaryValueCallBacks"); err == nil {
		cfTypeDictValCB = sym
	}

	purego.RegisterLibFunc(&cgColorSpaceCreateRGB, cg, "CGColorSpaceCreateDeviceRGB")
	purego.RegisterLibFunc(&cgColorSpaceRelease, cg, "CGColorSpaceRelease")
	purego.RegisterLibFunc(&cgBitmapCtxCreate, cg, "CGBitmapContextCreate")
	purego.RegisterLibFunc(&cgCtxRelease, cg, "CGContextRelease")
	purego.RegisterLibFunc(&cgCtxSetTextPos, cg, "CGContextSetTextPosition")

	purego.RegisterLibFunc(&ctFontCreateWithName, ct, "CTFontCreateWithName")
	purego.RegisterLibFunc(&ctLineCreate, ct, "CTLineCreateWithAttributedString")
	purego.RegisterLibFunc(&ctLineGetBounds, ct, "CTLineGetTypographicBounds")
	purego.RegisterLibFunc(&ctLineDraw, ct, "CTLineDraw")
	appleEmojiReady = true
}

func cfString(s string) uintptr {
	const kCFStringEncodingUTF8 = 0x08000100
	b := []byte(s)
	var ptr *byte
	if len(b) > 0 {
		ptr = &b[0]
	}
	return cfStringCreateWithBytes(0, ptr, len(b), kCFStringEncodingUTF8, false)
}

func Render(text string, size, width, height int) image.Image {
	if text == "" || size <= 0 || width <= 0 || height <= 0 {
		return nil
	}
	appleEmojiOnce.Do(initAppleEmoji)
	if !appleEmojiReady {
		return nil
	}

	fontName := cfString("AppleColorEmoji")
	if fontName == 0 {
		return nil
	}
	defer cfRelease(fontName)

	fontSize := float64(size) * 0.92
	font := ctFontCreateWithName(fontName, fontSize, 0)
	if font == 0 {
		return nil
	}
	defer cfRelease(font)

	str := cfString(text)
	if str == 0 {
		return nil
	}
	defer cfRelease(str)

	// kCTFontAttributeName is the CoreText font attribute key; its value is the
	// CFString "NSFont". Building the string avoids reinterpreting the dlsym
	// address of the constant, which would be an unsafe uintptr conversion.
	attrName := cfString("NSFont")
	if attrName == 0 {
		return nil
	}
	defer cfRelease(attrName)

	keys := [1]uintptr{attrName}
	vals := [1]uintptr{font}
	attrs := cfDictCreate(0, &keys[0], &vals[0], 1, cfTypeDictKeyCB, cfTypeDictValCB)
	if attrs == 0 {
		return nil
	}
	defer cfRelease(attrs)

	attrStr := cfAttrStrCreate(0, str, attrs)
	if attrStr == 0 {
		return nil
	}
	defer cfRelease(attrStr)

	line := ctLineCreate(attrStr)
	if line == 0 {
		return nil
	}
	defer cfRelease(line)

	img := image.NewRGBA(image.Rect(0, 0, width, height))
	space := cgColorSpaceCreateRGB()
	if space == 0 {
		return nil
	}
	defer cgColorSpaceRelease(space)

	const kCGImageAlphaPremultipliedLast = 1
	ctx := cgBitmapCtxCreate(unsafe.Pointer(&img.Pix[0]), uintptr(width), uintptr(height), 8, uintptr(img.Stride), space, kCGImageAlphaPremultipliedLast)
	if ctx == 0 {
		return nil
	}
	defer cgCtxRelease(ctx)

	var ascent, descent, leading float64
	lineW := ctLineGetBounds(line, &ascent, &descent, &leading)
	x := (float64(width) - lineW) / 2
	y := (float64(height)-(ascent+descent))/2 + descent
	cgCtxSetTextPos(ctx, x, y)
	ctLineDraw(line, ctx)
	return img
}
