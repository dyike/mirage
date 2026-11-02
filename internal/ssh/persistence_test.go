package ssh

import (
	"strings"
	"testing"
)

func TestPersistentSessionNameValidation(t *testing.T) {
	for _, name := range []string{"work", "mirage-123", "test_2", strings.Repeat("a", 64)} {
		if err := ValidateSessionName(name); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"", "a.b", "a:b", "$(touch nope)", "a'b", "a\nb", "work space", strings.Repeat("a", 65)} {
		if ValidateSessionName(name) == nil {
			t.Fatalf("accepted unsafe or ambiguous session name %q", name)
		}
	}
}

func TestParseRemoteSessionInfo(t *testing.T) {
	input := "work\tcodex\t/home/me/mirage\tFix SSH reconnect\t1\t1\t1\nwork\tzsh\t/home/me\thidden\t1\t0\t1\nother\tbash\t/tmp\thostname\t0\t1\t1\ninvalid\tline"
	items := parseSessionInfo(input)
	if len(items) != 2 || items[0].Title != "Fix SSH reconnect" || items[0].Directory != "/home/me/mirage" || items[1].Attached {
		t.Fatalf("bad metadata: %+v", items)
	}
}
