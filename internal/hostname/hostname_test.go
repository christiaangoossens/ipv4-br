package hostname

import (
	"strings"
	"testing"
)

func TestCheck(t *testing.T) {
	tests := map[string]string{
		"www.example.com":   "",
		"a-b.example.com":   "",
		"xn--bcher-kva.com": "",
		"Www.example.com":   "lowercase",
		"192.0.2.1":         "IP address",
		"2001:db8::1":       "IP address",
		"www.example.com.":  "not a hostname",
		"-bad.example.com":  "not a hostname",
		"bad name.com":      "not a hostname",
		"":                  "1 to 253",
	}

	for name, wantErr := range tests {
		err := Check(name)

		if wantErr == "" && err != nil {
			t.Errorf("Check(%q) = %v, want nil", name, err)
		}

		if wantErr != "" && (err == nil || !strings.Contains(err.Error(), wantErr)) {
			t.Errorf("Check(%q) = %v, want an error about %q", name, err, wantErr)
		}
	}
}

func TestCheckPattern(t *testing.T) {
	if err := CheckPattern("*.example.com"); err != nil {
		t.Errorf("CheckPattern(*.example.com) = %v", err)
	}

	if err := CheckPattern("www.*.example.com"); err == nil {
		t.Error("CheckPattern(www.*.example.com) should fail")
	}
}

func TestMatch(t *testing.T) {
	patterns := []string{"mail.example.com", "*.example.org"}

	tests := map[string]bool{
		"mail.example.com":      true,
		"www.example.com":       false,
		"www.example.org":       true,
		"a.b.example.org":       true,
		"example.org":           false,
		"evil-example.org":      false,
		"mail.example.com.evil": false,
	}

	for name, want := range tests {
		if got := Match(name, patterns); got != want {
			t.Errorf("Match(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestMatchWithoutPatterns(t *testing.T) {
	if !Match("anything.example.com", nil) {
		t.Error("no patterns should match every name")
	}
}
