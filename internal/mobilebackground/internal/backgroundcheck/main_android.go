//go:build android

// backgroundcheck verifies the real Android lease against a TCP echo server.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/dyike/keel/gio/app"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/mirage/internal/mobilebackground"
	_ "github.com/dyike/mirage/internal/systemclipboard" // APK manifest's image provider
)

type view struct {
	once   sync.Once
	status string
}

func (v *view) Render(cx *el.Context) el.Element {
	v.once.Do(func() { go v.check() })
	return el.Div().Grow().Center().P(24).Child(el.Text(v.status))
}

func (v *view) check() {
	started := time.Now()
	count := 0
	backgroundAt := time.Time{}
	path, _ := app.DataDir()
	report := func(phase string, background, expired bool, err error) {
		errorText := ""
		if err != nil {
			errorText = err.Error()
		}
		data, _ := json.Marshal(map[string]any{"phase": phase, "background": background, "expired": expired, "pings": count, "elapsed_seconds": time.Since(started).Seconds(), "background_seconds": time.Since(backgroundAt).Seconds(), "error": errorText})
		_ = os.WriteFile(filepath.Join(path, "background-check.json"), data, 0600)
		core.Update(func() { v.status = phase + " (" + errorText + ")" })
	}
	if err := mobilebackground.SetActive(true); err != nil {
		report("FAIL", false, false, err)
		return
	}
	defer mobilebackground.SetActive(false)
	conn, err := net.DialTimeout("tcp", "10.0.2.2:45971", 3*time.Second)
	if err != nil {
		report("FAIL", false, false, err)
		return
	}
	defer conn.Close()
	reader := bufio.NewReader(conn)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for range ticker.C {
		background, expired := mobilebackground.State()
		if background && backgroundAt.IsZero() {
			backgroundAt = time.Now()
		}
		if !background {
			backgroundAt = time.Time{}
		}
		if expired {
			report("PASS: background lease expired and TCP closed", background, expired, nil)
			return
		}
		conn.SetDeadline(time.Now().Add(3 * time.Second))
		if _, err = fmt.Fprintln(conn, "synthetic keepalive"); err == nil {
			_, err = reader.ReadString('\n')
		}
		if err != nil {
			report("FAIL", background, expired, err)
			return
		}
		count++
		report("TCP alive", background, expired, nil)
		if time.Since(started) > 7*time.Minute {
			report("FAIL", background, expired, fmt.Errorf("lease never expired"))
			return
		}
	}
}

func main() {
	window.Open(window.Options{Title: "Mirage background check", Width: 420, Height: 300, Content: el.Root(&view{status: "Checking background lease…"})})
	window.Main()
}
