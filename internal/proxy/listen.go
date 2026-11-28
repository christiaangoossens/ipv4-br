package proxy

import (
	"context"
	"net"
	"net/netip"
	"syscall"
)

// udpReadBuffer is the receive buffer of a UDP listener: about 3,000 datagrams of 1,200 bytes.
const udpReadBuffer = 4 << 20

// listenTCP listens on address. It may start before the address is on the loopback interface.
func listenTCP(ctx context.Context, address netip.AddrPort) (*net.TCPListener, error) {
	config := net.ListenConfig{Control: setFreebind}

	listener, err := config.Listen(ctx, "tcp4", address.String())
	if err != nil {
		return nil, err
	}

	return listener.(*net.TCPListener), nil
}

// listenUDP is listenTCP for UDP.
func listenUDP(ctx context.Context, address netip.AddrPort) (*net.UDPConn, error) {
	config := net.ListenConfig{Control: setUDPOptions}

	conn, err := config.ListenPacket(ctx, "udp4", address.String())
	if err != nil {
		return nil, err
	}

	// Room for bursts while the process waits for CPU. The kernel caps it at net.core.rmem_max.
	udp := conn.(*net.UDPConn)
	udp.SetReadBuffer(udpReadBuffer)

	return udp, nil
}

// setFreebind lets the socket bind to an address that is not (yet) assigned to this machine.
func setFreebind(_, _ string, socket syscall.RawConn) error {
	var optionErr error

	err := socket.Control(func(fd uintptr) {
		optionErr = syscall.SetsockoptInt(int(fd), syscall.SOL_IP, syscall.IP_FREEBIND, 1)
	})
	if err != nil {
		return err
	}

	return optionErr
}

// setUDPOptions is setFreebind, and makes the kernel drop datagrams that don't fit the path to the client
// instead of fragmenting them (RFC 9000 Section 14).
func setUDPOptions(network, address string, socket syscall.RawConn) error {
	if err := setFreebind(network, address, socket); err != nil {
		return err
	}

	var optionErr error

	err := socket.Control(func(fd uintptr) {
		optionErr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_MTU_DISCOVER, syscall.IP_PMTUDISC_DO)
	})
	if err != nil {
		return err
	}

	return optionErr
}
