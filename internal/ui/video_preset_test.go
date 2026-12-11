package ui

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"

	"github.com/dyike/mirage/internal/connection"
)

func TestChoiceCardsKeepOneSelectedAccent(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%v", dark), func(t *testing.T) {
			background := colSurface
			if dark {
				background = colChrome
			}
			selectedFill, selectedBorder, _, _ := nativeSelectionColors(true, dark)
			inactiveFill, _, _, _ := nativeSelectionColors(false, dark)
			video, scale := connection.VideoAuto, uint32(0)
			h := &appHarness{root: el.Root(el.ViewFunc(func(cx *el.Context) el.Element {
				return el.Div().W(el.Dp(500)).P(16).Gap(16).Bg(background).Child(
					videoPresetPicker("test-video-", video, dark, false, func(value string) { video = value }),
					rdpScalePicker("test-scale-", scale, dark, false, func(value uint32) { scale = value }),
				)
			}))}
			h.frame()
			check := func(name string, selected bool) {
				t.Helper()
				bounds := h.control(t, name, semantic.Button)
				pixels := snapshotHarness(t, h)
				wantFill, wantBorder := inactiveFill, color.NRGBA{}
				if selected {
					wantFill, wantBorder = selectedFill, selectedBorder
				}
				if strings.HasPrefix(name, "Windows scale:") {
					// The scale picker keeps solid palette fills instead of the
					// tinted native selection used for video profiles.
					wantFill, _, _ = choiceColors(selected, dark)
					wantBorder = color.NRGBA{}
					if selected {
						wantBorder = wantFill
					}
				}
				y := bounds.Min.Y + bounds.Dy()/2
				got := color.NRGBAModel.Convert(pixels.At(bounds.Min.X+5, y)).(color.NRGBA)
				dr, dg, db := int(got.R)-int(wantFill.R), int(got.G)-int(wantFill.G), int(got.B)-int(wantFill.B)
				if dr*dr+dg*dg+db*db > 12 {
					t.Fatalf("%s selected=%v fill: got %v want %v", name, selected, got, wantFill)
				}
				// Selection is marked by the accent hairline; unselected cards
				// keep a plain fill so only one card ever reads as chosen.
				edge := color.NRGBAModel.Convert(pixels.At(bounds.Min.X+1, y)).(color.NRGBA)
				if selected {
					dr, dg, db := int(edge.R)-int(wantBorder.R), int(edge.G)-int(wantBorder.G), int(edge.B)-int(wantBorder.B)
					if dr*dr+dg*dg+db*db > 400 {
						t.Fatalf("%s selected but missing its accent border: edge=%v want=%v", name, edge, wantBorder)
					}
				} else {
					r, g, b := int(edge.R)-int(wantFill.R), int(edge.G)-int(wantFill.G), int(edge.B)-int(wantFill.B)
					if r*r+g*g+b*b > 12 {
						t.Fatalf("%s unselected but drawn with an outline: edge=%v fill=%v", name, edge, wantFill)
					}
				}
				assertControlSelected(t, h, name, selected)
			}
			check("Video profile: Auto", true)
			check("Video profile: High Quality", false)
			check("Windows scale: Auto", true)
			check("Windows scale: 200%", false)
			h.click(t, "Video profile: High Quality", semantic.Button)
			check("Video profile: Auto", false)
			check("Video profile: High Quality", true)
			h.click(t, "Windows scale: 200%", semantic.Button)
			check("Windows scale: Auto", false)
			check("Windows scale: 200%", true)
		})
	}
}

func TestVideoPresetDefaultsAndConnectionEditor(t *testing.T) {
	a := testApp(t)
	a.openSettings()
	h := &appHarness{root: el.Root(a)}
	h.frame()
	// Video presets live in the Display & Quality subpage and persist on tap.
	h.click(t, "Display & Quality", semantic.Button)
	h.click(t, "Video profile: Balanced", semantic.Button)
	h.click(t, "Back to Settings", semantic.Button)
	h.click(t, "Close settings", semantic.Button)
	if a.store.Preferences().VideoPreset != connection.VideoBalanced {
		t.Fatal("video default was not saved")
	}
	a.openEditor(connection.Profile{})
	a.editor.c.Host, a.editor.c.User = "studio.local", "tester"
	if a.editor.c.VideoPreset != connection.VideoBalanced {
		t.Fatal("new connection did not inherit the video default")
	}
	h.frame()
	body := h.control(t, "Connection form", semantic.Unknown)
	at := f32.Pt(float32(body.Min.X+body.Dx()/2), float32(body.Min.Y+body.Dy()/2))
	h.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: at, Scroll: f32.Pt(0, 350)})
	h.frame()
	h.click(t, "Video profile: High Quality", semantic.Button)
	h.click(t, "Save", semantic.Button)
	profiles := a.store.List()
	if len(profiles) != 1 || profiles[0].VideoPreset != connection.VideoHigh || profiles[0].Quality != connection.QualityAuto {
		t.Fatalf("editor did not save video selection independently of quality: %+v", profiles)
	}
}

func TestVideoPresetSessionPanelFitsAndOnlyShowsForMacAuto(t *testing.T) {
	for _, density := range []int{1, 2} {
		t.Run(fmt.Sprint(density), func(t *testing.T) {
			s, h := toolbarHarness(t, density)
			s.conn.Proto, s.conn.Quality, s.panel = connection.ProtocolMac, connection.QualityAuto, "display"
			h.frame()
			for _, preset := range videoPresetOptions {
				bounds := revealControl(t, h, "Display settings panel", "Video profile: "+preset.label, semantic.Button)
				if bounds.Dy() < 44*density || !bounds.In(image.Rectangle{Max: h.size}) {
					t.Fatalf("video choice clipped or too small: %s %v", preset.label, bounds)
				}
			}
			s.conn.Quality = connection.QualityClear
			h.frame()
			if hasSessionControl(h, "Video profile: Auto") {
				t.Fatal("lossless session showed video-only settings")
			}
			s.conn.Proto, s.conn.Quality = connection.ProtocolVNC, connection.QualityAuto
			h.frame()
			if hasSessionControl(h, "Video profile: Auto") {
				t.Fatal("VNC session showed Mac video settings")
			}
		})
	}
}
