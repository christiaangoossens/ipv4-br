package proxy

import "testing"

func TestBackendHostname(t *testing.T) {
	proxy := &tcpProxy{defaultHostname: "www.example.com", hostnames: []string{"*.example.com"}}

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
		got, ok := proxy.backendHostname(test.serverName)
		if got != test.want || ok != test.wantOK {
			t.Errorf("backendHostname(%q) = %q, %v, want %q, %v", test.serverName, got, ok, test.want, test.wantOK)
		}
	}
}

func TestBackendHostnameWithoutDefault(t *testing.T) {
	proxy := &tcpProxy{}

	if _, ok := proxy.backendHostname(""); ok {
		t.Error("a client without a server name and no default should be refused")
	}
}
