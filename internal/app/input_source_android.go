package app

import "github.com/dyike/mirage/internal/nativefield"

func switchInputSource(done func(error)) {
	nativefield.ShowInputMethodPicker()
	done(nil)
}
