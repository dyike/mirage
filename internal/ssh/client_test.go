package ssh

import "testing"

func TestAddress(t *testing.T) {
	for input, want := range map[string]string{"host": "host:22", "host:2222": "host:2222", "::1": "[::1]:22", "[::1]": "[::1]:22", "[::1]:2222": "[::1]:2222"} {
		got, err := Address(input)
		if err != nil || got != want {
			t.Errorf("%s = %s, %v", input, got, err)
		}
	}
	for _, input := range []string{"", "host:bad:22"} {
		if _, err := Address(input); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
}
