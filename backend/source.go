package backend

import (
	"net/netip"
	"syscall"
)

// SourceAddr embeds the IPv4 address client in the last 32 bits of the /96 prefix.
func SourceAddr(prefix netip.Prefix, client netip.Addr) netip.Addr {
	address := prefix.Addr().As16()
	clientBytes := client.Unmap().As4()

	copy(address[12:], clientBytes[:])

	return netip.AddrFrom16(address)
}

// setSourceOptions lets the socket bind to the NAT46 source address, even before the local route for
// the /96 exists, and share the client's source port with other connections.
func setSourceOptions(socket syscall.RawConn) error {
	var optionErr error

	err := socket.Control(func(fd uintptr) {
		optionErr = syscall.SetsockoptInt(int(fd), syscall.SOL_IP, syscall.IP_FREEBIND, 1)
		if optionErr != nil {
			return
		}

		optionErr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1)
	})
	if err != nil {
		return err
	}

	return optionErr
}
