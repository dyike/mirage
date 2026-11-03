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
