package siitdc

import (
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"time"

	"github.com/christiaangoossens/go-siit"
)

const (
	// maxPacketSize fits any packet a tun device hands out.
	maxPacketSize = 65535

	// maxRepliesPerSecond caps the ICMP errors the translator sends, so they can't be aimed at someone else with
	// faked packets.
	maxRepliesPerSecond = 1000
)

// relay translates the packets on a tun device. Both IP versions use the same device: the kernel routes the
// translated packet on.
type relay struct {
	translator *siit.Translator

	// mapped are the IPv4 addresses of the servers. A packet from the internet never comes from one of them.
	mapped []netip.Prefix

	// prefix is where the IPv4 internet appears in IPv6. A server never sends from it.
	prefix netip.Prefix

	limit   rateLimit
	replies rateLimit
}

// newRelay returns a relay for the translator configuration, with at most maxPPS packets per second.
func newRelay(config siit.Config, maxPPS int) (*relay, error) {
	translator, err := siit.NewTranslator(config)
	if err != nil {
		return nil, err
	}

	relay := &relay{
		translator: translator,
		prefix:     config.NAT64Prefix,
		limit:      rateLimit{max: maxPPS},
		replies:    rateLimit{max: maxRepliesPerSecond},
	}

	for _, entry := range config.EAMTable {
		relay.mapped = append(relay.mapped, entry.IPv4Prefix)
	}

	return relay, nil
}

// run reads packets from tun, translates them and writes them back, until tun is closed.
func (relay *relay) run(tun io.ReadWriter) error {
	buffer := make([]byte, maxPacketSize)

	for {
		n, err := tun.Read(buffer)
		if errors.Is(err, os.ErrClosed) {
			return nil
		}

		if err != nil {
			return err
		}

		if n == 0 || !relay.limit.allow(time.Now()) {
			continue
		}

		if packet := relay.translate(buffer[:n]); len(packet) > 0 {
			tun.Write(packet)
		}
	}
}

// translate returns the translated packet, the ICMP error to send back, or nothing for a packet to drop. It
// drops faked sources that would turn into a server's own address, or into any IPv4 address the sender likes.
func (relay *relay) translate(packet []byte) siit.Packet {
	var (
		translated siit.Packet
		err        error
	)

	switch packet := siit.Packet(packet); packet.Version() {
	case 4:
		if relay.isMapped(packet.Src()) {
			return nil
		}

		translated, err = relay.translator.TranslateIPv4(packet)
	case 6:
		if relay.prefix.Contains(packet.Src()) {
			return nil
		}

		translated, err = relay.translator.TranslateIPv6(packet)
	default:
		return nil
	}

	var reply *siit.TranslationError
	if errors.As(err, &reply) {
		if !relay.replies.allow(time.Now()) {
			return nil
		}

		return reply.Reply
	}

	if err != nil {
		slog.Debug("dropping packet", "error", err)
	}

	return translated
}

// isMapped reports whether address is the IPv4 address of a server.
func (relay *relay) isMapped(address netip.Addr) bool {
	for _, prefix := range relay.mapped {
		if prefix.Contains(address) {
			return true
		}
	}

	return false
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
