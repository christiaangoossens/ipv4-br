package backend

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"syscall"
	"time"
)

// ErrNotIPv4Client means the client did not connect over IPv4, so there is no address to embed.
var ErrNotIPv4Client = errors.New("client is not an IPv4 client")

const defaultTimeout = 5 * time.Second

// Dialer connects to backends from a NAT46 source address: Source with the client's IPv4 address in
// the last 32 bits, and the client's own source port where possible.
type Dialer struct {
	Source   netip.Prefix
	Policy   Policy
	Resolver *net.Resolver
	Timeout  time.Duration
}

// DialTCP connects to the IPv6 addresses of hostname on port, trying each one the policy allows.
//
// Keeping the client's source port is best effort. It collides when the same client address and port
// already has a connection to the same backend, for example behind CGNAT or while the previous
// connection is in TIME_WAIT. DialTCP then retries once with a port chosen by the kernel.
func (dialer *Dialer) DialTCP(ctx context.Context, hostname string, client netip.AddrPort, port uint16) (*net.TCPConn, error) {
	clientAddr := client.Addr().Unmap()
	if !clientAddr.Is4() {
		return nil, fmt.Errorf("%w: %v", ErrNotIPv4Client, client)
	}

	source := netip.AddrPortFrom(SourceAddr(dialer.Source, clientAddr), client.Port())
	target := net.JoinHostPort(fullyQualified(hostname), strconv.Itoa(int(port)))

	conn, err := dialer.dialTCP(ctx, source, target)
	if errors.Is(err, syscall.EADDRINUSE) || errors.Is(err, syscall.EADDRNOTAVAIL) {
		conn, err = dialer.dialTCP(ctx, netip.AddrPortFrom(source.Addr(), 0), target)
	}

	return conn, err
}

// dialTCP connects to target from the source address and port.
func (dialer *Dialer) dialTCP(ctx context.Context, source netip.AddrPort, target string) (*net.TCPConn, error) {
	netDialer := net.Dialer{
		Timeout:   dialer.timeout(),
		LocalAddr: net.TCPAddrFromAddrPort(source),
		Resolver:  dialer.Resolver,
		Control:   dialer.control,
	}

	conn, err := netDialer.DialContext(ctx, "tcp6", target)
	if err != nil {
		return nil, err
	}

	return conn.(*net.TCPConn), nil
}

// timeout returns the connect timeout, with a default when none is set.
func (dialer *Dialer) timeout() time.Duration {
	if dialer.Timeout == 0 {
		return defaultTimeout
	}

	return dialer.Timeout
}

// control runs for every address the dialer tries, before the socket binds or connects. It enforces
// the policy at connect time, so a DNS answer can never slip past it.
func (dialer *Dialer) control(_, address string, socket syscall.RawConn) error {
	target, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}

	if dialer.Source.Contains(target.Addr()) {
		return fmt.Errorf("%w: %v is in our own source prefix", ErrDenied, target.Addr())
	}

	if err := dialer.Policy.Check(target.Addr()); err != nil {
		return err
	}

	return setSourceOptions(socket)
}
