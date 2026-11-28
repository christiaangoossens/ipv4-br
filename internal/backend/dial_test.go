package backend

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
)

// newTestDialer returns a dialer that resolves every name to answer, and allows every backend the built-in
// denylist doesn't deny.
func newTestDialer(t *testing.T, answer string) *Dialer {
	t.Helper()

	return &Dialer{
		Source:   netip.MustParsePrefix("64:ff9b:1:6449:6:2001::/96"),
		Policy:   NewPolicy([]netip.Prefix{netip.MustParsePrefix("::/0")}),
		Resolver: NewResolver(startFakeDNS(t, netip.MustParseAddr(answer))),
	}
}

// dialFunc is DialTCP or DialUDP, so every refusal is tested for both.
type dialFunc func(dialer *Dialer, ctx context.Context, hostname string, client netip.AddrPort, port uint16) (net.Conn, error)

var dialFuncs = map[string]dialFunc{
	"TCP": func(dialer *Dialer, ctx context.Context, hostname string, client netip.AddrPort, port uint16) (net.Conn, error) {
		return dialer.DialTCP(ctx, hostname, client, port)
	},
	"UDP": func(dialer *Dialer, ctx context.Context, hostname string, client netip.AddrPort, port uint16) (net.Conn, error) {
		return dialer.DialUDP(ctx, hostname, client, port)
	},
}

func TestDialRefuses(t *testing.T) {
	tests := []struct {
		name    string
		answer  string
		source  string
		denied  string
		client  string
		wantErr error
	}{
		{"name resolves to loopback", "::1", "", "", "192.0.2.1:50000", ErrDenied},
		{"name resolves into own source prefix", "2001:db8:ffff::c000:201", "2001:db8:ffff::/96", "", "192.0.2.1:50000", ErrDenied},
		{"name resolves into a denied prefix", "2001:db8:eeee::c000:201", "", "2001:db8:eeee::/96", "192.0.2.1:50000", ErrDenied},
		{"IPv6 client", "2001:db8::1", "", "", "[2001:db8::2]:50000", ErrNotIPv4Client},
	}

	for _, test := range tests {
		for protocol, dial := range dialFuncs {
			t.Run(protocol+" "+test.name, func(t *testing.T) {
				dialer := newTestDialer(t, test.answer)
				if test.source != "" {
					dialer.Source = netip.MustParsePrefix(test.source)
				}

				if test.denied != "" {
					dialer.Denied = []netip.Prefix{netip.MustParsePrefix(test.denied)}
				}

				_, err := dial(dialer, context.Background(), "www.example.com", netip.MustParseAddrPort(test.client), 443)

				if !errors.Is(err, test.wantErr) {
					t.Fatalf("err = %v, want %v", err, test.wantErr)
				}
			})
		}
	}
}
