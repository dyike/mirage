//go:build ios

package audio

import (
	"runtime"
	"strings"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var outputOnce sync.Once
var outputError error

// CurrentOutput reads the existing session. It deliberately does not set a
// category, activate a session, change volume, or override the user's route.
func CurrentOutput() OutputStatus {
	outputOnce.Do(func() {
		_, outputError = purego.Dlopen("/System/Library/Frameworks/AVFAudio.framework/AVFAudio", purego.RTLD_NOW|purego.RTLD_LOCAL)
	})
	if outputError != nil {
		return OutputStatus{Error: outputError.Error()}
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	sel := objc.RegisterName
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(sel("new"))
	defer pool.Send(sel("drain"))
	class := objc.GetClass("AVAudioSession")
	if class == 0 {
		return OutputStatus{Error: "AVAudioSession class unavailable"}
	}
	session := objc.ID(class).Send(sel("sharedInstance"))
	if session == 0 {
		return OutputStatus{Error: "AVAudioSession instance unavailable"}
	}
	str := func(value objc.ID) string {
		if value == 0 {
			return ""
		}
		return objc.Send[string](value, sel("UTF8String"))
	}
	outputs := session.Send(sel("currentRoute")).Send(sel("outputs"))
	var ports []string
	for i, count := uintptr(0), uintptr(outputs.Send(sel("count"))); i < count; i++ {
		port := outputs.Send(sel("objectAtIndex:"), i)
		// Use port types, not personal device names or route UIDs.
		ports = append(ports, str(port.Send(sel("portType"))))
	}
	return OutputStatus{Available: true, Category: str(session.Send(sel("category"))), Mode: str(session.Send(sel("mode"))),
		Route: strings.Join(ports, ", "), Volume: objc.Send[float32](session, sel("outputVolume"))}
}
