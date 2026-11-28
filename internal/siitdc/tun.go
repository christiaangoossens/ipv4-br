package siitdc

import (
	"encoding/binary"
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// openTun attaches to the existing tun device called name, for raw IP packets without an extra header. The
// device must belong to this user, so no privileges are needed. Closing the file ends a blocked Read.
func openTun(name string) (*os.File, error) {
	fd, err := syscall.Open("/dev/net/tun", syscall.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("opening /dev/net/tun: %w", err)
	}

	// struct ifreq: the interface name in 16 bytes, then the flags.
	var request [40]byte
	copy(request[:15], name)
	binary.NativeEndian.PutUint16(request[16:], syscall.IFF_TUN|syscall.IFF_NO_PI)

	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.TUNSETIFF, uintptr(unsafe.Pointer(&request[0])))
	if errno != 0 {
		syscall.Close(fd)

		return nil, fmt.Errorf("attaching to tun device %s (does it exist, and belong to this user?): %w", name, errno)
	}

	// Non-blocking, so the Go runtime can wait for packets without a thread, and Close can interrupt it.
	if err := syscall.SetNonblock(fd, true); err != nil {
		syscall.Close(fd)

		return nil, err
	}

	return os.NewFile(uintptr(fd), name), nil
}
