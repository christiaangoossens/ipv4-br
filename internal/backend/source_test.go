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
		bindWithSourceOptions(t, source)
	}
}

// bindWithSourceOptions binds a new TCP socket to source after applying setSourceOptions.
func bindWithSourceOptions(t *testing.T, source *syscall.SockaddrInet6) {
	t.Helper()

	fd, err := syscall.Socket(syscall.AF_INET6, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatalf("socket: %v", err)
	}

	file := os.NewFile(uintptr(fd), "socket")
	t.Cleanup(func() { file.Close() })

	raw, err := file.SyscallConn()
	if err != nil {
		t.Fatalf("SyscallConn: %v", err)
	}

	if err := setSourceOptions(raw); err != nil {
		t.Fatalf("setSourceOptions: %v", err)
	}

	if err := syscall.Bind(fd, source); err != nil {
		t.Fatalf("bind: %v", err)
	}
}
