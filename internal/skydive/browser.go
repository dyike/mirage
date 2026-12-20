package skydive

import (
	"bytes"
	"context"
	"errors"
	"image"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/image/draw"
)

var addressWord = regexp.MustCompile(`(?i)^(https?://)?[a-z0-9.-]+\.[a-z]{2,}([/:?#].*)?$`)

func browserInfo(ctx context.Context, frame image.Image, verifyURL bool) (bool, image.Rectangle, string, error) {
	if frame == nil {
		return false, image.Rectangle{}, "", errors.New("画面不可用")
	}
	b := frame.Bounds()
	b.Max.Y = b.Min.Y + b.Dy()/7
	scale := 1
	if b.Dx() < 2600 {
		scale = 2
	}
	img := image.NewRGBA(image.Rectangle{Max: b.Size().Mul(scale)})
	draw.ApproxBiLinear.Scale(img, img.Bounds(), frame, b, draw.Src, nil)
	tsv, err := recognize(ctx, img, "eng", "11")
	if err != nil {
		return false, image.Rectangle{}, "", err
	}
	ok, bar, address, ambiguous := browserAddress(tsv, b, scale)
	// Sparse OCR sometimes skips text inside the focused location field's
	// border. Retry as a text block only for a missing URL, never to override
	// a conflicting reading or an unconfirmed foreground application.
	if verifyURL && ok && !ambiguous && address == "" {
		if block, err := recognize(ctx, img, "eng", "6"); err == nil {
			_, bar, address, _ = browserAddress(block, b, scale)
		}
	}
	return ok, bar, address, nil
}

func browserAddress(tsv string, b image.Rectangle, scale int) (bool, image.Rectangle, string, bool) {
	var address string
	var bar image.Rectangle
	var active, ambiguous bool
	for _, line := range strings.Split(tsv, "\n") {
		c := strings.SplitN(line, "\t", 12)
		if len(c) != 12 || c[0] != "5" {
			continue
		}
		num := func(i int) int { n, _ := strconv.Atoi(c[i]); return n / scale }
		x, y := num(6), num(7)
		box := image.Rect(x, y, x+num(8), y+num(9)).Add(b.Min)
		if box.Empty() || !box.In(b) {
			continue
		}
		word := strings.ToLower(strings.TrimSpace(c[11]))
		if x < b.Dx()/10 && y < b.Dy()/5 {
			switch word {
			case "chrome", "safari", "firefox", "brave", "edge":
				active = true
			}
		}
		if x > b.Dx()/20 && x < b.Dx()*2/3 && y > b.Dy()/3 && y < b.Dy()*3/4 && addressWord.MatchString(word) {
			ambiguous = !bar.Empty()
			bar = box
			address = word
		}
	}
	if !active || ambiguous {
		bar = image.Rectangle{}
		address = ""
	}
	return active, bar, address, ambiguous
}

// Infer foreground from the menu bar, never from a visible background URL.
// This guard validates input only. It does not choose or issue actions.
type observation struct {
	frame           image.Image
	browser         bool
	blocked         bool
	locationChanged bool
	url             string
	pendingURL      string
}

// Snapshots own their pixels. Reuse OCR only for an identical menu and toolbar,
// comparing rows individually because a display crop may have a wider stride.
func sameHeader(a, b image.Image) bool {
	left, lok := a.(*image.RGBA)
	right, rok := b.(*image.RGBA)
	if !lok || !rok || left.Bounds() != right.Bounds() {
		return false
	}
	r := left.Bounds()
	for y := r.Min.Y; y < r.Min.Y+r.Dy()/7; y++ {
		l, h := left.PixOffset(r.Min.X, y), right.PixOffset(r.Min.X, y)
		if !bytes.Equal(left.Pix[l:l+4*r.Dx()], right.Pix[h:h+4*r.Dx()]) {
			return false
		}
	}
	return true
}

func toolbarChanged(a, b image.Image) bool {
	if a == nil || b == nil || a.Bounds() != b.Bounds() {
		return false
	}
	r := a.Bounds()
	changed := 0
	for y := r.Min.Y + r.Dy()/22; y < r.Min.Y+r.Dy()/7; y += 2 {
		for x := r.Min.X + r.Dx()/10; x < r.Min.X+r.Dx()*9/10; x += 2 {
			a1, a2, a3, _ := a.At(x, y).RGBA()
			b1, b2, b3, _ := b.At(x, y).RGBA()
			if max(a1, b1)-min(a1, b1) > 24*257 || max(a2, b2)-min(a2, b2) > 24*257 || max(a3, b3)-min(a3, b3) > 24*257 {
				changed++
				if changed >= 40 {
					return true
				}
			}
		}
	}
	return false
}

func sameAddress(target, visible string) bool {
	normalize := func(s string) string {
		s = strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
		return strings.TrimSuffix(strings.TrimPrefix(s, "www."), "/")
	}
	return visible != "" && normalize(target) == normalize(visible)
}

func (prev observation) permits(cmd *Command) bool {
	if prev.blocked && (cmd.Kind == "type" || cmd.Chord == "enter") {
		return false
	}
	if cmd.Chord == "cmd+l" || cmd.Chord == "ctrl+l" {
		return prev.browser
	}
	if cmd.Kind == "type" && addressWord.MatchString(strings.TrimSpace(cmd.Text)) {
		return prev.browser && prev.locationChanged
	}
	if cmd.Chord == "enter" && prev.pendingURL != "" {
		return prev.browser && sameAddress(prev.pendingURL, prev.url)
	}
	return true
}

func (prev observation) inspect(ctx context.Context, frame image.Image, cmd *Command) observation {
	next := observation{frame: frame, blocked: prev.blocked && cmd.Kind != "click"}
	if cmd.Kind == "type" && addressWord.MatchString(strings.TrimSpace(cmd.Text)) {
		next.pendingURL = strings.TrimSpace(cmd.Text)
	} else if cmd.Kind == "wait" || cmd.Kind == "move" {
		next.pendingURL = prev.pendingURL
	}
	if sameHeader(prev.frame, frame) {
		next.browser, next.url = prev.browser, prev.url
	} else {
		next.browser, _, next.url, _ = browserInfo(ctx, frame, next.pendingURL != "")
	}
	switch {
	case cmd.Chord == "cmd+l" || cmd.Chord == "ctrl+l":
		next.blocked = false
		next.locationChanged = prev.browser && next.browser && toolbarChanged(prev.frame, frame)
	case cmd.Kind == "click" && next.browser:
		next.locationChanged = toolbarChanged(prev.frame, frame)
	case cmd.Kind == "wait" || cmd.Kind == "move":
		next.locationChanged = prev.locationChanged && next.browser
	}
	return next
}
