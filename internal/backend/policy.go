// Package backend connects to IPv6 backends from NAT46 source addresses, within an address policy.
package backend

import (
	"errors"
	"fmt"
	"net/netip"
)

var (
	// ErrDenied means the address is never a valid backend, whatever the allowlist says.
	ErrDenied = errors.New("backend address is denied")

	// ErrNotAllowed means the address is outside every allowed backend prefix.
	ErrNotAllowed = errors.New("backend address is not allowed")
)

// builtinDenied are addresses that would turn the proxy into a path to loopback, link-local or multicast
// addresses, or back into the IPv4 internet through some translation, tunnel or routing mechanism.
var builtinDenied = []netip.Prefix{
	// Unspecified, loopback and IPv4-compatible (deprecated)
	netip.MustParsePrefix("::/96"),

	// IPv4-mapped, and IPv4-translated (RFC 2765)
	netip.MustParsePrefix("::ffff:0:0/96"),
	netip.MustParsePrefix("::ffff:0:0:0/96"),

	// NAT64 Well-Known Prefix (RFC 6052) and local-use translation prefix (RFC 8215), which includes our own
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),

	// Teredo and 6to4
	netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2002::/16"),

	// SRv6 SIDs (RFC 9602), which can decapsulate into IPv4 on a router
	netip.MustParsePrefix("5f00::/16"),

	// Link-local, site-local (deprecated) and multicast
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("fec0::/10"),
	netip.MustParsePrefix("ff00::/8"),
}

// Policy decides which addresses the proxy may connect to.
type Policy struct {
	allowed []netip.Prefix
}

// NewPolicy returns a policy that allows the allowed prefixes, minus the built-in denylist. The allowed
// prefixes must not contain NAT64 or other translation prefixes of your own.
func NewPolicy(allowed []netip.Prefix) Policy {
	return Policy{allowed: allowed}
}

// Check returns ErrDenied or ErrNotAllowed (wrapped) if address may not be used as a backend.
func (policy Policy) Check(address netip.Addr) error {
	if !address.Is6() {
		return fmt.Errorf("%w: %v is not IPv6", ErrDenied, address)
	}

	// Prefixes never contain zoned addresses, and only link-local addresses have zones anyway.
	if address.Zone() != "" {
		return fmt.Errorf("%w: %v has a zone", ErrDenied, address)
	}

	for _, prefix := range builtinDenied {
		if prefix.Contains(address) {
			return fmt.Errorf("%w: %v is in %v", ErrDenied, address, prefix)
		}
	}

	for _, prefix := range policy.allowed {
		if prefix.Contains(address) {
			return nil
		}
	}

	return fmt.Errorf("%w: %v", ErrNotAllowed, address)
}
