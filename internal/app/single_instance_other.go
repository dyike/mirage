//go:build !linux || android

package app

func acquireSingleInstance() (func(), bool) { return func() {}, true }
