package ui

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/gio/unit"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
)

func saveVerifyPNG(t *testing.T, name string, h *appHarness) {
	t.Helper()
	dir := os.Getenv("MIRAGE_REX_VERIFY_DIR")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, snapshotHarness(t, h)); err != nil {
		t.Fatal(err)
	}
}

func TestTerminalTabIconDetection(t *testing.T) {
	for _, tc := range []struct {
		title string
		want  string
	}{
		{"agy", "agent-agy"},
		{"Antigravity CLI · mirage", "agent-agy"},
		{"codex", "agent-codex"},
		{"OpenAI Codex", "agent-codex"},
		{"✳ Claude Code", "agent-claude"},
		{"⠋ claude", "agent-claude"},
		{"π - mirage", "agent-pi"},
		{"opencode", "agent-opencode"},
		{"gemini cli", "agent-gemini"},
		{"nvim main.go", "lang-neovim"},
		{"vim README.md", "lang-neovim"},
		{"python3 app.py", "lang-python"},
		{"node server.js", "lang-node"},
		{"bun dev", "lang-bun"},
		{"go test ./...", "lang-go"},
		{"cargo run", "lang-rust"},
		{"lazygit", "tool-git"},
		{"ityike@Mac-mini:~/code", ""},
		{"zsh ~", ""},
	} {
		if got := terminalTabIcon(tc.title); got != tc.want {
			t.Fatalf("terminalTabIcon(%q) = %q, want %q", tc.title, got, tc.want)
		}
	}

	// Pi launched without updating OSC title: screen text still identifies agent-pi.
	piSess := &sessionView{terminalView: &terminalView{semanticText: "v1.8.0\nPi can explain its own features\nhttps://pi.dev\n"}}
	if got := piSess.sessionAgentIcon("mac"); got != "agent-pi" {
		t.Fatalf("screen pi detection = %q, want agent-pi", got)
	}

	// Codex sets the terminal title to the directory name ("mirage"); verify
	// screen-based detection picks up OpenAI Codex and clears on return to shell.
	s := &sessionView{terminalView: &terminalView{semanticText: ">_ OpenAI Codex (v0.1)\nmodel: gpt-5\n"}}
	if got := s.sessionAgentIcon("mirage"); got != "agent-codex" {
		t.Fatalf("screen codex detection = %q, want agent-codex", got)
	}
	// Banner scrolled off while still inside Codex: sticky until shell prompt returns.
	s.terminalView.semanticText = "edited main.go\n> "
	if got := s.sessionAgentIcon("mirage"); got != "agent-codex" {
		t.Fatalf("sticky codex icon = %q, want agent-codex", got)
	}
	if got := s.sessionAgentIcon("ityike@Mac-mini:~/code/mirage"); got != "" {
		t.Fatalf("shell prompt did not clear detected agent: %q", got)
	}

	// Antigravity CLI launched inside zsh leaves OSC title as user@host:dir;
	// screen detection must still show agent-agy while active and clear once
	// the zsh prompt returns at the bottom of the screen.
	agy := &sessionView{terminalView: &terminalView{semanticText: "ityike@Mac-mini:~/code (main)\n➜ agy\nAntigravity CLI 1.5.30\n> \n? for shortcuts\n"}}
	if got := agy.sessionAgentIcon("ityike@Mac-mini:~/code"); got != "agent-agy" {
		t.Fatalf("agy under zsh title = %q, want agent-agy", got)
	}
	agy.terminalView.semanticText = "Antigravity CLI 1.5.30\nResume with -c\nityike@Mac-mini:~/code (main)\n➜ "
	if got := agy.sessionAgentIcon("ityike@Mac-mini:~/code"); got != "" {
		t.Fatalf("exited agy back to zsh did not clear icon: %q", got)
	}
}

func TestDesktopTitleSwitcherPopoverAndShortcuts(t *testing.T) {
	a := testApp(t)
	a.desktop = true
	a.titleNavigation = true
	prefs := a.store.Preferences()
	prefs.SidebarCollapsed = true
	a.store.SetPreferences(prefs)

	hostA, _ := a.store.Put(connection.Profile{Proto: connection.ProtocolSSH, Name: "Mac-mini", Host: "mac.local", User: "ityike"})
	hostB, _ := a.store.Put(connection.Profile{Proto: connection.ProtocolSSH, Name: "dev-box", Host: "dev.local", User: "ityike"})

	m1 := newTerminalModel(t)
	m1.engine.Write([]byte("\x1b[1;34mOpenAI Codex\x1b[0m · ~/code/mirage\r\n\r\n> "))
	s1 := &sessionView{a: a, conn: hostA, screen: newScreen(), terminal: m1.engine, sshTitle: "codex"}
	s1.terminalView = &terminalView{session: s1, terminal: m1}
	a.addSSHTab(s1)

	m2 := newTerminalModel(t)
	m2.engine.Write([]byte("\x1b[1;35mAntigravity CLI\x1b[0m · ~/code/mirage\r\n\r\n> "))
	s2 := &sessionView{a: a, conn: hostB, screen: newScreen(), terminal: m2.engine, sshTitle: "agy"}
	s2.terminalView = &terminalView{session: s2, terminal: m2}
	a.addSSHTab(s2)

	m3 := newTerminalModel(t)
	s3 := &sessionView{a: a, conn: hostA, screen: newScreen(), terminal: m3.engine, sshTitle: "zsh ~"}
	s3.terminalView = &terminalView{session: s3, terminal: m3}
	a.addSSHTab(s3)

	h := &appHarness{root: a.WindowContent(), size: image.Pt(1180, 760)}
	h.frame()

	// Mod+1 switches back to the first session.
	h.router.Queue(
		key.Event{Name: "1", Modifiers: key.ModShortcut, State: key.Press},
		key.Event{Name: "1", Modifiers: key.ModShortcut, State: key.Release},
	)
	h.frame()
	if a.sess != s1 {
		t.Fatalf("Mod+1 did not activate first session")
	}
	saveVerifyPNG(t, "rex-desktop-light-tabs.png", h)

	// Verify expanded sidebar places Session switcher inside sidebar's right edge,
	// and collapsing sidebar brings it directly beside the sidebar toggle.
	h.click(t, "Hide connections", semantic.Button)
	h.frameAt(time.Now().Add(time.Second))
	saveVerifyPNG(t, "rex-desktop-light-collapsed.png", h)
	h.click(t, "Show connections", semantic.Button)
	h.frameAt(time.Now().Add(2 * time.Second))

	// Open Rex-style anchored switcher popover from the titlebar pill.
	h.click(t, "Session switcher", semantic.Button)
	if !a.titleSwitcherOpen {
		t.Fatal("title switcher did not open")
	}
	h.control(t, "Session switcher menu", semantic.Unknown)
	h.control(t, "Filter or create session", semantic.Editor)
	h.control(t, "New Session", semantic.Button)
	h.control(t, "Add Remote Host", semantic.Button)
	saveVerifyPNG(t, "rex-desktop-light-popover.png", h)

	// Clicking a session row in the popover switches to it and closes the popover.
	h.click(t, "Switch to dev-box · agy", semantic.Button)
	if a.sess != s2 || a.titleSwitcherOpen {
		t.Fatalf("switcher select: sess=%v open=%v", a.sess == s2, a.titleSwitcherOpen)
	}

	// Dark theme check with popover open (advance clock past hover easing).
	p := a.store.Preferences()
	p.Appearance = "dark"
	_ = a.store.SetPreferences(p)
	applyTheme(true)
	defer applyTheme(false)
	h.frameAt(time.Now().Add(time.Second))
	h.click(t, "Session switcher", semantic.Button)
	h.frameAt(time.Now().Add(2 * time.Second))
	saveVerifyPNG(t, "rex-desktop-dark-popover.png", h)
}

func TestMobileSessionChromeRetainsFloatingPillAndWheelWithAgentIcons(t *testing.T) {
	a := testApp(t)
	a.desktop = false
	a.safeTop = 54
	a.safeBottom = 34
	m1 := newTerminalModel(t)
	m1.engine.Write([]byte("\x1b[1;34mOpenAI Codex\x1b[0m · ~/code/mirage\r\n\r\n> "))
	s1 := &sessionView{a: a, conn: connection.Profile{Proto: connection.ProtocolSSH, Name: "Mac-mini", Host: "mac.local", User: "ityike"}, screen: newScreen(), terminal: m1.engine, sshTitle: "codex"}
	s1.terminalView = &terminalView{session: s1, terminal: m1}
	a.addSSHTab(s1)

	m2 := newTerminalModel(t)
	m2.engine.Write([]byte("\x1b[1;35mAntigravity CLI\x1b[0m · ~/code/mirage\r\n\r\n> "))
	s2 := &sessionView{a: a, conn: connection.Profile{Proto: connection.ProtocolSSH, Name: "dev-box", Host: "dev.local", User: "ityike"}, screen: newScreen(), terminal: m2.engine, sshTitle: "agy"}
	s2.terminalView = &terminalView{session: s2, terminal: m2}
	a.addSSHTab(s2)

	h := &appHarness{root: el.Root(a), size: image.Pt(390, 844).Mul(2), metric: unit.Metric{PxPerDp: 2, PxPerSp: 2}}
	h.frame()

	// Floating top bar, session pill, Switch sessions wheel button, and bottom pager remain intact.
	h.control(t, "Active session pill", semantic.Unknown)
	h.control(t, "Switch sessions", semantic.Button)
	h.control(t, "Session pager", semantic.Unknown)
	saveVerifyPNG(t, "rex-mobile-portrait-floating.png", h)

	// Open mobile tactile session wheel and verify both sessions appear.
	h.click(t, "Switch sessions", semantic.Button)
	if !a.sessionPicker {
		t.Fatal("mobile Switch sessions did not open wheel picker")
	}
	h.control(t, "Activate session: Mac-mini", semantic.Button)
	h.control(t, "Activate session: dev-box", semantic.Button)
	saveVerifyPNG(t, "rex-mobile-portrait-wheel.png", h)
}

func TestDesktopLastTabCapsuleAndBrandIcons(t *testing.T) {
	a := testApp(t)
	a.desktop = true
	a.titleNavigation = true
	prefs := a.store.Preferences()
	prefs.SidebarCollapsed = true
	a.store.SetPreferences(prefs)

	host, _ := a.store.Put(connection.Profile{Proto: connection.ProtocolSSH, Name: "Mac-mini", Host: "mac.local", User: "ityike"})
	titles := []string{"codex", "agy", "claude", "pi", "nvim", "python3"}
	var last *sessionView
	for _, title := range titles {
		m := newTerminalModel(t)
		s := &sessionView{a: a, conn: host, screen: newScreen(), terminal: m.engine, sshTitle: title}
		s.terminalView = &terminalView{session: s, terminal: m}
		a.addSSHTab(s)
		last = s
	}
	a.activateSSHTab(last)

	h := &appHarness{root: a.WindowContent(), size: image.Pt(1280, 420)}
	h.frame()
	saveVerifyPNG(t, "rex-desktop-light-brands.png", h)

	// Dark theme with the last tab active to verify the right capsule corner
	// is never clipped next to the "+" button.
	p := a.store.Preferences()
	p.Appearance = "dark"
	_ = a.store.SetPreferences(p)
	applyTheme(true)
	defer applyTheme(false)
	h.frameAt(time.Now().Add(time.Second))
	saveVerifyPNG(t, "rex-desktop-dark-brands.png", h)

	closeBtn := h.control(t, "Close SSH tab: 6 · Mac-mini", semantic.Button)
	addBtn := h.control(t, "New session", semantic.Button)
	if closeBtn.Bounds().Max.X >= addBtn.Bounds().Min.X {
		t.Fatalf("last tab close button overlaps/clips into add button: close=%v add=%v", closeBtn.Bounds(), addBtn.Bounds())
	}
}
