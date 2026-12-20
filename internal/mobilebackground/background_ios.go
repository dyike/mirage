//go:build ios

package mobilebackground

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ebitengine/purego/objc"
)

var iosActive, iosBackground, iosExpired atomic.Bool

var iosStateChange struct {
	mu      sync.Mutex
	handler func(background, expired bool)
	bg, exp bool
	dirty   bool
	running bool
}

// SetOnChange registers a callback invoked off the UIKit main thread whenever
// background or expiry state changes, so sessions tear down even when no UI
// frames are rendering in the background.
func SetOnChange(fn func(background, expired bool)) {
	iosStateChange.mu.Lock()
	iosStateChange.handler = fn
	iosStateChange.mu.Unlock()
}

func notifyIOSState() {
	bg, exp := iosBackground.Load(), iosExpired.Load()
	iosStateChange.mu.Lock()
	iosStateChange.bg, iosStateChange.exp = bg, exp
	iosStateChange.dirty = true
	if iosStateChange.handler == nil || iosStateChange.running {
		iosStateChange.mu.Unlock()
		return
	}
	iosStateChange.running = true
	iosStateChange.mu.Unlock()
	go func() {
		for {
			iosStateChange.mu.Lock()
			if !iosStateChange.dirty || iosStateChange.handler == nil {
				iosStateChange.running = false
				iosStateChange.mu.Unlock()
				return
			}
			fn, b, e := iosStateChange.handler, iosStateChange.bg, iosStateChange.exp
			iosStateChange.dirty = false
			iosStateChange.mu.Unlock()
			fn(b, e)
		}
	}()
}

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
var iosLeaseTimer *time.Timer
var iosLeaseMu sync.Mutex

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

func iosStopLeaseTimer() {
	iosLeaseMu.Lock()
	if iosLeaseTimer != nil {
		iosLeaseTimer.Stop()
		iosLeaseTimer = nil
	}
	iosLeaseMu.Unlock()
}

func iosStartLeaseTimer() {
	iosLeaseMu.Lock()
	if iosLeaseTimer != nil {
		iosLeaseTimer.Stop()
	}
	iosLeaseTimer = time.AfterFunc(time.Duration(iosBackgroundLeaseSeconds)*time.Second, func() {
		if iosObserver != 0 {
			iosObserver.Send(iosSel("performSelectorOnMainThread:withObject:waitUntilDone:"), iosSel("expireSessionLease"), objc.ID(0), false)
		}
	})
	iosLeaseMu.Unlock()
}

func iosEndTask() {
	if iosTask != ^uintptr(0) {
		iosApplication().Send(iosSel("endBackgroundTask:"), iosTask)
		iosTask = ^uintptr(0)
	}
}

func iosEndLease() {
	iosStopLeaseTimer()
	objc.ID(objc.GetClass("NSObject")).Send(iosSel("cancelPreviousPerformRequestsWithTarget:selector:object:"), iosObserver, iosSel("expireSessionLease"), objc.ID(0))
	iosEndTask()
}
func iosExpireLease() {
	if iosActive.Load() && iosBackground.Load() {
		iosExpired.Store(true)
	}
	// UIKit requires completion even if expiration races a foreground return.
	iosEndLease()
	iosReleaseBackgroundAudio()
	notifyIOSState()
}
func iosBeginLease() {
	if !iosActive.Load() || iosExpired.Load() || iosTask != ^uintptr(0) {
		return
	}
	iosTask = objc.Send[uintptr](iosApplication(), iosSel("beginBackgroundTaskWithName:expirationHandler:"), iosString("Mirage remote session"), iosExpiration)
	if iosTask == ^uintptr(0) {
		iosExpired.Store(true)
		iosReleaseBackgroundAudio()
		notifyIOSState()
		return
	}
	iosStartLeaseTimer()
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
			if iosBackground.Load() != (state == 2) {
				setIOSBackground(state == 2)
				notifyIOSState()
			}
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
			notifyIOSState()
		}},
		{Cmd: iosSel("sessionEnteredForeground:"), Fn: func(_ objc.ID, _ objc.SEL, _ objc.ID) {
			setIOSBackground(false)
			iosEndLease()
			iosExpired.Store(false)
			iosRestoreBackgroundAudio()
			iosKeepScreenOn(objc.Send[uintptr](iosApplication(), iosSel("applicationState")) == 0)
			notifyIOSState()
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
