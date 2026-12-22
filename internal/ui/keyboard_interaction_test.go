package ui

import (
	"fmt"
	"image"
	"net"
	"slices"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/dyike/keel/gio/f32"
	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/key"
	"github.com/dyike/keel/gio/io/pointer"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/mirage/internal/connection"
	"github.com/dyike/mirage/pkg/protocol/rfb"
)

func TestHideSystemKeyboardKeepsFunctionKeysWithoutPinning(t *testing.T) {
	for _, proto := range []string{connection.ProtocolSSH, connection.ProtocolVNC, connection.ProtocolRDP, connection.ProtocolMac} {
		for _, size := range []image.Point{{390, 844}, {844, 390}, {1024, 768}} {
			t.Run(fmt.Sprintf("%s/%v", proto, size), func(t *testing.T) {
				a := testApp(t)
				var s *sessionView
				var terminal *terminalModel
				if proto == connection.ProtocolSSH {
					s, terminal, _ = sshTabModel(t, a, "Shell", "host")
				} else {
					s = &sessionView{a: a, conn: connection.Profile{Proto: proto}, screen: touchScreen()}
					s.screen.textEvents = true
					a.sess = s
				}
				s.keyboardCollapsed = true
				h := &appHarness{root: a.WindowContent(), size: size}
				h.frame()
				tapDockAcrossFrames(t, h, "Keyboard")
				// Opening the native keyboard reduces just the usable height.
				openSize := image.Pt(size.X, size.Y/2+20)
				h.size = openSize
				h.frame()
				tapToolbarControl(t, h, "Function keys")
				scrollDockRow(t, h, "Common keys", 100)
				openKeys := dockButtonBounds(t, h, "Keyboard extensions")
				mainKeys := dockButtonBounds(t, h, "Common keys")
				tapDockAcrossFrames(t, h, "Hide keyboard")
				h.size = size
				h.frame()
				if closedKeys := dockButtonBounds(t, h, "Common keys"); !slices.Equal(mainKeys, closedKeys) {
					t.Fatalf("hiding the system keyboard moved keys within the dock:\nopen %v\nclosed %v", openKeys, closedKeys)
				}
				tapDockAcrossFrames(t, h, "Keyboard")
				h.size = openSize
				h.frame()
				if reopened := dockButtonBounds(t, h, "Keyboard extensions"); !slices.Equal(openKeys, reopened) {
					t.Fatalf("reopening the system keyboard moved keys within the dock:\nopen %v\nreopened %v", openKeys, reopened)
				}
				tapDockAcrossFrames(t, h, "Hide keyboard")
				h.size = size
				h.frame()
				assertKeysOnly := func() {
					t.Helper()
					if s.keyboardCollapsed || s.screen.keyboard || a.softwareKeyboardActive || s.terminalView != nil && s.terminalView.keyboard {
						t.Fatal("hiding the system keyboard also collapsed the dock or kept the keyboard open")
					}
					if s.screen.keyBarPinned || a.store.Preferences().KeyBarPinned {
						t.Fatal("keys-only mode should not require or change the pin preference")
					}
					h.control(t, "Common keys", semantic.Unknown)
					h.control(t, "Keyboard layer fn", semantic.Unknown)
					if state := h.router.TextInputState(); state == input.TextInputOpen {
						t.Fatal("keys-only interaction reopened the system keyboard")
					}
				}
				assertKeysOnly()
				if terminal == nil {
					s.screen.input.(*recordedInput).q = nil
				}
				tapDockAcrossFrames(t, h, "F1")
				if terminal != nil {
					if len(terminal.keys) != 1 || terminal.keys[0].Code != uv.KeyF1 {
						t.Fatalf("SSH function key was not sent: %+v", terminal.keys)
					}
				} else {
					q := s.screen.input.(*recordedInput).q
					if len(q) != 2 || q[0].sym != rfb.XKF1 || !q[0].down || q[1].down {
						t.Fatalf("remote function key was not sent: %+v", q)
					}
					if s.screen.keyboardFocusPadding != 0 {
						t.Fatal("floating function keys inset the desktop")
					}
				}
				assertKeysOnly()
				h.size = image.Pt(844, 390)
				h.frame()
				assertKeysOnly()
				tapDockAcrossFrames(t, h, "Keyboard")
				if !a.softwareKeyboardActive || !s.showFn {
					t.Fatal("reopening the system keyboard lost the chosen function keys")
				}
				tapDockAcrossFrames(t, h, "Collapse key bar")
				if !s.keyboardCollapsed || a.softwareKeyboardActive || hasSessionControl(h, "Common keys") {
					t.Fatal("down arrow did not collapse both keyboard and function keys")
				}
				h.control(t, "Keyboard", semantic.Button)
			})
		}
	}
}

type dockButtonBoundsEntry struct {
	label string
	rect  image.Rectangle
}

func dockButtonBounds(t *testing.T, h *appHarness, group string) []dockButtonBoundsEntry {
	t.Helper()
	dock := h.control(t, "Keyboard extensions", semantic.Unknown)
	var buttons []dockButtonBoundsEntry
	var visit func(input.SemanticNode, bool)
	visit = func(node input.SemanticNode, inside bool) {
		inside = inside || node.Desc.Label == group
		if inside && node.Desc.Class == semantic.Button {
			label := node.Desc.Label
			if label == "Hide keyboard" {
				label = "Keyboard"
			}
			buttons = append(buttons, dockButtonBoundsEntry{label, node.Desc.Bounds.Sub(image.Pt(0, dock.Max.Y))})
		}
		for _, child := range node.Children {
			visit(child, inside)
		}
	}
	for _, node := range h.router.AppendSemantics(nil) {
		visit(node, false)
	}
	if len(buttons) == 0 {
		t.Fatal("no buttons in keyboard dock")
	}
	return buttons
}

// Real touches span multiple frames; a press and release in one batch can
// conceal changes to hit targets while a button is held down.
func tapDockAcrossFrames(t *testing.T, h *appHarness, name string) {
	t.Helper()
	b := h.control(t, name, semantic.Button)
	at := f32.Pt(float32(b.Min.X+b.Dx()/2), float32(b.Min.Y+b.Dy()/2))
	for i, kind := range []pointer.Kind{pointer.Press, pointer.Release} {
		h.router.Queue(pointer.Event{Kind: kind, Source: pointer.Touch, PointerID: 3, Position: at, Time: time.Second + time.Duration(i)*20*time.Millisecond})
		h.frame()
	}
}

func TestNewConnectionsStartWithKeyboardCollapsed(t *testing.T) {
	for _, desktop := range []bool{false, true} {
		for _, proto := range []string{connection.ProtocolSSH, connection.ProtocolVNC, connection.ProtocolRDP, connection.ProtocolMac} {
			t.Run(fmt.Sprintf("%s/desktop=%v", proto, desktop), func(t *testing.T) {
				a := testApp(t)
				a.desktop = desktop
				prefs := a.store.Preferences()
				prefs.KeyBarPinned = true
				if err := a.store.SetPreferences(prefs); err != nil {
					t.Fatal(err)
				}
				l, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				defer l.Close()
				a.dial(connection.Profile{Proto: proto, Host: l.Addr().String(), User: "tester"}, "secret")
				s := a.sess
				defer func() {
					a.Close()
					select {
					case <-s.ended:
					case <-time.After(2 * time.Second):
						t.Error("dial did not stop")
					}
				}()
				if !s.keyboardCollapsed || s.desktopKeys || s.screen.keyboard || s.keyBarVisible() {
					t.Fatal("new connection inherited an expanded keyboard")
				}
			})
		}
	}
}

func TestSSHTabsShareGlobalKeyboardState(t *testing.T) {
	a := testApp(t)
	a.desktop = false
	first, _, _ := sshTabModel(t, a, "First", "first")
	second, _, _ := sshTabModel(t, a, "Second", "second")
	a.activateSSHTab(first)
	first.keyboardCollapsed = false
	first.terminalView.keyboard = true
	first.showExtra = true
	first.showNumbers = true
	first.syncSSHKeyboard()

	h := &appHarness{root: a.WindowContent(), size: image.Pt(834, 600)}
	h.frame()

	// Switching to tab 2 must keep the exact same expanded keyboard & layer state.
	a.activateSSHTab(second)
	h.frame()
	if second.keyboardCollapsed || !second.terminalView.keyboard || !second.showExtra || !second.showNumbers || !a.softwareKeyboardActive {
		t.Fatalf("tab 2 did not share expanded keyboard: collapsed=%v kbd=%v extra=%v nums=%v soft=%v",
			second.keyboardCollapsed, second.terminalView.keyboard, second.showExtra, second.showNumbers, a.softwareKeyboardActive)
	}
	if h.router.TextInputState() != input.TextInputOpen {
		t.Fatal("tab 2 did not keep the software keyboard open")
	}

	// Collapsing on tab 2 must also collapse tab 1 when switching back.
	second.collapseKeyboardDock()
	h.frame()
	a.activateSSHTab(first)
	h.frame()
	if !first.keyboardCollapsed || first.terminalView.keyboard || first.showExtra || first.showNumbers || a.softwareKeyboardActive || hasSessionControl(h, "Common keys") {
		t.Fatalf("tab 1 did not share collapsed keyboard: collapsed=%v kbd=%v extra=%v nums=%v soft=%v",
			first.keyboardCollapsed, first.terminalView.keyboard, first.showExtra, first.showNumbers, a.softwareKeyboardActive)
	}
	h.control(t, "Keyboard", semantic.Button)
	if h.router.TextInputState() == input.TextInputOpen {
		t.Fatal("collapsed global keyboard still requested software keyboard")
	}

	// Re-expanding on tab 1 must also apply to a newly added tab 3.
	first.keyboardCollapsed = false
	first.terminalView.keyboard = true
	first.syncSSHKeyboard()
	third, _, _ := sshTabModel(t, a, "Third", "third")
	a.activateSSHTab(third)
	h.frame()
	if third.keyboardCollapsed || !third.terminalView.keyboard || !a.softwareKeyboardActive {
		t.Fatalf("new tab 3 did not inherit global expanded keyboard: collapsed=%v kbd=%v soft=%v",
			third.keyboardCollapsed, third.terminalView.keyboard, a.softwareKeyboardActive)
	}
}

func TestDockRepeatStopsOnSSHTabSwitch(t *testing.T) {
	a := testApp(t)
	first, firstTerminal, _ := sshTabModel(t, a, "First", "first")
	second, secondTerminal, _ := sshTabModel(t, a, "Second", "second")
	a.activateSSHTab(first)
	h := &appHarness{root: a.WindowContent(), size: image.Pt(834, 600)}
	h.frame()
	b := h.control(t, "Down arrow", semantic.Button)
	at := f32.Pt(float32(b.Min.X+b.Dx()/2), float32(b.Min.Y+b.Dy()/2))
	h.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 3, Position: at})
	now := time.Now()
	h.frameAt(now)
	h.frameAt(now.Add(dockRepeatDelay))
	if len(firstTerminal.keys) != 1 || firstTerminal.keys[0].Code != uv.KeyDown {
		t.Fatalf("first dock did not start repeating Down: %v", firstTerminal.keys)
	}
	a.activateSSHTab(second)
	h.frameAt(now.Add(dockRepeatDelay + dockRepeatInterval))
	h.router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Touch, PointerID: 3, Position: at})
	h.frameAt(now.Add(dockRepeatDelay + 2*dockRepeatInterval))
	if first.dockPressedID != "" || len(firstTerminal.keys) != 1 || len(secondTerminal.keys) != 0 {
		t.Fatalf("press survived tab switch: held=%q first=%v second=%v", first.dockPressedID, firstTerminal.keys, secondTerminal.keys)
	}
	tapDockAcrossFrames(t, h, "Down arrow")
	if len(secondTerminal.keys) != 1 || secondTerminal.keys[0].Code != uv.KeyDown {
		t.Fatalf("fresh tap on second tab sent %v", secondTerminal.keys)
	}
}

func TestCancelledDockRepeatDoesNotSwallowNextClick(t *testing.T) {
	for _, next := range []string{"Tab", "Escape", "Keyboard extensions toggle", "Collapse key bar"} {
		t.Run(next, func(t *testing.T) {
			s, h := retentionHarness(t, 1)
			b := h.control(t, "Tab", semantic.Button)
			at := f32.Pt(float32(b.Min.X+b.Dx()/2), float32(b.Min.Y+b.Dy()/2))
			h.router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Touch, PointerID: 3, Position: at})
			now := time.Now()
			h.frameAt(now)
			if s.dockPressedID != "dock-main-Tab" {
				t.Fatal("repeat key did not receive press")
			}
			h.frameAt(now.Add(dockRepeatDelay))
			if s.dockRepeatedID != s.dockPressedID {
				t.Fatal("Tab did not repeat")
			}
			h.router.Queue(pointer.Event{Kind: pointer.Cancel, Source: pointer.Touch})
			h.frame()
			s.screen.input.(*recordedInput).q = nil
			// Fast taps can deliver press/release before the next frame.
			tapToolbarControl(t, h, next)
			switch next {
			case "Tab", "Escape":
				want := uint32(rfb.XKTab)
				if next == "Escape" {
					want = rfb.XKEscape
				}
				q := s.screen.input.(*recordedInput).q
				if len(q) != 2 || q[0].sym != want || !q[0].down || q[1].down {
					t.Fatalf("next key was swallowed or duplicated: %+v", q)
				}
			case "Keyboard extensions toggle":
				if !s.showExtra {
					t.Fatal("expansion click was swallowed")
				}
			case "Collapse key bar":
				if !s.keyboardCollapsed || s.screen.keyboard {
					t.Fatal("collapse click was swallowed")
				}
			}
		})
	}
}

func TestKeyboardDockTouchCollapseAndFunctionKeys(t *testing.T) {
	for _, proto := range []string{connection.ProtocolSSH, connection.ProtocolVNC, connection.ProtocolRDP, connection.ProtocolMac} {
		for _, desktop := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/desktop=%v", proto, desktop), func(t *testing.T) {
				a := testApp(t)
				a.desktop = desktop
				var s *sessionView
				var sent func() int
				if proto == connection.ProtocolSSH {
					var m *terminalModel
					s, m, _ = sshTabModel(t, a, "Shell", "host")
					sent = func() int { return len(m.keys) }
				} else {
					s = &sessionView{a: a, conn: connection.Profile{Proto: proto}, screen: touchScreen()}
					s.screen.textEvents = true
					s.screen.keyBarPinned = true
					a.sess = s
					sent = func() int { return len(s.screen.input.(*recordedInput).q) }
				}
				s.keyboardCollapsed, s.sidebarCollapsed = true, true
				h := &appHarness{root: a.WindowContent(), size: image.Pt(390, 844)}
				if desktop {
					h.size.X = 1280
				}
				h.frame()
				for range 2 {
					if hasSessionControl(h, "Common keys") || hasSessionControl(h, "Desktop special keys") {
						t.Fatal("collapsed dock still shows keys")
					}
					if desktop {
						if hasSessionControl(h, "Keyboard") {
							t.Fatal("desktop shows a floating keyboard launcher")
						}
						if proto == connection.ProtocolSSH {
							if hasSessionControl(h, "Special keys") || !h.router.Source().Focused(s.terminalView) {
								t.Fatal("SSH should accept physical keys without a launcher")
							}
							before := sent()
							h.router.Queue(key.Event{Name: key.NameF1, State: key.Press}, key.Event{Name: key.NameF1, State: key.Release})
							h.frame()
							if sent() != before+1 {
								t.Fatal("physical F1 was not delivered exactly once")
							}
							continue
						}
						if a.unifiedNavigation() {
							tapDockAcrossFrames(t, h, "Session tools")
						}
						tapDockAcrossFrames(t, h, "Special keys")
						keys := h.control(t, "Desktop special keys", semantic.Unknown)
						view := h.control(t, "Remote desktop canvas", semantic.Unknown)
						if keys.Max.Y > view.Min.Y {
							t.Fatalf("special keys cover content: %v %v", keys, view)
						}
					} else {
						tapDockAcrossFrames(t, h, "Keyboard")
					}
					if desktop && (a.softwareKeyboardActive || s.screen.keyboard || s.terminalView != nil && s.terminalView.keyboard) {
						t.Fatal("desktop launcher opened the software keyboard")
					}
					if !desktop {
						tapDockAcrossFrames(t, h, "Keyboard extensions toggle")
						tapDockAcrossFrames(t, h, "Function keys")
					}
					before := sent()
					tapDockAcrossFrames(t, h, "F1")
					if sent() <= before {
						t.Fatal("function key sent no input")
					}
					collapse := "Collapse key bar"
					if desktop {
						collapse = "Hide special keys"
					}
					tapDockAcrossFrames(t, h, collapse)
					if !s.keyboardCollapsed || a.softwareKeyboardActive || s.screen.keyboard || s.terminalView != nil && s.terminalView.keyboard {
						t.Fatal("collapse left keyboard open")
					}
				}
			})
		}
	}
}

func TestHardwareKeyboardRemoteActionReturnsToCanvas(t *testing.T) {
	s, h := toolbarHarness(t, 1)
	s.conn.Proto = connection.ProtocolMac
	s.a.hardwareKeyboard = func() bool { return true }
	s.keyboardCollapsed = true
	h.frame()
	h.click(t, "Keyboard", semantic.Button)
	panel := h.control(t, "Special keys panel", semantic.Unknown)
	canvas := h.control(t, "Remote desktop canvas", semantic.Unknown)
	if !panel.In(canvas) || canvas.Size() != h.size || s.screen.keyboard || s.a.softwareKeyboardActive {
		t.Fatal("hardware key panel resized content or requested the software keyboard")
	}
	s.screen.input.(*recordedInput).q = nil
	h.click(t, "Switch remote app", semantic.Button)
	q := s.screen.input.(*recordedInput).q
	if !s.keyboardCollapsed || s.screen.keyboard || s.a.softwareKeyboardActive || len(q) != 4 ||
		q[0].sym != rfb.XKSuperL || !q[0].down || q[1].sym != rfb.XKTab || !q[1].down ||
		q[2].sym != rfb.XKTab || q[2].down || q[3].sym != rfb.XKSuperL || q[3].down {
		t.Fatalf("remote app switch did not complete: keys=%v, panel open=%v", q, s.specialKeys)
	}
}

func TestAutoHideStartsCollapsedAfterLastSSHTabCloses(t *testing.T) {
	a := testApp(t)
	prefs := a.store.Preferences()
	prefs.KeyBarMode = "auto"
	if err := a.store.SetPreferences(prefs); err != nil {
		t.Fatal(err)
	}
	first, _, _ := sshTabModel(t, a, "First", "first")
	first.openSessionKeyboard()
	a.closeSSHTab(first)

	next := &sessionView{a: a, conn: connection.Profile{Proto: connection.ProtocolSSH}, screen: newScreen(), keyboardCollapsed: true}
	a.addSSHTab(next)
	next.terminalView = &terminalView{session: next, terminal: newTerminalModel(t)}
	a.applySSHKeyboard(next)
	h := &appHarness{root: a.WindowContent(), size: image.Pt(390, 844)}
	h.frame()
	if next.keyBarVisible() || next.terminalView.keyboard || h.router.TextInputState() == input.TextInputOpen {
		t.Fatal("new SSH session restored the previous keyboard")
	}
	h.control(t, "Keyboard", semantic.Button)
}
