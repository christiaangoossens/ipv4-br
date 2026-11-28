package backend

import (
	"context"
	"errors"
	"net/netip"
	"testing"
)

var testClient = netip.MustParseAddrPort("192.0.2.1:50000")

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

func TestDialTCPChecksResolvedAddresses(t *testing.T) {
	dialer := newTestDialer(t, "::1")

	_, err := dialer.DialTCP(context.Background(), "evil.example", testClient, 443)

	if !errors.Is(err, ErrDenied) {
		t.Fatalf("err = %v, want ErrDenied for a name that resolves to ::1", err)
	}
}

func TestDialTCPRefusesOwnSourcePrefix(t *testing.T) {
	dialer := newTestDialer(t, "2001:db8:ffff::c000:201")
	dialer.Source = netip.MustParsePrefix("2001:db8:ffff::/96")

	_, err := dialer.DialTCP(context.Background(), "loop.example", testClient, 443)

	if !errors.Is(err, ErrDenied) {
		t.Fatalf("err = %v, want ErrDenied", err)
	}
}

func TestDialTCPRefusesIPv6Client(t *testing.T) {
	dialer := newTestDialer(t, "2001:db8::1")
	client := netip.MustParseAddrPort("[2001:db8::2]:50000")

	_, err := dialer.DialTCP(context.Background(), "www.example.com", client, 443)

	if !errors.Is(err, ErrNotIPv4Client) {
		t.Fatalf("err = %v, want ErrNotIPv4Client", err)
	}
}
