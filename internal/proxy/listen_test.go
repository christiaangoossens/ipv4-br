package proxy

import (
	"context"
	"net/netip"
	"syscall"
	"testing"
)

func TestListenUDPNeverFragments(t *testing.T) {
	conn, err := listenUDP(context.Background(), netip.MustParseAddrPort("127.0.0.1:0"))
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	defer conn.Close()

	socket, err := conn.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}

	var discover int

	socket.Control(func(fd uintptr) {
		discover, err = syscall.GetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_MTU_DISCOVER)
	})

	if err != nil || discover != syscall.IP_PMTUDISC_DO {
		t.Errorf("IP_MTU_DISCOVER is %d, %v, want IP_PMTUDISC_DO", discover, err)
	}
}
