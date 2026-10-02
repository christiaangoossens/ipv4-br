package backend

import (
	"context"
	"errors"
	"net/netip"
	"testing"
)

func newTestDialer(allowed ...string) *Dialer {
	var prefixes []netip.Prefix
	for _, prefix := range allowed {
		prefixes = append(prefixes, netip.MustParsePrefix(prefix))
	}

	return &Dialer{
		Source: netip.MustParsePrefix("64:ff9b:1:1977:54:2001::/96"),
		Policy: NewPolicy(prefixes),
	}
}

var testClient = netip.MustParseAddrPort("192.0.2.1:50000")

func TestDialTCPRefusesDeniedBackend(t *testing.T) {
	dialer := newTestDialer("::/0")

	_, err := dialer.DialTCP(context.Background(), "::1", testClient, 443)

	if !errors.Is(err, ErrDenied) {
		t.Fatalf("err = %v, want ErrDenied", err)
	}
}

func TestDialTCPRefusesBackendOutsideAllowlist(t *testing.T) {
	dialer := newTestDialer("2001:db8:aaaa::/48")

	_, err := dialer.DialTCP(context.Background(), "2001:db8:bbbb::1", testClient, 443)

	if !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("err = %v, want ErrNotAllowed", err)
	}
}

func TestDialTCPRefusesOwnSourcePrefix(t *testing.T) {
	dialer := newTestDialer("::/0")
	dialer.Source = netip.MustParsePrefix("2001:db8:ffff::/96")

	_, err := dialer.DialTCP(context.Background(), "2001:db8:ffff::c000:201", testClient, 443)

	if !errors.Is(err, ErrDenied) {
		t.Fatalf("err = %v, want ErrDenied", err)
	}
}

func TestDialTCPRefusesIPv6Client(t *testing.T) {
	dialer := newTestDialer("2001:db8:aaaa::/48")
	client := netip.MustParseAddrPort("[2001:db8::1]:50000")

	_, err := dialer.DialTCP(context.Background(), "2001:db8:aaaa::1", client, 443)

	if !errors.Is(err, ErrNotIPv4Client) {
		t.Fatalf("err = %v, want ErrNotIPv4Client", err)
	}
}

func TestDialTCPChecksResolvedAddresses(t *testing.T) {
	dialer := newTestDialer("::/0")
	dialer.Resolver = NewResolver(startFakeDNS(t, netip.MustParseAddr("::1")))

	_, err := dialer.DialTCP(context.Background(), "evil.test", testClient, 443)

	if !errors.Is(err, ErrDenied) {
		t.Fatalf("err = %v, want ErrDenied for a name that resolves to ::1", err)
	}
}
