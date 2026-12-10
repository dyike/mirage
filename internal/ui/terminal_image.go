package ui

import (
	"context"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/ui/core"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/keel/ui/kit"
)

type terminalImagePreview struct {
	name   string
	view   *kit.ImageView
	err    string
	cancel context.CancelFunc
}

func terminalFilePath(raw string) string {
	if strings.HasPrefix(raw, "file:") {
		u, err := url.Parse(raw)
		if err == nil && u.User == nil && u.RawQuery == "" && path.IsAbs(u.Path) {
			// A file URL's authority names the machine that printed the link.
			// All reads go through the current SSH connection.
			return u.Path
		}
		return ""
	}
	if strings.Contains(raw, "://") || strings.HasPrefix(raw, "//") || (!path.IsAbs(raw) && strings.Contains(raw, ":")) {
		return ""
	}
	return raw
}

func terminalImagePath(raw string) string {
	name := terminalFilePath(raw)
	if strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return ""
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".tiff", ".tif":
		return name
	}
	return ""
}

// Codex can emit "label (path)" without an OSC 8 target. Match the adjacent
// label and parenthesized path, including filenames with embedded spaces.
var printedImageLink = regexp.MustCompile(`(?:[^[:space:]()]+[ ]+)?\(([^()]+)\)`)

func (t *terminalView) imageAt(p f32.Point, cw, ch int) string {
	cols := t.frame.Columns
	cells := t.frame.Cells
	if cw <= 0 || ch <= 0 || p.X < 0 || p.Y < 0 || int(p.X) >= cw*cols || int(p.Y) >= ch*t.frame.Rows {
		return ""
	}
	at := int(p.Y)/ch*cols + int(p.X)/cw
	if at >= len(cells) {
		return ""
	}
	for at%cols > 0 && cells[at].Width == 0 {
		at--
	}
	if target := cells[at].Link.URL; target != "" {
		return terminalImagePath(target)
	}
	if strings.TrimSpace(cells[at].Content) == "" {
		return ""
	}
	line, offset := terminalLinkLine(cells, cols, at)
	for _, m := range printedImageLink.FindAllStringSubmatchIndex(line, -1) {
		if m[0] <= offset && offset < m[1] {
			if name := terminalImagePath(line[m[2]:m[3]]); name != "" {
				return name
			}
		}
	}
	separator := func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("<>\"()`[]", r) }
	word := line[:offset]
	if i := strings.LastIndexFunc(word, separator); i >= 0 {
		word = strings.TrimLeftFunc(word[i:], separator)
	}
	tail := line[offset:]
	if i := strings.IndexFunc(tail, separator); i >= 0 {
		tail = tail[:i]
	}
	return terminalImagePath(strings.Trim(strings.TrimRight(word+tail, ".,;!?"), "'"))
}

// A PTY can wrap at the last column. Codex can also insert its own line
// breaks and indentation inside a colored file path. Join adjacent runs
// with matching style while keeping unrelated lines and labels separate.
func terminalLinkLine(cells []uv.Cell, cols, at int) (string, int) {
	type span struct{ lo, hi int }
	row := func(start int) span {
		lo, hi := start, min(start+cols, len(cells))
		blank := func(c uv.Cell) bool { return c.Width != 0 && strings.TrimSpace(c.Content) == "" }
		for lo < hi && blank(cells[lo]) {
			lo++
		}
		for hi > lo && blank(cells[hi-1]) {
			hi--
		}
		return span{lo, hi}
	}
	joins := func(a, b span) bool {
		if a.lo == a.hi || b.lo == b.hi {
			return false
		}
		if a.hi%cols == 0 && b.lo%cols == 0 {
			return true
		}
		last := a.hi - 1
		for last > a.lo && cells[last].Width == 0 {
			last--
		}
		style := cells[last].Style
		return !style.IsZero() && style.Equal(&cells[b.lo].Style)
	}
	start := at / cols * cols
	first := row(start)
	last := first
	for i := start - cols; i >= 0 && at-i < 4096; i -= cols {
		prev := row(i)
		if !joins(prev, first) {
			break
		}
		first = prev
	}
	for i := start + cols; i < len(cells) && i-first.lo < 4096; i += cols {
		next := row(i)
		if !joins(last, next) {
			break
		}
		last = next
	}
	var line strings.Builder
	var offset int
	for i := first.lo / cols * cols; i <= last.lo; i += cols {
		r := row(i)
		for j := r.lo; j < r.hi; j++ {
			if j == at {
				offset = line.Len()
			}
			line.WriteString(cells[j].Content)
		}
	}
	return line.String(), offset
}

func (s *sessionView) openImagePreview(name string) {
	if s.terminal == nil || s.sshEnded != "" {
		return
	}
	s.closeImagePreview()
	if !path.IsAbs(name) && !strings.HasPrefix(name, "~/") {
		_, cwd := s.terminal.Details()
		if cwd == "" {
			cwd = s.sshDirectory
		}
		if dir := terminalFilePath(cwd); path.IsAbs(dir) {
			name = path.Join(dir, name)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	p := &terminalImagePreview{name: path.Base(name), cancel: cancel}
	s.imagePreview = p
	term := s.terminal
	go func() {
		defer cancel()
		img, err := term.ReadImage(ctx, name)
		var view *kit.ImageView
		if err == nil && ctx.Err() == nil {
			view = kit.Image(img, p.name).Fit(kit.ImageContain)
		}
		if err == nil {
			err = ctx.Err()
		}
		core.Update(func() {
			if s.imagePreview == p {
				if err != nil {
					p.err = err.Error()
				} else {
					p.view = view
				}
			}
		})
	}()
}

func (s *sessionView) closeImagePreview() {
	if p := s.imagePreview; p != nil {
		p.cancel()
		s.imagePreview = nil
	}
}

func (p *terminalImagePreview) render(cx *el.Context, s *sessionView) el.Element {
	w, h := cx.ViewportSize()
	w = max(1, w-2*max(12, s.a.safeLeft, s.a.safeRight))
	h = max(1, h-2*max(12, s.a.safeTop, s.a.safeBottom)-52)
	header := el.Div().Row().Items(el.Center).Pl(16).Pr(4).Gap(8).H(el.Dp(52)).Child(
		el.Text(p.name).TextSize(15).Medium().MaxLines(1).Grow(),
		sessionAction(cx, "close-terminal-image", "Close image", "close", false, 44, 12, 18, s.closeImagePreview))
	box := el.Div().W(el.Dp(w)).Rounded(14).Bg(colChrome).TextColor(colOnChrome).Child(header)
	if p.view != nil {
		return box.Child(p.view.Size(w, h).Render(cx))
	}
	message := "Loading image…"
	if p.err != "" {
		message = "Couldn’t open image: " + p.err
	}
	return box.W(el.Dp(min(480, w))).Child(el.Text(message).Px(16).Pb(16).TextSize(14))
}
