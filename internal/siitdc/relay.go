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

	// maxLoggedDropsPerSecond caps the dropped packets logged at info level, so a flood can't flood the logs.
	maxLoggedDropsPerSecond = 1
)

// relay translates the packets on a tun device. Both IP versions use the same device: the kernel routes the
// translated packet on. It is safe for concurrent use.
type relay struct {
	translator *siit.Translator

	// mapped are the IPv4 addresses of the servers. A packet from the internet never comes from one of them.
	mapped []netip.Prefix

	// prefix is where the IPv4 internet appears in IPv6. A server never sends from it.
	prefix netip.Prefix

	limit       rateLimit
	replies     rateLimit
	loggedDrops rateLimit

	stats stats
}

// newRelay returns a relay for the translator configuration, with at most maxPPS packets per second.
func newRelay(config siit.Config, maxPPS int) (*relay, error) {
	translator, err := siit.NewTranslator(config)
	if err != nil {
		return nil, err
	}

	relay := &relay{
		translator:  translator,
		prefix:      config.NAT64Prefix,
		limit:       rateLimit{max: maxPPS},
		replies:     rateLimit{max: maxRepliesPerSecond},
		loggedDrops: rateLimit{max: maxLoggedDropsPerSecond},
	}

	for _, entry := range config.EAMTable {
		relay.mapped = append(relay.mapped, entry.IPv4Prefix)
	}

	return relay, nil
}

// run reads packets from tun, translates them and writes them back, until tun is closed. It runs once for each
// queue of the tun device, at the same time.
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

		if n == 0 {
			continue
		}

		if !relay.limit.allow(time.Now()) {
			relay.stats.overMaxPPS.Add(1)

			continue
		}

		packet := relay.translate(buffer[:n])
		if len(packet) == 0 {
			continue
		}

		if _, err := tun.Write(packet); err != nil {
			relay.stats.writeErrors.Add(1)
		}
	}
}

// translate returns the translated packet, the ICMP error to send back, or nothing for a packet to drop. It
// drops faked sources that would turn into a server's own address, or into any IPv4 address the sender likes.
func (relay *relay) translate(input []byte) siit.Packet {
	var (
		packet     = siit.Packet(input)
		direction  direction
		translated siit.Packet
		err        error
	)

	switch packet.Version() {
	case 4:
		direction = ipv4ToIPv6

		if relay.isMapped(packet.Src()) {
			relay.stats.spoofed[direction].Add(1)

			return nil
		}

		translated, err = relay.translator.TranslateIPv4(packet)
	case 6:
		direction = ipv6ToIPv4

		if relay.prefix.Contains(packet.Src()) {
			relay.stats.spoofed[direction].Add(1)

			return nil
		}

		translated, err = relay.translator.TranslateIPv6(packet)
	default:
		relay.stats.dropped[unknownVersion].Add(1)

		return nil
	}

	var reply *siit.TranslationError
	if errors.As(err, &reply) {
		if !relay.replies.allow(time.Now()) {
			relay.stats.dropped[direction].Add(1)

			return nil
		}

		relay.stats.icmpErrors[direction].Add(1)

		return reply.Reply
	}

	if err != nil {
		relay.stats.dropped[direction].Add(1)
		relay.logDrop(err)

		return nil
	}

	relay.stats.translated[direction].Add(1)
	relay.stats.bytes[direction].Add(int64(len(input)))

	return translated
}

// logDrop logs why a packet was dropped. The RFCs ask to log two kinds, so those are logged at info level:
//   - UDP with a zero checksum (RFC 7915 Section 4.5, RFC 8200 Section 8.1: "IPv6 receivers must discard UDP
//     packets containing a zero checksum and should log the error."). The error names the addresses and ports.
//   - An IPv6 fragment followed by an extension header (RFC 7915 Section 5.1.1: "the packet SHOULD be dropped and
//     logged"), which go-siit reports as an unsupported protocol.
//
// Anyone can send those, so at most maxLoggedDropsPerSecond are logged, and the statistics count the rest. Other
// drops are only logged at debug level.
func (relay *relay) logDrop(err error) {
	if !errors.Is(err, siit.ErrZeroUDPChecksum) && !errors.Is(err, siit.ErrUnsupportedProtocol) {
		slog.Debug("dropping packet", "error", err)

		return
	}

	if relay.loggedDrops.allow(time.Now()) {
		slog.Info("dropping packet", "error", err)
	}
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
