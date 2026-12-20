package skydive

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"io"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dyike/mirage/pkg/protocol/rfb"
)

type Step struct {
	Context  context.Context
	Before   image.Image
	ID       uint64
	Target   image.Point
	Complete chan bool
}

var modifiers = map[string]uint32{"cmd": rfb.XKSuperL, "shift": rfb.XKShiftL, "ctrl": rfb.XKControlL, "alt": rfb.XKAltL}
var namedKeys = map[string]uint32{
	"backspace": rfb.XKBackSpace, "enter": rfb.XKReturn, "tab": rfb.XKTab, "escape": rfb.XKEscape, "space": ' ', "delete": rfb.XKDelete,
	"page_up": rfb.XKPageUp, "page_down": rfb.XKPageDown, "up": rfb.XKUp, "down": rfb.XKDown, "left": rfb.XKLeft, "right": rfb.XKRight, "home": rfb.XKHome, "end": rfb.XKEnd,
}

func chord(keys []string) []rfb.Key {
	if len(keys) < 1 || len(keys) > 5 {
		return nil
	}
	seen := map[string]bool{}
	result := make([]rfb.Key, 0, 2*len(keys))
	for i, k := range keys {
		sym := modifiers[k]
		if i == len(keys)-1 {
			sym = namedKeys[k]
			if len(k) == 1 && strings.Contains("abcdefghijklmnopqrstuvwxyz0123456789", k) {
				sym = uint32(k[0])
			}
		}
		if sym == 0 || seen[k] {
			return nil
		}
		seen[k] = true
		result = append(result, rfb.Key{Keysym: sym, Down: true})
	}
	for i := len(keys) - 1; i >= 0; i-- {
		result = append(result, rfb.Key{Keysym: result[i].Keysym})
	}
	return result
}

func decodeStep(data string, crop image.Rectangle) (*Step, *Command, error) {
	var req struct {
		ID                      uint64
		Width, Height           int
		Action                  string
		X, Y, DX, DY, MS, Count *int
		Button, Text            *string
		Keys                    []string
		From, To                []*int
	}
	bad := errors.New("无效的 Computer Use 操作")
	dec := json.NewDecoder(strings.NewReader(data))
	dec.DisallowUnknownFields()
	if !utf8.ValidString(data) || dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || req.ID == 0 || crop.Empty() {
		return nil, nil, bad
	}
	step := &Step{ID: req.ID, Complete: make(chan bool, 1), Target: crop.Min.Add(crop.Size().Div(2))}
	cmd := &Command{Kind: req.Action}
	w, h := req.Width, req.Height
	if req.Action != "observe" && (w < 32 || h < 32 || w > 896 || h > 896 || w%32 != 0 || h%32 != 0) {
		return nil, nil, bad
	}
	point := func(coords []*int) (image.Point, bool) {
		if len(coords) != 2 || coords[0] == nil || coords[1] == nil {
			return image.Point{}, false
		}
		p := [2]int{*coords[0], *coords[1]}
		if p[0] < 0 || p[1] < 0 || p[0] >= w || p[1] >= h {
			return image.Point{}, false
		}
		// Map both extreme pixels exactly, including non-zero display origins.
		return crop.Min.Add(image.Pt((p[0]*(crop.Dx()-1)+(w-1)/2)/(w-1), (p[1]*(crop.Dy()-1)+(h-1)/2)/(h-1))), true
	}
	if (req.Action != "click" && (req.Button != nil || req.Count != nil)) ||
		(req.Action != "click" && req.Action != "move" && (req.X != nil || req.Y != nil)) ||
		(req.Action != "drag" && (req.From != nil || req.To != nil)) ||
		(req.Action != "type" && req.Text != nil) || (req.Action != "key" && req.Keys != nil) ||
		(req.Action != "scroll" && (req.DX != nil || req.DY != nil)) || (req.Action != "wait" && req.MS != nil) {
		return nil, nil, bad
	}
	switch req.Action {
	case "observe":
		if w != 0 || h != 0 {
			return nil, nil, bad
		}
	case "click", "move":
		if req.X == nil || req.Y == nil {
			return nil, nil, bad
		}
		var ok bool
		if step.Target, ok = point([]*int{req.X, req.Y}); !ok {
			return nil, nil, bad
		}
		if req.Action == "click" {
			cmd.Count, cmd.Button = 1, rfb.ButtonLeft
			if req.Count != nil {
				cmd.Count = *req.Count
			}
			if req.Button != nil {
				cmd.Button = map[string]uint8{"left": rfb.ButtonLeft, "middle": rfb.ButtonMiddle, "right": rfb.ButtonRight}[*req.Button]
			}
			if cmd.Button == 0 || cmd.Count < 1 || cmd.Count > 2 {
				return nil, nil, bad
			}
		}
	case "drag":
		var ok bool
		if step.Target, ok = point(req.From); !ok {
			return nil, nil, bad
		}
		if cmd.End, ok = point(req.To); !ok {
			return nil, nil, bad
		}
	case "scroll":
		if req.DX == nil || req.DY == nil {
			return nil, nil, bad
		}
		x, y := *req.DX, *req.DY
		if x < -4096 || x > 4096 || y < -4096 || y > 4096 || x == 0 && y == 0 {
			return nil, nil, bad
		}
		cmd.Delta = image.Pt(int(math.Round(float64(x*crop.Dx())/float64(w))), int(math.Round(float64(y*crop.Dy())/float64(h))))
	case "key":
		cmd.Keys = chord(req.Keys)
		if len(cmd.Keys) == 0 {
			return nil, nil, bad
		}
		cmd.Chord = strings.Join(req.Keys, "+")
	case "type":
		if req.Text == nil || *req.Text == "" || utf8.RuneCountInString(*req.Text) > 512 || strings.IndexFunc(*req.Text, unicode.IsControl) >= 0 {
			return nil, nil, bad
		}
		cmd.Text = *req.Text
	case "wait":
		if req.MS == nil || *req.MS < 1 || *req.MS > 5000 {
			return nil, nil, bad
		}
		cmd.Wait = time.Duration(*req.MS) * time.Millisecond
	default:
		return nil, nil, bad
	}
	return step, cmd, nil
}
