package ui

import (
	"testing"

	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
)

func TestRDPConnectAsksForPassword(t *testing.T) {
	a := testApp(t)
	a.connect(connection.Profile{Host: "unused.local", Proto: connection.ProtocolRDP})
	if a.prompt == nil || a.sess != nil {
		t.Fatal("RDP connection did not ask for a password")
	}
}

func TestRDPEditorControls(t *testing.T) {
	a := testApp(t)
	a.openEditor(connection.Profile{Proto: connection.ProtocolRDP, Quality: connection.QualityAuto})
	h := &appHarness{root: el.Root(a)}
	h.frame()
	labels := make(map[string]bool)
	var visit func(input.SemanticNode)
	visit = func(n input.SemanticNode) {
		labels[n.Desc.Label] = true
		for _, child := range n.Children {
			visit(child)
		}
	}
	for _, n := range h.router.AppendSemantics(nil) {
		visit(n)
	}
	for _, label := range []string{"No H.264", "Share clipboard", "Play sound"} {
		if !labels[label] {
			t.Fatalf("RDP editor lacks %q", label)
		}
	}
	h.click(t, "No H.264", semantic.Button)
	if a.editor.c.Quality != connection.QualityClear {
		t.Fatal("No H.264 did not select CPU codecs")
	}
	// Sound plays here by default; turning it off is saved.
	if !a.editor.sound.Value() {
		t.Fatal("RDP sound off by default")
	}
}

func TestNonRDPEditorHasNoSoundSwitch(t *testing.T) {
	a := testApp(t)
	a.openEditor(connection.Profile{Proto: connection.ProtocolVNC, Quality: connection.QualityAuto})
	h := &appHarness{root: el.Root(a)}
	h.frame()
	found := false
	var visit func(input.SemanticNode)
	visit = func(n input.SemanticNode) {
		found = found || n.Desc.Label == "Play sound"
		for _, child := range n.Children {
			visit(child)
		}
	}
	for _, n := range h.router.AppendSemantics(nil) {
		visit(n)
	}
	if found {
		t.Fatal("VNC editor shows the RDP sound switch")
	}
}
