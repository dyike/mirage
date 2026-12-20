//go:build ios

package mobilebackground

import (
	"log"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var (
	iosPiPOnce     sync.Once
	iosPiPReady    bool
	iosPiPPrepared atomic.Bool
	iosInPiP       atomic.Bool
	iosPiPStart    atomic.Bool
	iosPiPAuto     atomic.Bool
	iosPiPHasFrame atomic.Bool
	iosPiPLastPush atomic.Int64
	iosPiPRetries  atomic.Int32
	iosPiPWidth    atomic.Int32
	iosPiPHeight   atomic.Int32

	iosPiPDelegate   objc.ID
	iosPiPLayer      atomic.Uintptr // AVSampleBufferDisplayLayer
	iosPiPController objc.ID        // AVPictureInPictureController

	cmCreateFormatDesc func(uintptr, uintptr, *uintptr) int32
	cmCreateSampleBuf  func(uintptr, uintptr, uintptr, *cmTimingInfo, *uintptr) int32
	cmGetAttachments   func(uintptr, bool) uintptr
	cfDictSetValue     func(uintptr, uintptr, uintptr)
	cfRelease          func(uintptr)
	cmDisplayNowKey    uintptr
	cfBooleanTrue      uintptr

	cvCreatePixelBuf  func(uintptr, uintptr, uintptr, uint32, uintptr, *uintptr) int32
	cvLockBaseAddr    func(uintptr, uint64) int32
	cvGetBaseAddr     func(uintptr) uintptr
	cvGetBytesPerRow  func(uintptr) uintptr
	cvUnlockBaseAddr  func(uintptr, uint64) int32
	cvReleasePixelBuf func(uintptr)
	cvIOSurfaceAttrs  objc.ID
)

type cmTime struct {
	Value     int64
	Timescale int32
	Flags     uint32
	Epoch     int64
}

type cmTimeRange struct {
	Start    cmTime
	Duration cmTime
}

type cmTimingInfo struct {
	Duration              cmTime
	PresentationTimeStamp cmTime
	DecodeTimeStamp       cmTime
}

type cgRect struct{ X, Y, W, H float64 }

func initIOSPiP() {
	avkit, err := purego.Dlopen("/System/Library/Frameworks/AVKit.framework/AVKit", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil || avkit == 0 {
		return
	}
	_, _ = purego.Dlopen("/System/Library/Frameworks/AVFoundation.framework/AVFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	cm, err := purego.Dlopen("/System/Library/Frameworks/CoreMedia.framework/CoreMedia", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil || cm == 0 {
		return
	}
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil || cf == 0 {
		return
	}
	cv, _ := purego.Dlopen("/System/Library/Frameworks/CoreVideo.framework/CoreVideo", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if objc.GetClass("AVPictureInPictureController") == 0 ||
		objc.GetClass("AVPictureInPictureControllerContentSource") == 0 ||
		objc.GetClass("AVSampleBufferDisplayLayer") == 0 {
		return
	}
	if !objc.Send[bool](objc.ID(objc.GetClass("AVPictureInPictureController")), iosSel("isPictureInPictureSupported")) {
		return
	}
	purego.RegisterLibFunc(&cmCreateFormatDesc, cm, "CMVideoFormatDescriptionCreateForImageBuffer")
	purego.RegisterLibFunc(&cmCreateSampleBuf, cm, "CMSampleBufferCreateReadyWithImageBuffer")
	purego.RegisterLibFunc(&cmGetAttachments, cm, "CMSampleBufferGetSampleAttachmentsArray")
	purego.RegisterLibFunc(&cfDictSetValue, cf, "CFDictionarySetValue")
	purego.RegisterLibFunc(&cfRelease, cf, "CFRelease")
	if cv != 0 {
		purego.RegisterLibFunc(&cvCreatePixelBuf, cv, "CVPixelBufferCreate")
		purego.RegisterLibFunc(&cvLockBaseAddr, cv, "CVPixelBufferLockBaseAddress")
		purego.RegisterLibFunc(&cvGetBaseAddr, cv, "CVPixelBufferGetBaseAddress")
		purego.RegisterLibFunc(&cvGetBytesPerRow, cv, "CVPixelBufferGetBytesPerRow")
		purego.RegisterLibFunc(&cvUnlockBaseAddr, cv, "CVPixelBufferUnlockBaseAddress")
		purego.RegisterLibFunc(&cvReleasePixelBuf, cv, "CVPixelBufferRelease")
		if sym, err := purego.Dlsym(cv, "kCVPixelBufferIOSurfacePropertiesKey"); err == nil && sym != 0 {
			key := *(*objc.ID)(unsafe.Pointer(sym))
			empty := objc.ID(objc.GetClass("NSDictionary")).Send(iosSel("dictionary"))
			cvIOSurfaceAttrs = objc.ID(objc.GetClass("NSDictionary")).Send(iosSel("dictionaryWithObject:forKey:"), empty, key)
			cvIOSurfaceAttrs.Send(iosSel("retain"))
		}
	}
	if sym, err := purego.Dlsym(cm, "kCMSampleAttachmentKey_DisplayImmediately"); err == nil && sym != 0 {
		cmDisplayNowKey = *(*uintptr)(unsafe.Pointer(sym))
	}
	if sym, err := purego.Dlsym(cf, "kCFBooleanTrue"); err == nil && sym != 0 {
		cfBooleanTrue = *(*uintptr)(unsafe.Pointer(sym))
	}
	methods := []objc.MethodDef{
		{Cmd: iosSel("syncPiP"), Fn: func(_ objc.ID, _ objc.SEL) { iosSyncPiPMain() }},
		{Cmd: iosSel("stopPiP"), Fn: func(_ objc.ID, _ objc.SEL) {
			if iosPiPController != 0 && iosInPiP.Load() {
				iosPiPController.Send(iosSel("stopPictureInPicture"))
			}
		}},
		{Cmd: iosSel("pictureInPictureControllerDidStartPictureInPicture:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			log.Printf("mirage pip: didStart")
			iosInPiP.Store(true)
			notifyIOSState()
		}},
		{Cmd: iosSel("pictureInPictureControllerDidStopPictureInPicture:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			log.Printf("mirage pip: didStop")
			iosInPiP.Store(false)
			notifyIOSState()
		}},
		{Cmd: iosSel("pictureInPictureController:failedToStartPictureInPictureWithError:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID, errObj objc.ID) {
			desc := ""
			if errObj != 0 {
				if ns := errObj.Send(iosSel("localizedDescription")); ns != 0 {
					desc = objc.Send[string](ns, iosSel("UTF8String"))
				}
			}
			log.Printf("mirage pip: failedToStart err=%s", desc)
			iosInPiP.Store(false)
			notifyIOSState()
		}},
		{Cmd: iosSel("pictureInPictureController:setPlaying:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID, _ bool) {}},
		{Cmd: iosSel("pictureInPictureControllerTimeRangeForPlayback:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) cmTimeRange {
			// Live stream: start = 0 (valid), duration = +infinity (valid | positiveInfinity).
			return cmTimeRange{
				Start:    cmTime{Value: 0, Timescale: 1, Flags: 1},
				Duration: cmTime{Flags: 1 | 4},
			}
		}},
		{Cmd: iosSel("pictureInPictureControllerIsPlaybackPaused:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) bool { return !iosPiPPrepared.Load() }},
		{Cmd: iosSel("pictureInPictureController:didTransitionToRenderSize:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID, _ uint64) {}},
		{Cmd: iosSel("pictureInPictureController:skipByInterval:completionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID, _ cmTime, _ objc.ID) {}},
	}
	protocols := []*objc.Protocol{
		objc.GetProtocol("AVPictureInPictureControllerDelegate"),
		objc.GetProtocol("AVPictureInPictureSampleBufferPlaybackDelegate"),
	}
	cls, err := objc.RegisterClass("MiragePiPDelegate", objc.GetClass("NSObject"), protocols, nil, methods)
	if err != nil {
		log.Printf("mirage pip: RegisterClass failed: %v", err)
		return
	}
	iosPiPDelegate = objc.ID(cls).Send(iosSel("new"))
	iosPiPReady = true
	log.Printf("mirage pip: ready")
}

func iosKeyWindow() objc.ID {
	scenes := iosApplication().Send(iosSel("connectedScenes")).Send(iosSel("allObjects"))
	n := objc.Send[uintptr](scenes, iosSel("count"))
	for i := uintptr(0); i < n; i++ {
		scene := scenes.Send(iosSel("objectAtIndex:"), i)
		if !objc.Send[bool](scene, iosSel("isKindOfClass:"), objc.GetClass("UIWindowScene")) {
			continue
		}
		windows := scene.Send(iosSel("windows"))
		m := objc.Send[uintptr](windows, iosSel("count"))
		for j := uintptr(0); j < m; j++ {
			w := windows.Send(iosSel("objectAtIndex:"), j)
			if objc.Send[bool](w, iosSel("isKeyWindow")) {
				return w
			}
		}
	}
	return 0
}

func iosSyncPiPMain() {
	if !iosPiPReady {
		return
	}
	prepared := iosPiPPrepared.Load()
	if prepared && iosPiPController == 0 {
		win := iosKeyWindow()
		if win == 0 {
			return
		}
		// Configure playback audio session so iOS permits Picture-in-Picture.
		session := objc.ID(objc.GetClass("AVAudioSession")).Send(iosSel("sharedInstance"))
		session.Send(iosSel("setCategory:mode:options:error:"), iosString("AVAudioSessionCategoryPlayback"), iosString("AVAudioSessionModeMoviePlayback"), uintptr(1), uintptr(0))
		session.Send(iosSel("setActive:error:"), true, uintptr(0))

		layer := objc.ID(objc.GetClass("AVSampleBufferDisplayLayer")).Send(iosSel("alloc")).Send(iosSel("init"))
		layer.Send(iosSel("setFrame:"), iosPiPLayerRect())
		layer.Send(iosSel("setOpacity:"), float32(0.01))
		hostLayer := win.Send(iosSel("layer"))
		if rvc := win.Send(iosSel("rootViewController")); rvc != 0 {
			if view := rvc.Send(iosSel("view")); view != 0 {
				if vl := view.Send(iosSel("layer")); vl != 0 {
					hostLayer = vl
				}
			}
		}
		hostLayer.Send(iosSel("addSublayer:"), layer)
		iosPiPLayer.Store(uintptr(layer))

		src := objc.ID(objc.GetClass("AVPictureInPictureControllerContentSource")).Send(iosSel("alloc")).
			Send(iosSel("initWithSampleBufferDisplayLayer:playbackDelegate:"), layer, iosPiPDelegate)
		ctrl := objc.ID(objc.GetClass("AVPictureInPictureController")).Send(iosSel("alloc")).
			Send(iosSel("initWithContentSource:"), src)
		ctrl.Send(iosSel("setDelegate:"), iosPiPDelegate)
		ctrl.Send(iosSel("setRequiresLinearPlayback:"), true)
		iosPiPController = ctrl
	}
	if layerPtr := iosPiPLayer.Load(); layerPtr != 0 && prepared {
		objc.ID(layerPtr).Send(iosSel("setFrame:"), iosPiPLayerRect())
	}
	if iosPiPController != 0 {
		iosPiPController.Send(iosSel("setCanStartPictureInPictureAutomaticallyFromInline:"), prepared && iosPiPAuto.Load())
		if iosPiPHasFrame.Load() {
			iosPiPController.Send(iosSel("invalidatePlaybackState"))
		}
		if iosPiPStart.Load() && prepared && !iosInPiP.Load() {
			iosActivatePiPAudioSession()
			if objc.Send[bool](iosPiPController, iosSel("isPictureInPicturePossible")) {
				iosPiPStart.Store(false)
				iosPiPRetries.Store(0)
				iosPiPController.Send(iosSel("startPictureInPicture"))
			} else if iosPiPRetries.Add(1) <= 12 {
				iosPiPDelegate.Send(iosSel("performSelector:withObject:afterDelay:"), iosSel("syncPiP"), objc.ID(0), float64(0.15))
			} else {
				iosPiPStart.Store(false)
				iosPiPRetries.Store(0)
			}
		} else if !prepared {
			iosPiPStart.Store(false)
			iosPiPRetries.Store(0)
			iosPiPHasFrame.Store(false)
			if layerPtr := iosPiPLayer.Load(); layerPtr != 0 {
				objc.ID(layerPtr).Send(iosSel("flushAndRemoveImage"))
			}
			iosPiPController.Send(iosSel("invalidatePlaybackState"))
			if iosInPiP.Load() {
				iosPiPController.Send(iosSel("stopPictureInPicture"))
			} else {
				iosReleaseBackgroundAudio()
			}
		}
	}
}

func iosPiPLayerRect() cgRect {
	w, h := float64(iosPiPWidth.Load()), float64(iosPiPHeight.Load())
	if w > 0 && h > 0 {
		aspect := w / h
		if aspect < 0.4 {
			aspect = 0.4
		} else if aspect > 3.0 {
			aspect = 3.0
		}
		return cgRect{0, 0, 18 * aspect, 18}
	}
	return cgRect{0, 0, 32, 18}
}

func iosActivatePiPAudioSession() {
	cls := objc.GetClass("AVAudioSession")
	if cls == 0 {
		return
	}
	session := objc.ID(cls).Send(iosSel("sharedInstance"))
	session.Send(iosSel("setCategory:mode:options:error:"), iosString("AVAudioSessionCategoryPlayback"), iosString("AVAudioSessionModeMoviePlayback"), uintptr(1), uintptr(0))
	session.Send(iosSel("setActive:error:"), true, uintptr(0))
}

// Deactivate the playback audio session once the 5-minute background lease
// expires (when not actively in PiP) so UIBackgroundModes=audio cannot keep
// the process awake and draining battery indefinitely.
func iosReleaseBackgroundAudio() {
	if iosInPiP.Load() {
		return
	}
	cls := objc.GetClass("AVAudioSession")
	if cls == 0 {
		return
	}
	session := objc.ID(cls).Send(iosSel("sharedInstance"))
	session.Send(iosSel("setActive:withOptions:error:"), false, uintptr(1), uintptr(0))
}

func iosRestoreBackgroundAudio() {
	if iosPiPPrepared.Load() && iosPiPController != 0 {
		iosActivatePiPAudioSession()
	}
}

// ConfigurePictureInPicture prepares the PiP layer for a live session and sets
// nothing more: entry always requires EnterPictureInPicture. A zero size (or no
// session) tears the layer down and leaves PiP.
func ConfigurePictureInPicture(width, height int) {
	iosPiPOnce.Do(initIOSPiP)
	if !iosPiPReady {
		return
	}
	iosPiPWidth.Store(int32(width))
	iosPiPHeight.Store(int32(height))
	iosPiPPrepared.Store(width != 0 && height != 0)
	iosPiPDelegate.Send(iosSel("performSelectorOnMainThread:withObject:waitUntilDone:"), iosSel("syncPiP"), objc.ID(0), false)
}

func SetAutoPictureInPicture(enabled bool) {
	iosPiPAuto.Store(enabled)
	iosPiPOnce.Do(initIOSPiP)
	if !iosPiPReady {
		return
	}
	iosPiPDelegate.Send(iosSel("performSelectorOnMainThread:withObject:waitUntilDone:"), iosSel("syncPiP"), objc.ID(0), false)
}

func EnterPictureInPicture(width, height int) bool {
	iosPiPOnce.Do(initIOSPiP)
	if !iosPiPReady {
		return false
	}
	if width > 0 && height > 0 {
		iosPiPWidth.Store(int32(width))
		iosPiPHeight.Store(int32(height))
	}
	iosPiPPrepared.Store(true)
	iosPiPRetries.Store(0)
	iosPiPStart.Store(true)
	iosPiPDelegate.Send(iosSel("performSelectorOnMainThread:withObject:waitUntilDone:"), iosSel("syncPiP"), objc.ID(0), false)
	return true
}

func InPictureInPicture() bool {
	return iosInPiP.Load()
}

func StopPictureInPicture() {
	if !iosPiPReady {
		return
	}
	iosPiPStart.Store(false)
	iosPiPRetries.Store(0)
	iosPiPDelegate.Send(iosSel("performSelectorOnMainThread:withObject:waitUntilDone:"), iosSel("stopPiP"), objc.ID(0), false)
}

// PushPictureInPictureBuffer feeds a hardware-decoded CVPixelBuffer into the
// iOS AVSampleBufferDisplayLayer so Picture-in-Picture stays live.
func PushPictureInPictureBuffer(pixelBuffer uintptr) {
	layerPtr := iosPiPLayer.Load()
	if pixelBuffer == 0 || !iosPiPReady || !iosPiPPrepared.Load() || layerPtr == 0 {
		return
	}
	// As with CPU frames, seed the hidden layer only once.
	if iosPiPHasFrame.Load() && !iosInPiP.Load() && !iosPiPStart.Load() {
		return
	}
	layer := objc.ID(layerPtr)
	if objc.Send[int64](layer, iosSel("status")) == 2 {
		layer.Send(iosSel("flush"))
	}
	var desc uintptr
	if cmCreateFormatDesc(0, pixelBuffer, &desc) != 0 || desc == 0 {
		return
	}
	defer cfRelease(desc)
	timing := cmTimingInfo{
		Duration:              cmTime{Flags: 0},
		PresentationTimeStamp: cmTime{Value: 0, Timescale: 1, Flags: 1},
		DecodeTimeStamp:       cmTime{Flags: 0},
	}
	var sample uintptr
	if status := cmCreateSampleBuf(0, pixelBuffer, desc, &timing, &sample); status != 0 || sample == 0 {
		log.Printf("mirage pip: CMSampleBufferCreateReadyWithImageBuffer failed status=%d", status)
		return
	}
	defer cfRelease(sample)
	if cmDisplayNowKey != 0 && cfBooleanTrue != 0 {
		if arr := cmGetAttachments(sample, true); arr != 0 {
			dict := objc.Send[uintptr](objc.ID(arr), iosSel("objectAtIndex:"), uintptr(0))
			if dict != 0 {
				cfDictSetValue(dict, cmDisplayNowKey, cfBooleanTrue)
			}
		}
	}
	layer.Send(iosSel("enqueueSampleBuffer:"), sample)
	first := !iosPiPHasFrame.Swap(true)
	if first && iosPiPDelegate != 0 {
		iosPiPDelegate.Send(iosSel("performSelectorOnMainThread:withObject:waitUntilDone:"), iosSel("syncPiP"), objc.ID(0), false)
	}
}

// PushPictureInPictureRGBA converts a CPU-decoded RGBA/NRGBA framebuffer (used
// by standard VNC and image-mode sessions) into a BGRA CVPixelBuffer so iPadOS
// and iOS Picture-in-Picture stays live even without hardware video streaming.
func PushPictureInPictureRGBA(pix []byte, width, height, stride int) {
	if len(pix) == 0 || width <= 0 || height <= 0 || stride < width*4 {
		return
	}
	if !iosPiPReady || !iosPiPPrepared.Load() || iosPiPLayer.Load() == 0 || cvCreatePixelBuf == nil {
		return
	}
	// Seed one frame so AVPictureInPictureController marks PiP possible; while
	// not in PiP and not starting PiP, avoid per-frame CPU conversion.
	active := iosInPiP.Load() || iosPiPStart.Load()
	if !active && iosPiPHasFrame.Load() {
		return
	}
	now := time.Now().UnixNano()
	if active {
		last := iosPiPLastPush.Load()
		if now-last < int64(66*time.Millisecond) {
			return
		}
		if !iosPiPLastPush.CompareAndSwap(last, now) {
			return
		}
	}
	step := 1
	if width > 1280 {
		step = 2
	}
	dstW, dstH := width/step, height/step
	if dstW <= 0 || dstH <= 0 {
		return
	}
	const kCVPixelFormatType32BGRA = 0x42475241
	var pb uintptr
	if status := cvCreatePixelBuf(0, uintptr(dstW), uintptr(dstH), kCVPixelFormatType32BGRA, uintptr(cvIOSurfaceAttrs), &pb); status != 0 || pb == 0 {
		log.Printf("mirage pip: CVPixelBufferCreate failed status=%d", status)
		return
	}
	defer cvReleasePixelBuf(pb)
	if cvLockBaseAddr(pb, 0) != 0 {
		return
	}
	base := cvGetBaseAddr(pb)
	dstStride := int(cvGetBytesPerRow(pb))
	if base != 0 && dstStride >= dstW*4 {
		dst := unsafe.Slice((*byte)(unsafe.Pointer(base)), dstStride*dstH)
		for y := 0; y < dstH; y++ {
			srcOff := y * step * stride
			dstOff := y * dstStride
			if srcOff+width*4 > len(pix) {
				break
			}
			for x := 0; x < dstW; x++ {
				si := srcOff + x*step*4
				di := dstOff + x*4
				dst[di] = pix[si+2]
				dst[di+1] = pix[si+1]
				dst[di+2] = pix[si]
				dst[di+3] = 0xff
			}
		}
	}
	cvUnlockBaseAddr(pb, 0)
	PushPictureInPictureBuffer(pb)
	if iosPiPStart.Load() && !iosInPiP.Load() {
		iosPiPDelegate.Send(iosSel("performSelectorOnMainThread:withObject:waitUntilDone:"), iosSel("syncPiP"), objc.ID(0), false)
	}
}
