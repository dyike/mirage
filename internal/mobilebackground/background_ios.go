//go:build ios

package mobilebackground

import (
	"errors"
	"sync"
	"sync/atomic"

	"github.com/ebitengine/purego/objc"
)

var iosActive, iosBackground, iosExpired atomic.Bool

// Each foreground interval has a separate channel. A quick switch back
// cannot hide a background transition from an in-flight permission request.
var foregroundMu sync.Mutex
var foregroundDone = make(chan struct{})

func setIOSBackground(background bool) {
	foregroundMu.Lock()
	defer foregroundMu.Unlock()
	if iosBackground.Swap(background) == background {
		return
	}
	if background {
		close(foregroundDone)
	} else {
		foregroundDone = make(chan struct{})
	}
}

func ForegroundDone() <-chan struct{} {
	foregroundMu.Lock()
	defer foregroundMu.Unlock()
	return foregroundDone
}

const iosBackgroundLeaseSeconds = 300 // 5 minutes

var iosLoad sync.Once
var iosLoadError error
var iosObserver objc.ID
var iosTask = ^uintptr(0)    // UIBackgroundTaskInvalid
var iosExpiration objc.Block // retained for the observer's process lifetime

func iosSel(name string) objc.SEL { return objc.RegisterName(name) }
func iosString(value string) objc.ID {
	return objc.ID(objc.GetClass("NSString")).Send(iosSel("stringWithUTF8String:"), value)
}
func iosApplication() objc.ID {
	return objc.ID(objc.GetClass("UIApplication")).Send(iosSel("sharedApplication"))
}

// These functions run on UIKit's main thread through notifications/selectors.
func iosKeepScreenOn(foreground bool) {
	iosApplication().Send(iosSel("setIdleTimerDisabled:"), foreground && iosActive.Load())
}

func iosEndLease() {
	objc.ID(objc.GetClass("NSObject")).Send(iosSel("cancelPreviousPerformRequestsWithTarget:selector:object:"), iosObserver, iosSel("expireSessionLease"), objc.ID(0))
	if iosTask != ^uintptr(0) {
		iosApplication().Send(iosSel("endBackgroundTask:"), iosTask)
		iosTask = ^uintptr(0)
	}
}
func iosExpireLease() {
	if iosActive.Load() && iosBackground.Load() {
		iosExpired.Store(true)
	}
	// UIKit requires completion even if expiration races a foreground return.
	iosEndLease()
	iosReleaseBackgroundAudio()
}
func iosBeginLease() {
	if !iosActive.Load() || iosExpired.Load() || iosTask != ^uintptr(0) {
		return
	}
	iosTask = objc.Send[uintptr](iosApplication(), iosSel("beginBackgroundTaskWithName:expirationHandler:"), iosString("Mirage remote session"), iosExpiration)
	if iosTask == ^uintptr(0) {
		iosExpired.Store(true)
		iosReleaseBackgroundAudio()
		return
	}
	iosObserver.Send(iosSel("performSelector:withObject:afterDelay:"), iosSel("expireSessionLease"), objc.ID(0), float64(iosBackgroundLeaseSeconds))
}

func loadIOSKeeper() {
	if objc.GetClass("UIApplication") == 0 {
		iosLoadError = errors.New("UIKit background execution unavailable")
		return
	}
	registered := false // main thread only
	class, err := objc.RegisterClass("MirageSessionLease", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: iosSel("updateSessionLease"), Fn: func(_ objc.ID, _ objc.SEL) {
			if !registered {
				center := objc.ID(objc.GetClass("NSNotificationCenter")).Send(iosSel("defaultCenter"))
				for _, pair := range [][2]string{
					{"UIApplicationWillResignActiveNotification", "prepareSessionBackground:"},
					{"UIApplicationDidEnterBackgroundNotification", "sessionEnteredBackground:"},
					{"UIApplicationWillEnterForegroundNotification", "sessionEnteredForeground:"},
					{"UIApplicationDidBecomeActiveNotification", "sessionEnteredForeground:"},
				} {
					center.Send(iosSel("addObserver:selector:name:object:"), iosObserver, iosSel(pair[1]), iosString(pair[0]), objc.ID(0))
				}
				registered = true
			}
			state := objc.Send[uintptr](iosApplication(), iosSel("applicationState"))
			setIOSBackground(state == 2)
			iosKeepScreenOn(state == 0) // UIApplicationStateActive
			if iosActive.Load() && iosBackground.Load() {
				iosBeginLease()
			} else {
				iosEndLease()
			}
		}},
		{Cmd: iosSel("prepareSessionBackground:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			iosKeepScreenOn(false)
			iosBeginLease()
		}},
		{Cmd: iosSel("sessionEnteredBackground:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			iosKeepScreenOn(false)
			setIOSBackground(true)
			iosBeginLease()
		}},
		{Cmd: iosSel("sessionEnteredForeground:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			setIOSBackground(false)
			iosEndLease()
			iosExpired.Store(false)
			iosRestoreBackgroundAudio()
			iosKeepScreenOn(objc.Send[uintptr](iosApplication(), iosSel("applicationState")) == 0)
		}},
		{Cmd: iosSel("expireSessionLease"), Fn: func(_ objc.ID, _ objc.SEL) { iosExpireLease() }},
	})
	if err != nil {
		iosLoadError = err
		return
	}
	iosObserver = objc.ID(class).Send(iosSel("new"))
	iosExpiration = objc.NewBlock(func(_ objc.Block) { iosExpireLease() })
}

func SetActive(active bool) error {
	iosLoad.Do(loadIOSKeeper)
	if iosLoadError != nil {
		return iosLoadError
	}
	iosActive.Store(active)
	if active {
		iosExpired.Store(false)
	}
	// Never wait for the UIKit main thread while holding the Go frame lock.
	iosObserver.Send(iosSel("performSelectorOnMainThread:withObject:waitUntilDone:"), iosSel("updateSessionLease"), objc.ID(0), false)
	return nil
}

func State() (background, expired bool) { return iosBackground.Load(), iosExpired.Load() }
