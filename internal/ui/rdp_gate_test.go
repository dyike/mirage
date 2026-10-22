package ui

import (
	"testing"

	"github.com/dyike/keel/gio/io/input"
	"github.com/dyike/keel/gio/io/semantic"
	"github.com/dyike/keel/ui/el"
	"github.com/dyike/mirage/internal/connection"
)

func TestRDPBuildGate(t *testing.T) {
	a := testApp(t)
	a.connect(connection.Profile{Host: "unused.local", Proto: connection.ProtocolRDP})
	if (a.prompt != nil) != rdpPreviewEnabled || a.sess != nil {
		t.Fatal("RDP gate did not select password prompt or blocked notice")
	}
	if !rdpPreviewEnabled {
		a.dial(connection.Profile{Proto: connection.ProtocolRDP}, "unused")
		if a.sess != nil || a.status == "" {
			t.Fatal("normal build allowed direct RDP dialing")
		}
	}
}

func TestRDPPreviewQualityControls(t *testing.T) {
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
	if labels["No H.264"] != rdpPreviewEnabled || labels["Share clipboard"] != rdpPreviewEnabled {
		t.Fatal("preview quality and clipboard controls must follow the RDP gate")
	}
	if rdpPreviewEnabled {
		h.click(t, "No H.264", semantic.Button)
		if a.editor.c.Quality != connection.QualityClear {
			t.Fatal("No H.264 did not select CPU codecs")
		}
	}
}
