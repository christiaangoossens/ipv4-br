package proxy

import "testing"

func TestBackendHostname(t *testing.T) {
	frontend := &frontend{defaultHostname: "www.example.com", hostnames: []string{"*.example.com"}}

	tests := []struct {
		serverName string
		want       string
		wantOK     bool
	}{
		{"mail.example.com", "mail.example.com", true},
		{"", "www.example.com", true},
		{"www.example.org", "", false},
		{"2001:db8::1", "", false},
		{"192.0.2.1", "", false},
		{"bad name.example.com", "", false},
	}

	for _, test := range tests {
		got, ok := frontend.backendHostname(test.serverName)
		if got != test.want || ok != test.wantOK {
			t.Errorf("backendHostname(%q) = %q, %v, want %q, %v", test.serverName, got, ok, test.want, test.wantOK)
		}
	}
}

func TestBackendHostnameWithoutDefault(t *testing.T) {
	frontend := &frontend{}

	if _, ok := frontend.backendHostname(""); ok {
		t.Error("a client without a server name and no default should be refused")
	}
}
