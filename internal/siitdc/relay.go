package siitdc

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/christiaangoossens/go-siit"
)

// maxPacketSize fits any packet a tun device hands out.
const maxPacketSize = 65535

// relay reads packets from tun, translates them and writes them back, until tun is closed. Both IP versions use
// the same tun device: the kernel routes the translated packet on.
func relay(tun io.ReadWriter, translator *siit.Translator, limit *rateLimit) error {
	buffer := make([]byte, maxPacketSize)

	for {
		n, err := tun.Read(buffer)
		if errors.Is(err, os.ErrClosed) {
			return nil
		}

		if err != nil {
			return err
		}

		if n == 0 || !limit.allow(time.Now()) {
			continue
		}

		if packet := translate(translator, buffer[:n]); len(packet) > 0 {
			tun.Write(packet)
		}
	}
}

// translate returns the translated packet, the ICMP error to send back, or nothing for a packet to drop.
func translate(translator *siit.Translator, packet []byte) siit.Packet {
	var (
		translated siit.Packet
		err        error
	)

	switch packet[0] >> 4 {
	case 4:
		translated, err = translator.TranslateIPv4(packet)
	case 6:
		translated, err = translator.TranslateIPv6(packet)
	default:
		return nil
	}

	var reply *siit.TranslationError
	if errors.As(err, &reply) {
		return reply.Reply
	}

	if err != nil {
		slog.Debug("dropping packet", "error", err)
	}

	return translated
}

// rateLimit allows max packets per second, or any number when max is 0. Only one goroutine may use it.
type rateLimit struct {
	max    int
	second time.Time
	count  int
}

// allow reports whether a packet at now fits in the limit.
func (limit *rateLimit) allow(now time.Time) bool {
	if limit.max == 0 {
		return true
	}

	if now.Sub(limit.second) >= time.Second {
		limit.second = now
		limit.count = 0
	}

	limit.count++

	return limit.count <= limit.max
}
