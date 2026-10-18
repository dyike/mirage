package session

import (
	"io"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
)

var (
	traceOnce sync.Once
	traceFile *os.File
)

// traceWriter returns the file named by MIRAGE_TRACE, which then receives
// every update rectangle the server sends; nil when unset.
func traceWriter() io.Writer {
	path := os.Getenv("MIRAGE_TRACE")
	if path == "" {
		return nil
	}
	traceOnce.Do(func() {
		f, err := os.Create(path)
		if err != nil {
			log.Printf("MIRAGE_TRACE: %v", err)
			return
		}
		traceFile = f
	})
	if traceFile == nil {
		return nil
	}
	return traceFile
}

// recordWriter returns a new file named by MIRAGE_RECORD, which then
// receives the server's raw byte stream for offline replay (cmd/replay).
func recordWriter() io.Writer {
	path := os.Getenv("MIRAGE_RECORD")
	if path == "" {
		return nil
	}
	f, err := os.Create(path)
	if err != nil {
		log.Printf("MIRAGE_RECORD: %v", err)
		return nil
	}
	return f
}

// encodingsOverride reads MIRAGE_ENCODINGS, a comma-separated list of
// encoding numbers (decimal or 0x hex) replacing the default preference
// list, for probing which encodings a server offers.
func encodingsOverride() []int32 {
	v := os.Getenv("MIRAGE_ENCODINGS")
	if v == "" {
		return nil
	}
	var encs []int32
	for _, f := range strings.Split(v, ",") {
		n, err := strconv.ParseInt(strings.TrimSpace(f), 0, 32)
		if err != nil {
			log.Printf("MIRAGE_ENCODINGS: %q: %v", f, err)
			return nil
		}
		encs = append(encs, int32(n))
	}
	return encs
}

// envInt and envFloat read numeric experiment switches; unset or invalid
// values are zero.
func envInt(name string) int {
	v, _ := strconv.Atoi(os.Getenv(name))
	return v
}

func envFloat(name string) float64 {
	v, _ := strconv.ParseFloat(os.Getenv(name), 64)
	return v
}
