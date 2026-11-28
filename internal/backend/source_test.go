package backend

import (
	"net/netip"
	"os"
	"syscall"
	"testing"
)

func TestSourceAddrEmbedsClient(t *testing.T) {
	prefix := netip.MustParsePrefix("64:ff9b:1:6449:6:2001::/96")

	for _, client := range []string{"192.0.2.1", "::ffff:192.0.2.1"} {
		got := sourceAddr(prefix, netip.MustParseAddr(client))

		if want := netip.MustParseAddr("64:ff9b:1:6449:6:2001:c000:201"); got != want {
			t.Errorf("sourceAddr(%s) = %v, want %v", client, got, want)
		}
	}
}

func TestSourceOptionsAllowSharedNonLocalBind(t *testing.T) {
	source := &syscall.SockaddrInet6{
		Addr: netip.MustParseAddr("64:ff9b:1:6449:6:2001:c000:201").As16(),
		Port: 50000,
	}

	for range 2 {
		if _, err := bindWithSourceOptions(t, syscall.SOCK_STREAM, source); err != nil {
			t.Fatalf("bind: %v", err)
		}
	}
}

func TestUDPSourceOptions(t *testing.T) {
	source := &syscall.SockaddrInet6{
		Addr: netip.MustParseAddr("64:ff9b:1:6449:6:2001:c000:201").As16(),
		Port: 50000,
	}

	fd, err := bindWithSourceOptions(t, syscall.SOCK_DGRAM, source)
	if err != nil {
		t.Fatalf("bind: %v", err)
	}

	if dontFragment, _ := syscall.GetsockoptInt(fd, syscall.IPPROTO_IPV6, ipv6DontFrag); dontFragment != 1 {
		t.Error("IPV6_DONTFRAG is not set")
	}

	// A second session with the same source must fail, so the dialer falls back to another port.
	if _, err := bindWithSourceOptions(t, syscall.SOCK_DGRAM, source); err != syscall.EADDRINUSE {
		t.Errorf("second bind: got %v, want EADDRINUSE", err)
	}
}

// bindWithSourceOptions binds a new socket of socketType to source after applying setSourceOptions.
func bindWithSourceOptions(t *testing.T, socketType int, source *syscall.SockaddrInet6) (int, error) {
	t.Helper()

	fd, err := syscall.Socket(syscall.AF_INET6, socketType, 0)
	if err != nil {
		t.Fatalf("socket: %v", err)
	}

	file := os.NewFile(uintptr(fd), "socket")
	t.Cleanup(func() { file.Close() })

	raw, err := file.SyscallConn()
	if err != nil {
		t.Fatalf("SyscallConn: %v", err)
	}

	if err := setSourceOptions(raw, socketType == syscall.SOCK_DGRAM); err != nil {
		t.Fatalf("setSourceOptions: %v", err)
	}

	return fd, syscall.Bind(fd, source)
}
