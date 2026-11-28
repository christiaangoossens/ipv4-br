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

// dialTimeout is how long connecting to a backend may take.
const dialTimeout = 5 * time.Second

// Dialer connects to backends from a NAT46 source address: Source with the client's IPv4 address in
// the last 32 bits, and the client's own source port where possible.
type Dialer struct {
	Source   netip.Prefix
	Policy   Policy
	Resolver *net.Resolver

	// Denied are more prefixes of our own that are never a backend, such as the SIIT prefix.
	Denied []netip.Prefix
}

// DialTCP connects to the IPv6 addresses of hostname on port, trying each one the policy allows. Hostname
// must be a DNS name, not an IP address.
//
// Keeping the client's source port is best effort. It collides when the same client address and port
// already has a connection to the same backend, for example behind CGNAT or while the previous
// connection is in TIME_WAIT. DialTCP then retries once with a port chosen by the kernel.
func (dialer *Dialer) DialTCP(ctx context.Context, hostname string, client netip.AddrPort, port uint16) (*net.TCPConn, error) {
	conn, err := dialer.dial(ctx, "tcp6", hostname, client, port)
	if err != nil {
		return nil, err
	}

	return conn.(*net.TCPConn), nil
}

// DialUDP is DialTCP for UDP. The socket never fragments: a datagram too big for the path fails to send, so
// QUIC's path MTU discovery sees it as lost, instead of the backend getting fragments.
func (dialer *Dialer) DialUDP(ctx context.Context, hostname string, client netip.AddrPort, port uint16) (*net.UDPConn, error) {
	conn, err := dialer.dial(ctx, "udp6", hostname, client, port)
	if err != nil {
		return nil, err
	}

	return conn.(*net.UDPConn), nil
}

// dial connects to hostname on port over network, from the NAT46 source address of client.
func (dialer *Dialer) dial(ctx context.Context, network, hostname string, client netip.AddrPort, port uint16) (net.Conn, error) {
	clientAddr := client.Addr().Unmap()
	if !clientAddr.Is4() {
		return nil, fmt.Errorf("%w: %v", ErrNotIPv4Client, client)
	}

	source := netip.AddrPortFrom(sourceAddr(dialer.Source, clientAddr), client.Port())

	// The root dot makes the name fully qualified, so resolv.conf search domains never apply to it.
	target := net.JoinHostPort(hostname+".", strconv.Itoa(int(port)))

	conn, err := dialer.dialFrom(ctx, network, source, target)
	if errors.Is(err, syscall.EADDRINUSE) || errors.Is(err, syscall.EADDRNOTAVAIL) {
		conn, err = dialer.dialFrom(ctx, network, netip.AddrPortFrom(source.Addr(), 0), target)
	}

	return conn, err
}

// dialFrom connects to target from the source address and port.
func (dialer *Dialer) dialFrom(ctx context.Context, network string, source netip.AddrPort, target string) (net.Conn, error) {
	netDialer := net.Dialer{
		Timeout:  dialTimeout,
		Resolver: dialer.Resolver,
		Control:  dialer.control,
	}

	if network == "udp6" {
		netDialer.LocalAddr = net.UDPAddrFromAddrPort(source)
	} else {
		netDialer.LocalAddr = net.TCPAddrFromAddrPort(source)
	}

	return netDialer.DialContext(ctx, network, target)
}

// control runs for every address the dialer tries, before the socket binds or connects. It enforces
// the policy at connect time, so a DNS answer can never slip past it.
func (dialer *Dialer) control(network, address string, socket syscall.RawConn) error {
	target, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}

	for _, prefix := range append([]netip.Prefix{dialer.Source}, dialer.Denied...) {
		if prefix.Contains(target.Addr()) {
			return fmt.Errorf("%w: %v is in our own prefix %v", ErrDenied, target.Addr(), prefix)
		}
	}

	if err := dialer.Policy.Check(target.Addr()); err != nil {
		return err
	}

	return setSourceOptions(socket, network == "udp6")
}
