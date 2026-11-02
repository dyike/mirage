//go:build ios

package nativefield

/*
#cgo LDFLAGS: -framework UIKit -framework Foundation
void mirageFieldLayout(void *bytes,int length);
*/
import "C"
import "unsafe"

func present(data []byte) { C.mirageFieldLayout(unsafe.Pointer(&data[0]), C.int(len(data))) }

//export mirageFieldEdit
func mirageFieldEdit(token C.int, data unsafe.Pointer, length C.int, submit C.int) {
	edited(int(token), C.GoStringN((*C.char)(data), length), submit != 0)
}

//export mirageFieldFocus
func mirageFieldFocus(token, active C.int) { focusChanged(int(token), active != 0) }
