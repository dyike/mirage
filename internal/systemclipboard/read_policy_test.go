package systemclipboard

import (
	"errors"
	"testing"

	"github.com/dyike/mirage/internal/clip"
)

func TestClipboardSnapshotRequiresPasteForExternalChanges(t *testing.T) {
	var snapshot clipboardSnapshot
	if _, err := snapshot.recall(1, false); !errors.Is(err, ErrPasteRequired) {
		t.Fatal("unknown clipboard was available for background reading")
	}
	content := clip.Content{MIME: clip.Text, Data: []byte("explicitly pasted")}
	snapshot.remember(1, content)
	content.Data[0] = 'X'
	cached, err := snapshot.recall(1, false)
	if err != nil || string(cached.Data) != "explicitly pasted" {
		t.Fatal("explicit paste was not cached independently")
	}
	cached.Data[0] = 'Y'
	again, _ := snapshot.recall(1, false)
	if string(again.Data) != "explicitly pasted" {
		t.Fatal("caller mutated the cached clipboard")
	}
	if _, err := snapshot.recall(2, false); !errors.Is(err, ErrPasteRequired) || snapshot.known {
		t.Fatal("new copy in another app reused previously allowed content")
	}
	snapshot.remember(2, content)
	if _, err := snapshot.recall(3, true); !errors.Is(err, clip.ErrEmpty) || snapshot.known {
		t.Fatal("empty clipboard retained old content")
	}
}
