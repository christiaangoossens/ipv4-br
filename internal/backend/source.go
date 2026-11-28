package backend

import (
	"net/netip"
	"syscall"
)

// sourceAddr embeds the IPv4 address client in the last 32 bits of the /96 prefix.
func sourceAddr(prefix netip.Prefix, client netip.Addr) netip.Addr {
	address := prefix.Addr().As16()
	clientBytes := client.Unmap().As4()

	copy(address[12:], clientBytes[:])

	return netip.AddrFrom16(address)
}

// ipv6DontFrag is IPV6_DONTFRAG from linux/in6.h, which the syscall package lacks.
const ipv6DontFrag = 62

// setSourceOptions lets the socket bind to the NAT46 source address, even before the local route for the /96
// exists.
//
// A TCP socket may share the client's source port with other connections, because the kernel keeps TCP
// connections apart by both ends. A UDP socket may not: two sockets on the same address and port could both
// get the backend's replies, so the second bind fails and the dialer picks another port. UDP sockets also
// never fragment.
func setSourceOptions(socket syscall.RawConn, udp bool) error {
	var optionErr error

	err := socket.Control(func(fd uintptr) {
		optionErr = syscall.SetsockoptInt(int(fd), syscall.SOL_IP, syscall.IP_FREEBIND, 1)
		if optionErr != nil {
			return
		}

		if udp {
			optionErr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IPV6, ipv6DontFrag, 1)
		} else {
			optionErr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1)
		}
	})
	if err != nil {
		return err
	}

	return optionErr
}
