package ui

import (
	"image"
	"image/color"

	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/op/clip"
	"github.com/dyike/keel/gio/op/paint"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/mirage"
)

// All scenes use a 320 x 200 design space. Only the illustration moves;
// navigation and connection targets stay in place.
func tourEase(t float32) float32 {
	t = min(1, max(0, t))
	return t * t * (3 - 2*t)
}

func (t *welcomeTour) illustration(cx *el.Context, w, h, sec float32) el.Element {
	s := min(w/320, h/200)
	scene := el.Div().W(el.Dp(320 * s)).H(el.Dp(200 * s)).NoShrink()
	box := func(x, y, w, h, r float32) *el.DivEl {
		return el.Div().Absolute().Left(x * s).Top(y * s).W(el.Dp(w * s)).H(el.Dp(h * s)).Rounded(r * s)
	}
	rgb := theme.RGB
	if t.page == 2 {
		for i := range 3 {
			u := tourEase((sec - .24*float32(i)) / .95)
			r := (46 + float32(i)*25) * u
			if r > 1 {
				scene.Child(box(160-r, 100-r, r*2, r*2, r).Border(1, color.NRGBA{R: 48, G: 144, B: 255, A: uint8(125 - i*31)}))
			}
		}
		for i, node := range []struct {
			x, y  float32
			glyph string
			ink   uint32
		}{
			{72, 51, "os-mac", 0x3979ed}, {241, 66, "os-windows", 0x218ad9}, {98, 165, "terminal", 0x0caa86}, {231, 153, "os-linux", 0xe59523},
		} {
			u := tourEase((sec - .5 - float32(i)*.39) / .43)
			if u == 0 {
				continue
			}
			tile := box(node.x-24, node.y-24+14*(1-u), 48, 48, 15).Center().Bg(colSurface).Shadow(theme.ElevationSm).
				Child(icon(cx, node.glyph, 25*s, rgb(node.ink)))
			if u == 1 {
				tile.Child(box(36, 0, 13, 13, 7).Bg(colOnline).Border(2, colSurface))
			}
			scene.Child(tile.Opacity(u))
		}
		scene.Child(box(128, 68, 64, 64, 15).Child(kit.Image(mirage.AppIcon(), "Mirage").Size(64*s, 64*s).Rounded(15 * s).Render(cx)))
	} else {
		frame := box(20, 13, 280, 174, 17).Bg(rgb(0x17233b)).Shadow(theme.ElevationLg)
		scene.Child(frame)
		if t.page == 0 {
			frame.Child(box(5, 5, 270, 164, 13).Decorate(welcomeLandscape))
			// A pointer clicks the folder, then a small file browser opens.
			u := tourEase((sec - .24) / .95)
			open := tourEase((sec - 1.22) / .42)
			frame.Child(box(211, 28, 42, 40, 8).Bg(color.NRGBA{R: 255, G: 255, B: 255, A: uint8(68 * open)}).
				Child(box(6, 9, 15, 9, 3).Bg(rgb(0x7ee5ff)), box(6, 13, 30, 20, 4).Bg(rgb(0x41c1ff))))
			if open > 0 {
				files := box(43+90*(1-open), 30+14*(1-open), 163, 104, 9).Bg(rgb(0xf9fbff)).Shadow(theme.ElevationSm)
				for i, c := range []uint32{0xff736a, 0xffbf4e, 0x42cf81} {
					files.Child(box(9+9*float32(i), 8, 6, 6, 3).Bg(rgb(c)))
				}
				files.Child(box(8, 22, 39, 74, 5).Bg(rgb(0xe5edfc)))
				for i, c := range []uint32{0x56adff, 0x9c87fa, 0x25c9ad} {
					y := float32(29 + i*23)
					files.Child(box(14, y, 26, 4, 2).Bg(rgb(0xb2c4e4)), box(56, y-3, 14, 14, 4).Bg(rgb(c)),
						box(78, y+1, 65-float32(i*10), 5, 2.5).Bg(rgb(0xc0cce2)))
				}
				frame.Child(files.Opacity(open))
			}
			frame.Child(box(105+129*u-45*open, 129-78*u+57*open, 21, 27, 0).Decorate(welcomePointer))
		} else {
			for i, c := range []uint32{0xff736a, 0xffbf4e, 0x42cf81} {
				frame.Child(box(15+14*float32(i), 14, 8, 8, 4).Bg(rgb(c)))
			}
			line := func(x, y float32, str string, c uint32) el.Element {
				return box(x, y, 235, 22, 0).Child(el.Text(str).Mono().TextSize(14 * s).TextColor(rgb(c)).MaxLines(1))
			}
			const command = "ssh studio"
			n := int(float32(len(command)) * tourEase((sec-.2)/1.1))
			frame.Child(line(18, 47, "$ "+command[:n], 0xf1f7ff))
			x, y := float32(18)+float32(n+2)*8.6, float32(48)
			if sec >= 1.6 {
				frame.Child(line(18, 76, "Connected to studio", 0x62e4b2), line(18, 104, "Session resumed", 0xa6bde7), line(18, 132, "~ $", 0xf1f7ff))
				x, y = 53, 133
			}
			if sec >= 2.65 || int(sec*4)%2 == 0 {
				frame.Child(box(x, y, 8, 17, 1).Bg(rgb(0x70edc0)))
			}
		}
	}
	enter := 1 - tourEase(sec/.32)
	dx, dy := float32(0), 12*enter
	if t.direction != 0 {
		dx, dy = float32(t.direction)*22*enter, 0
	}
	return el.Div().H(el.Dp(h)).Center().Child(scene.Translate(dx, dy))
}

func welcomeLandscape(gtx core.C, draw func()) {
	size := gtx.Constraints.Max
	w, h := float32(size.X), float32(size.Y)
	r := int(w * 13 / 270)
	defer clip.UniformRRect(image.Rectangle{Max: size}, r).Push(gtx.Ops).Pop()
	gradient := func(top, bottom uint32, y float32) {
		paint.LinearGradientOp{Stop1: f32.Pt(0, y*h), Stop2: f32.Pt(w*.24, h), Color1: theme.RGB(top), Color2: theme.RGB(bottom)}.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
	}
	gradient(0x4264ee, 0xa7efff, 0)
	sun := image.Rect(int(.16*w), int(.16*h), int(.16*w+.32*h), int(.48*h))
	paint.FillShape(gtx.Ops, theme.RGB(0xffefc7), clip.Ellipse(sun).Op(gtx.Ops))
	for _, wave := range []struct {
		y, a, b, end float32
		top, bottom  uint32
	}{
		{.62, .04, .84, .34, 0x8b9dff, 0xb2dfff},
		{.35, .43, 1.0, .49, 0x4568ef, 0x79dcff},
		{.84, .52, .83, .40, 0x1355d4, 0x43aafd},
		{.64, .53, 1.20, .65, 0x122ba1, 0x3766ee},
	} {
		var p clip.Path
		p.Begin(gtx.Ops)
		p.MoveTo(f32.Pt(0, h*wave.y))
		p.CubeTo(f32.Pt(w*.32, h*wave.a), f32.Pt(w*.61, h*wave.b), f32.Pt(w, h*wave.end))
		p.LineTo(f32.Pt(w, h))
		p.LineTo(f32.Pt(0, h))
		p.Close()
		stack := clip.Outline{Path: p.End()}.Op().Push(gtx.Ops)
		gradient(wave.top, wave.bottom, .4)
		stack.Pop()
	}
	draw()
}

func welcomePointer(gtx core.C, draw func()) {
	w, h := float32(gtx.Constraints.Max.X), float32(gtx.Constraints.Max.Y)
	var p clip.Path
	p.Begin(gtx.Ops)
	p.MoveTo(f32.Pt(.08*w, .08*h))
	for _, pt := range []f32.Point{{X: .93, Y: .52}, {X: .58, Y: .56}, {X: .82, Y: .89}, {X: .58, Y: .97}, {X: .34, Y: .63}, {X: .1, Y: .83}} {
		p.LineTo(f32.Pt(pt.X*w, pt.Y*h))
	}
	p.Close()
	path := p.End()
	paint.FillShape(gtx.Ops, black, clip.Outline{Path: path}.Op())
	paint.FillShape(gtx.Ops, colWhite, clip.Stroke{Path: path, Width: w * .08}.Op())
	draw()
}
