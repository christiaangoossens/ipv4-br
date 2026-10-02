package backend

import (
	"errors"
	"net/netip"
	"testing"
)

func TestPolicyCheck(t *testing.T) {
	policy := NewPolicy([]netip.Prefix{netip.MustParsePrefix("::/0")})

	denied := []string{
		"::",
		"::1",
		"::ffff:192.0.2.1",
		"::ffff:0:c000:201",
		"64:ff9b::c000:201",
		"64:ff9b:1:1977:54:2001:c000:201",
		"2001:0:4136:e378::1",
		"2002:c000:201::1",
		"5f00::1",
		"fe80::1",
		"fe80::1%eth0",
		"fec0::1",
		"ff02::1",
		"192.0.2.1",
	}

	for _, address := range denied {
		err := policy.Check(netip.MustParseAddr(address))
		if !errors.Is(err, ErrDenied) {
			t.Errorf("Check(%s) = %v, want ErrDenied", address, err)
		}
	}
}

func TestPolicyAllowlist(t *testing.T) {
	policy := NewPolicy([]netip.Prefix{netip.MustParsePrefix("2001:db8:aaaa::/48")})

	if err := policy.Check(netip.MustParseAddr("2001:db8:aaaa::1")); err != nil {
		t.Errorf("address inside the allowlist: %v", err)
	}

	err := policy.Check(netip.MustParseAddr("2001:db8:bbbb::1"))
	if !errors.Is(err, ErrNotAllowed) {
		t.Errorf("address outside the allowlist: got %v, want ErrNotAllowed", err)
	}
}
