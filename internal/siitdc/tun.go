package siitdc

import (
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"syscall"
	"unsafe"
)

// iffMultiQueue is IFF_MULTI_QUEUE from linux/if_tun.h, which the syscall package lacks.
const iffMultiQueue = 0x0100

// openTun attaches n queues to the existing multi-queue tun device called name, for raw IP packets without an
// extra header. The kernel spreads the flows over the queues. A device that isn't multi-queue still works, with
// one queue and a warning. The device must belong to this user, so no privileges are needed. Closing a file ends
// a blocked Read on it.
func openTun(name string, n int) ([]*os.File, error) {
	first, err := openQueue(name, iffMultiQueue)

	// The kernel refuses the flag when the device was created without it.
	if errors.Is(err, syscall.EINVAL) {
		slog.Warn("tun device is not multi-queue, so the translator uses only one CPU; set MultiQueue=yes on it", "tun", name)

		first, err = openQueue(name, 0)
		if err != nil {
			return nil, err
		}

		return []*os.File{first}, nil
	}

	if err != nil {
		return nil, err
	}

	queues := []*os.File{first}

	for len(queues) < n {
		queue, err := openQueue(name, iffMultiQueue)
		if err != nil {
			closeAll(queues)

			return nil, err
		}

		queues = append(queues, queue)
	}

	return queues, nil
}

// openQueue attaches one queue to the tun device called name, with the extra flags.
func openQueue(name string, flags uint16) (*os.File, error) {
	fd, err := syscall.Open("/dev/net/tun", syscall.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("opening /dev/net/tun: %w", err)
	}

	// struct ifreq: the interface name in 16 bytes, then the flags.
	var request [40]byte
	copy(request[:15], name)
	binary.NativeEndian.PutUint16(request[16:], syscall.IFF_TUN|syscall.IFF_NO_PI|flags)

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

// closeAll closes every queue. Closing one twice does no harm.
func closeAll(queues []*os.File) {
	for _, queue := range queues {
		queue.Close()
	}
}
