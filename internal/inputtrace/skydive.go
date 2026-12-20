package inputtrace

import (
	"log"
	"os"
	"path/filepath"
	"sync"
)

// Only record operation metadata. Never pass transcripts, OCR text, URLs
// or clipboard values to this logger.
var controls = sync.OnceValue(func() *log.Logger {
	dir, err := os.UserCacheDir()
	if err != nil {
		return nil
	}
	dir = filepath.Join(dir, "mirage", "skydive")
	if os.MkdirAll(dir, 0700) != nil {
		return nil
	}
	path := filepath.Join(dir, "controls.log")
	if info, err := os.Stat(path); err == nil && info.Size() > 2<<20 {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return nil
	}
	return log.New(f, "", log.Ldate|log.Ltime|log.Lmicroseconds)
})

func Skydive(format string, args ...any) {
	if l := controls(); l != nil {
		l.Printf(format, args...)
	}
}
