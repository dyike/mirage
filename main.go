// Mirage is a remote desktop client for macOS Screen Sharing and VNC.
package main

import (
	"flag"
	"os"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/window"
)

func main() {
	host := flag.String("host", "", "prefill the host field")
	user := flag.String("user", "", "prefill the username field")
	flag.Parse()
	a := newApp(*host, *user)
	if p := os.Getenv("MIRAGE_PASSWORD"); p != "" { // development convenience
		a.pass.SetValue(p)
	}
	window.Open(window.Options{
		Title:   "Mirage",
		Width:   1280,
		Height:  840,
		Content: el.Root(a),
	})
	window.Main()
}
