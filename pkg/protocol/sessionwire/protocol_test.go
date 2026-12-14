package sessionwire

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

func TestFramingRoundTripAndBounds(t *testing.T) {
	want := Message{Type: "screen", Columns: 80, Rows: 24, Data: []byte(strings.Repeat("中文 terminal\n", 1000))}
	var b bytes.Buffer
	if err := Write(&b, want); err != nil {
		t.Fatal(err)
	}
	got, err := Read(&b)
	if err != nil || got.Version != Version || !bytes.Equal(got.Data, want.Data) {
		t.Fatalf("roundtrip: %v", err)
	}
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], MaxFrame+1)
	if _, err := Read(bytes.NewReader(header[:])); err == nil {
		t.Fatal("accepted oversized frame")
	}
	if _, err := Read(strings.NewReader("\x00\x00\x00\x05abc")); err == nil {
		t.Fatal("accepted truncated frame")
	}
	if ValidName("../other") || ValidName("a;exit") || ValidSize(0, 80) || ValidSize(80, MaxRows+1) {
		t.Fatal("unsafe protocol argument accepted")
	}
}
