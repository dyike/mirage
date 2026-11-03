//go:build android

// screencheck exercises the real Activity flags without connecting to a host.
package main

import (
	"sync"

	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/keel/ui/window"
	"github.com/dyike/mirage/internal/mobilebackground"
	_ "github.com/dyike/mirage/internal/systemclipboard"
)

type view struct {
	once   sync.Once
	active bool
}

func (v *view) Render(cx *el.Context) el.Element {
	v.once.Do(func() { v.active = true; _ = mobilebackground.SetActive(true) })
	status := "Session stopped"
	if v.active {
		status = "Session active · screen stays on"
	}
	return el.Div().Grow().Center().Gap(24).P(24).Child(el.Text(status),
		el.Div().Name("Toggle screen protection").H(el.Dp(64)).P(12).Border(1, theme.RGB(0x888888)).OnClick(func() { v.active = !v.active; _ = mobilebackground.SetActive(v.active) }).Child(el.Text("Toggle screen protection")))
}
func main() {
	window.Open(window.Options{Title: "Mirage screen check", Content: el.Root(&view{}), OnClose: func() { _ = mobilebackground.SetActive(false) }})
	window.Main()
}
