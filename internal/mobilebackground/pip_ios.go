//go:build ios

package mobilebackground

import (
	"sync"
	"sync/atomic"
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

	iosPiPDelegate   objc.ID
	iosPiPLayer      atomic.Uintptr // AVSampleBufferDisplayLayer
	iosPiPController objc.ID        // AVPictureInPictureController

	cmCreateFormatDesc func(uintptr, uintptr, *uintptr) int32
	cmCreateSampleBuf  func(uintptr, uintptr, bool, uintptr, uintptr, uintptr, *cmTimingInfo, *uintptr) int32
	cmGetAttachments   func(uintptr, bool) uintptr
	cfDictSetValue     func(uintptr, uintptr, uintptr)
	cfRelease          func(uintptr)
	cmDisplayNowKey    uintptr
	cfBooleanTrue      uintptr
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
	if sym, err := purego.Dlsym(cm, "kCMSampleAttachmentKey_DisplayImmediately"); err == nil && sym != 0 {
		cmDisplayNowKey = *(*uintptr)(unsafe.Pointer(sym))
	}
	if sym, err := purego.Dlsym(cf, "kCFBooleanTrue"); err == nil && sym != 0 {
		cfBooleanTrue = *(*uintptr)(unsafe.Pointer(sym))
	}
	methods := []objc.MethodDef{
		{Cmd: iosSel("syncPiP"), Fn: func(_ objc.ID, _ objc.SEL) { iosSyncPiPMain() }},
		{Cmd: iosSel("pictureInPictureControllerDidStartPictureInPicture:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			iosInPiP.Store(true)
		}},
		{Cmd: iosSel("pictureInPictureControllerDidStopPictureInPicture:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			iosInPiP.Store(false)
		}},
		{Cmd: iosSel("pictureInPictureController:failedToStartPictureInPictureWithError:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID, _ objc.ID) {
			iosInPiP.Store(false)
		}},
		{Cmd: iosSel("pictureInPictureController:setPlaying:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID, _ bool) {}},
		{Cmd: iosSel("pictureInPictureControllerTimeRangeForPlayback:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) cmTimeRange {
			// Live stream: start = 0 (valid), duration = +infinity (valid | positiveInfinity).
			return cmTimeRange{
				Start:    cmTime{Value: 0, Timescale: 1, Flags: 1},
				Duration: cmTime{Flags: 1 | 4},
			}
		}},
		{Cmd: iosSel("pictureInPictureControllerIsPlaybackPaused:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) bool { return false }},
		{Cmd: iosSel("pictureInPictureController:didTransitionToRenderSize:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID, _ uint64) {}},
		{Cmd: iosSel("pictureInPictureController:skipByInterval:completionHandler:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID, _ cmTime, _ objc.ID) {}},
	}
	protocols := []*objc.Protocol{
		objc.GetProtocol("AVPictureInPictureControllerDelegate"),
		objc.GetProtocol("AVPictureInPictureSampleBufferPlaybackDelegate"),
	}
	cls, err := objc.RegisterClass("MiragePiPDelegate", objc.GetClass("NSObject"), protocols, nil, methods)
	if err != nil {
		return
	}
	iosPiPDelegate = objc.ID(cls).Send(iosSel("new"))
	iosPiPReady = true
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
		layer.Send(iosSel("setFrame:"), cgRect{0, 0, 1, 1})
		layer.Send(iosSel("setOpacity:"), float32(0.01))
		win.Send(iosSel("layer")).Send(iosSel("addSublayer:"), layer)
		iosPiPLayer.Store(uintptr(layer))

		src := objc.ID(objc.GetClass("AVPictureInPictureControllerContentSource")).Send(iosSel("alloc")).
			Send(iosSel("initWithSampleBufferDisplayLayer:playbackDelegate:"), layer, iosPiPDelegate)
		ctrl := objc.ID(objc.GetClass("AVPictureInPictureController")).Send(iosSel("alloc")).
			Send(iosSel("initWithContentSource:"), src)
		ctrl.Send(iosSel("setDelegate:"), iosPiPDelegate)
		ctrl.Send(iosSel("setRequiresLinearPlayback:"), true)
		iosPiPController = ctrl
	}
	if iosPiPController != 0 {
		// Entering PiP stays an explicit user action; backgrounding the app must
		// keep the session in the ordinary keep-alive path.
		iosPiPController.Send(iosSel("setCanStartPictureInPictureAutomaticallyFromInline:"), false)
		if iosPiPStart.Swap(false) && prepared && !iosInPiP.Load() {
			iosActivatePiPAudioSession()
			iosPiPController.Send(iosSel("startPictureInPicture"))
		} else if !prepared {
			if iosInPiP.Load() {
				iosPiPController.Send(iosSel("stopPictureInPicture"))
			} else {
				iosReleaseBackgroundAudio()
			}
		}
	}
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
	iosPiPPrepared.Store(width != 0 && height != 0)
	iosPiPDelegate.Send(iosSel("performSelectorOnMainThread:withObject:waitUntilDone:"), iosSel("syncPiP"), objc.ID(0), false)
}

func EnterPictureInPicture(_, _ int) bool {
	iosPiPOnce.Do(initIOSPiP)
	if !iosPiPReady {
		return false
	}
	iosPiPPrepared.Store(true)
	iosPiPStart.Store(true)
	iosPiPDelegate.Send(iosSel("performSelectorOnMainThread:withObject:waitUntilDone:"), iosSel("syncPiP"), objc.ID(0), false)
	return true
}

func InPictureInPicture() bool {
	return iosInPiP.Load()
}

// PushPictureInPictureBuffer feeds a hardware-decoded CVPixelBuffer into the
// iOS AVSampleBufferDisplayLayer so Picture-in-Picture stays live.
func PushPictureInPictureBuffer(pixelBuffer uintptr) {
	layerPtr := iosPiPLayer.Load()
	if pixelBuffer == 0 || !iosPiPReady || !iosPiPPrepared.Load() || layerPtr == 0 {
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
		PresentationTimeStamp: cmTime{Flags: 0},
		DecodeTimeStamp:       cmTime{Flags: 0},
	}
	var sample uintptr
	if cmCreateSampleBuf(0, pixelBuffer, true, 0, 0, desc, &timing, &sample) != 0 || sample == 0 {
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
}
