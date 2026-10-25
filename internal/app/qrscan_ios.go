//go:build ios

package app

import (
	"errors"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/dyike/mirage/internal/ui"
)

// scanQR presents a full-screen camera that reads one QR code, through
// AVFoundation's metadata output. All UIKit and capture work runs on the
// main thread; done runs on its own goroutine.
func scanQR(done func(text string, err error)) {
	qrOnce.Do(qrInit)
	if qrErr != nil {
		go done("", qrErr)
		return
	}
	qrMu.Lock()
	busy := qrDone != nil
	if !busy {
		qrDone = done
	}
	qrMu.Unlock()
	if busy {
		go done("", errors.New("the camera is already open"))
		return
	}
	qrScanner.Send(iosInputSel("performSelectorOnMainThread:withObject:waitUntilDone:"), iosInputSel("present"), objc.ID(0), false)
}

var (
	qrOnce    sync.Once
	qrErr     error
	qrScanner objc.ID // the delegate and button target; lives for the process
	qrQueue   uintptr // the main dispatch queue
	qrVideo   objc.ID // AVMediaTypeVideo
	qrType    objc.ID // AVMetadataObjectTypeQRCode
	qrFill    objc.ID // AVLayerVideoGravityResizeAspectFill

	qrMu   sync.Mutex
	qrDone func(string, error) // set while the camera is open

	// Main thread only.
	qrController objc.ID
	qrSession    objc.ID
)

func qrInit() {
	av, err := purego.Dlopen("/System/Library/Frameworks/AVFoundation.framework/AVFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		qrErr = errors.New("the camera isn't available: " + err.Error())
		return
	}
	constant := func(name string) objc.ID {
		address, err := purego.Dlsym(av, name)
		if err != nil {
			qrErr = errors.New("the camera isn't available: " + err.Error())
			return 0
		}
		return **(**objc.ID)(unsafe.Pointer(&address))
	}
	qrVideo, qrType, qrFill = constant("AVMediaTypeVideo"), constant("AVMetadataObjectTypeQRCode"), constant("AVLayerVideoGravityResizeAspectFill")
	if qrErr != nil {
		return
	}
	dispatch, err := purego.Dlopen("/usr/lib/system/libdispatch.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err == nil {
		qrQueue, err = purego.Dlsym(dispatch, "_dispatch_main_q")
	}
	if err != nil {
		qrErr = errors.New("the camera isn't available: " + err.Error())
		return
	}

	// A view whose backing layer is the camera preview: it fills the view
	// as the view resizes, with no frames to manage.
	preview, err := objc.RegisterClass("MirageQRPreview", objc.GetClass("UIView"), nil, nil, nil)
	if err == nil && !objc.ID(preview).Class().AddMethod(iosInputSel("layerClass"), objc.NewIMP(func(_ objc.ID, _ objc.SEL) objc.ID {
		return objc.ID(objc.GetClass("AVCaptureVideoPreviewLayer"))
	}), "#@:") {
		err = errors.New("layerClass")
	}
	if err != nil {
		qrErr = errors.New("the camera isn't available: " + err.Error())
		return
	}
	scanner, err := objc.RegisterClass("MirageQRScanner", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		{Cmd: iosInputSel("present"), Fn: func(_ objc.ID, _ objc.SEL) { qrPresent() }},
		{Cmd: iosInputSel("cancel"), Fn: func(_ objc.ID, _ objc.SEL) { qrFinish("", ui.ErrScanCancelled) }},
		{Cmd: iosInputSel("captureOutput:didOutputMetadataObjects:fromConnection:"), Fn: func(_ objc.ID, _ objc.SEL, _, objects, _ objc.ID) {
			for i, n := uintptr(0), uintptr(objects.Send(iosInputSel("count"))); i < n; i++ {
				object := objects.Send(iosInputSel("objectAtIndex:"), i)
				if byte(object.Send(iosInputSel("respondsToSelector:"), iosInputSel("stringValue"))) == 0 {
					continue
				}
				if value := object.Send(iosInputSel("stringValue")); value != 0 {
					qrFinish(objc.Send[string](value, iosInputSel("UTF8String")), nil)
					return
				}
			}
		}},
	})
	if err != nil {
		qrErr = errors.New("the camera isn't available: " + err.Error())
		return
	}
	qrScanner = objc.ID(scanner).Send(iosInputSel("new"))
}

// AVAuthorizationStatus
const (
	qrNotDetermined = 0
	qrAuthorized    = 3
)

func qrPresent() {
	if qrController != 0 {
		return
	}
	device := objc.ID(objc.GetClass("AVCaptureDevice"))
	switch device.Send(iosInputSel("authorizationStatusForMediaType:"), qrVideo) {
	case qrAuthorized:
	case qrNotDetermined:
		var block objc.Block
		block = objc.NewBlock(func(_ objc.Block, granted bool) {
			block.Release()
			if !granted {
				qrFinish("", errors.New("camera access is off; allow it in Settings › Mirage"))
				return
			}
			qrScanner.Send(iosInputSel("performSelectorOnMainThread:withObject:waitUntilDone:"), iosInputSel("present"), objc.ID(0), false)
		})
		device.Send(iosInputSel("requestAccessForMediaType:completionHandler:"), qrVideo, block)
		return
	default:
		qrFinish("", errors.New("camera access is off; allow it in Settings › Mirage"))
		return
	}
	camera := device.Send(iosInputSel("defaultDeviceWithMediaType:"), qrVideo)
	if camera == 0 {
		qrFinish("", errors.New("this device has no camera"))
		return
	}
	input := objc.ID(objc.GetClass("AVCaptureDeviceInput")).Send(iosInputSel("deviceInputWithDevice:error:"), camera, objc.ID(0))
	session := objc.ID(objc.GetClass("AVCaptureSession")).Send(iosInputSel("new"))
	if input == 0 || byte(session.Send(iosInputSel("canAddInput:"), input)) == 0 {
		session.Send(iosInputSel("release"))
		qrFinish("", errors.New("couldn't open the camera"))
		return
	}
	session.Send(iosInputSel("addInput:"), input)
	output := objc.ID(objc.GetClass("AVCaptureMetadataOutput")).Send(iosInputSel("new"))
	if byte(session.Send(iosInputSel("canAddOutput:"), output)) == 0 {
		output.Send(iosInputSel("release"))
		session.Send(iosInputSel("release"))
		qrFinish("", errors.New("couldn't read codes from the camera"))
		return
	}
	session.Send(iosInputSel("addOutput:"), output)
	output.Send(iosInputSel("release"))
	output.Send(iosInputSel("setMetadataObjectsDelegate:queue:"), qrScanner, qrQueue)
	// Only after addOutput: the types available depend on the session.
	output.Send(iosInputSel("setMetadataObjectTypes:"), objc.ID(objc.GetClass("NSArray")).Send(iosInputSel("arrayWithObject:"), qrType))

	view := objc.ID(objc.GetClass("MirageQRPreview")).Send(iosInputSel("new"))
	view.Send(iosInputSel("setBackgroundColor:"), objc.ID(objc.GetClass("UIColor")).Send(iosInputSel("blackColor")))
	layer := view.Send(iosInputSel("layer"))
	layer.Send(iosInputSel("setSession:"), session)
	layer.Send(iosInputSel("setVideoGravity:"), qrFill)

	white := objc.ID(objc.GetClass("UIColor")).Send(iosInputSel("whiteColor"))
	cancel := objc.ID(objc.GetClass("UIButton")).Send(iosInputSel("buttonWithType:"), 1) // UIButtonTypeSystem
	cancel.Send(iosInputSel("setTitle:forState:"), iosInputString("Cancel"), 0)
	cancel.Send(iosInputSel("setTitleColor:forState:"), white, 0)
	cancel.Send(iosInputSel("addTarget:action:forControlEvents:"), qrScanner, iosInputSel("cancel"), 1<<6) // TouchUpInside
	hint := objc.ID(objc.GetClass("UILabel")).Send(iosInputSel("new"))
	hint.Send(iosInputSel("setText:"), iosInputString("Point the camera at a WireGuard QR code"))
	hint.Send(iosInputSel("setTextColor:"), white)
	hint.Send(iosInputSel("setTextAlignment:"), 1) // center
	hint.Send(iosInputSel("setNumberOfLines:"), 0)
	guide := view.Send(iosInputSel("safeAreaLayoutGuide"))
	for _, v := range []objc.ID{cancel, hint} {
		v.Send(iosInputSel("setTranslatesAutoresizingMaskIntoConstraints:"), false)
		view.Send(iosInputSel("addSubview:"), v)
	}
	hint.Send(iosInputSel("release"))
	constrain := func(a, b objc.ID, constant float64) {
		a.Send(iosInputSel("constraintEqualToAnchor:constant:"), b, constant).Send(iosInputSel("setActive:"), true)
	}
	anchor := func(v objc.ID, name string) objc.ID { return v.Send(iosInputSel(name)) }
	constrain(anchor(cancel, "topAnchor"), anchor(guide, "topAnchor"), 8)
	constrain(anchor(cancel, "leadingAnchor"), anchor(guide, "leadingAnchor"), 16)
	constrain(anchor(hint, "bottomAnchor"), anchor(guide, "bottomAnchor"), -24)
	constrain(anchor(hint, "leadingAnchor"), anchor(guide, "leadingAnchor"), 24)
	constrain(anchor(hint, "trailingAnchor"), anchor(guide, "trailingAnchor"), -24)

	controller := objc.ID(objc.GetClass("UIViewController")).Send(iosInputSel("new"))
	controller.Send(iosInputSel("setView:"), view)
	view.Send(iosInputSel("release"))
	// Over full screen: covers everything and can't be swiped away, yet
	// leaves Gio's view in place. Plain full screen removes it, and Gio's
	// controller takes viewDidDisappear for the window's destruction: the
	// app would exit.
	controller.Send(iosInputSel("setModalPresentationStyle:"), 5) // UIModalPresentationOverFullScreen
	top := qrTopController()
	if top == 0 {
		controller.Send(iosInputSel("release"))
		session.Send(iosInputSel("release"))
		qrFinish("", errors.New("couldn't show the camera"))
		return
	}
	qrController, qrSession = controller, session
	top.Send(iosInputSel("presentViewController:animated:completion:"), controller, true, objc.ID(0))
	// startRunning blocks until the camera is up; keep it off the main thread.
	session.Send(iosInputSel("performSelectorInBackground:withObject:"), iosInputSel("startRunning"), objc.ID(0))
}

// qrTopController is the controller presenting on top of the app's window.
func qrTopController() objc.ID {
	app := objc.ID(objc.GetClass("UIApplication")).Send(iosInputSel("sharedApplication"))
	scenes := app.Send(iosInputSel("connectedScenes")).Send(iosInputSel("allObjects"))
	var root objc.ID
	for i, n := uintptr(0), uintptr(scenes.Send(iosInputSel("count"))); i < n && root == 0; i++ {
		scene := scenes.Send(iosInputSel("objectAtIndex:"), i)
		if byte(scene.Send(iosInputSel("respondsToSelector:"), iosInputSel("windows"))) == 0 {
			continue
		}
		windows := scene.Send(iosInputSel("windows"))
		for j, m := uintptr(0), uintptr(windows.Send(iosInputSel("count"))); j < m; j++ {
			window := windows.Send(iosInputSel("objectAtIndex:"), j)
			if byte(window.Send(iosInputSel("isKeyWindow"))) != 0 || root == 0 {
				root = window.Send(iosInputSel("rootViewController"))
			}
		}
	}
	for root != 0 {
		next := root.Send(iosInputSel("presentedViewController"))
		if next == 0 {
			break
		}
		root = next
	}
	return root
}

// qrFinish closes the camera and reports once. Main thread, except for a
// refused permission, which arrives on another queue and never opened it.
func qrFinish(text string, err error) {
	if qrController != 0 {
		session := qrSession
		session.Send(iosInputSel("performSelectorInBackground:withObject:"), iosInputSel("stopRunning"), objc.ID(0))
		qrController.Send(iosInputSel("dismissViewControllerAnimated:completion:"), true, objc.ID(0))
		qrController.Send(iosInputSel("release"))
		qrController, qrSession = 0, 0
		// The background stopRunning holds its own reference.
		session.Send(iosInputSel("release"))
	}
	qrMu.Lock()
	done := qrDone
	qrDone = nil
	qrMu.Unlock()
	if done != nil {
		go done(text, err)
	}
}
