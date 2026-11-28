package proxy

import (
	"context"
	"net"
	"net/netip"
	"syscall"
)

// listenTCP listens on address. It may start before the address is on the loopback interface.
func listenTCP(ctx context.Context, address netip.AddrPort) (*net.TCPListener, error) {
	config := net.ListenConfig{Control: setFreebind}

	listener, err := config.Listen(ctx, "tcp4", address.String())
	if err != nil {
		return nil, err
	}

	return listener.(*net.TCPListener), nil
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
