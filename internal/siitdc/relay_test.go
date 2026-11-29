package siitdc

import (
	"bytes"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strings"
	"testing"

	"github.com/christiaangoossens/go-siit"
	"github.com/google/gopacket"
	"github.com/google/gopacket/layers"
)

var (
	client = netip.MustParseAddr("192.0.2.1")
	server = netip.MustParseAddr("198.51.100.10")

	// serverIPv6 is the server's real address, and clientIPv6 the client as the server sees it.
	serverIPv6 = netip.MustParseAddr("2001:db8::1")
	clientIPv6 = netip.MustParseAddr("64:ff9b:1:6449:6:1000:c000:201")
)

// fakeTun hands out packets to read, and keeps the packets written to it.
type fakeTun struct {
	reads  [][]byte
	writes []siit.Packet
}

func (tun *fakeTun) Read(buffer []byte) (int, error) {
	if len(tun.reads) == 0 {
		return 0, os.ErrClosed
	}

	n := copy(buffer, tun.reads[0])
	tun.reads = tun.reads[1:]

	return n, nil
}

func (tun *fakeTun) Write(packet []byte) (int, error) {
	tun.writes = append(tun.writes, siit.Packet(packet))

	return len(packet), nil
}

// newTestRelay returns a relay that maps server to serverIPv6, with at most maxPPS packets per second.
func newTestRelay(t *testing.T, maxPPS int) *relay {
	t.Helper()

	relay, err := newRelay(siit.Config{
		NAT64Prefix:       netip.MustParsePrefix("64:ff9b:1:6449:6:1000::/96"),
		IPv4RouterAddress: netip.MustParseAddr("198.51.100.1"),
		EAMTable:          siit.EAMTable{{IPv4Prefix: netip.PrefixFrom(server, 32), IPv6Prefix: netip.PrefixFrom(serverIPv6, 128)}},
	}, maxPPS)
	if err != nil {
		t.Fatal(err)
	}

	return relay
}

func TestRelayTranslatesBothWays(t *testing.T) {
	ipv4Packet := udpPacket(t, client, server, 64)
	tun := &fakeTun{reads: [][]byte{
		ipv4Packet,
		udpPacket(t, serverIPv6, clientIPv6, 64),
		{0x00, 0x01, 0x02},
	}}

	relay := newTestRelay(t, 0)

	if err := relay.run(tun); err != nil {
		t.Fatalf("relay: %v", err)
	}

	translated := &relay.stats.translated
	if translated[ipv4ToIPv6].Load() != 1 || translated[ipv6ToIPv4].Load() != 1 || relay.stats.dropped[unknownVersion].Load() != 1 {
		t.Errorf("counted %d and %d translated and %d dropped, want 1, 1 and 1", translated[ipv4ToIPv6].Load(), translated[ipv6ToIPv4].Load(), relay.stats.dropped.total())
	}

	if bytes := relay.stats.bytes[ipv4ToIPv6].Load(); bytes != int64(len(ipv4Packet)) {
		t.Errorf("counted %d bytes from IPv4, want %d", bytes, len(ipv4Packet))
	}

	if len(tun.writes) != 2 {
		t.Fatalf("wrote %d packets, want 2", len(tun.writes))
	}

	if tun.writes[0].Src() != clientIPv6 || tun.writes[0].Dst() != serverIPv6 {
		t.Errorf("IPv4 packet became %v -> %v", tun.writes[0].Src(), tun.writes[0].Dst())
	}

	if tun.writes[1].Src() != server || tun.writes[1].Dst() != client {
		t.Errorf("IPv6 packet became %v -> %v", tun.writes[1].Src(), tun.writes[1].Dst())
	}
}

func TestRelayAnswersWithICMPErrors(t *testing.T) {
	// A packet whose TTL runs out in the translator gets a Time Exceeded back, to its sender.
	tun := &fakeTun{reads: [][]byte{udpPacket(t, client, server, 1), udpPacket(t, client, server, 1)}}

	relay := newTestRelay(t, 0)
	relay.replies.max = 1

	if err := relay.run(tun); err != nil {
		t.Fatalf("relay: %v", err)
	}

	// The second error is over the limit of 1 per second.
	if len(tun.writes) != 1 || tun.writes[0].Version() != 4 || tun.writes[0].Dst() != client {
		t.Errorf("got %v, want one ICMP error to %v", tun.writes, client)
	}

	if relay.stats.icmpErrors[ipv4ToIPv6].Load() != 1 || relay.stats.dropped[ipv4ToIPv6].Load() != 1 {
		t.Errorf("counted %d ICMP errors and %d dropped, want 1 and 1", relay.stats.icmpErrors.total(), relay.stats.dropped.total())
	}
}

func TestRelayDropsFakedSources(t *testing.T) {
	tun := &fakeTun{reads: [][]byte{
		// From the internet, but from a server's own IPv4 address: it would arrive with the server's IPv6 address.
		udpPacket(t, server, server, 64),
		// From inside, but from the SIIT prefix: it would leave with any IPv4 source the sender likes.
		udpPacket(t, clientIPv6, clientIPv6, 64),
	}}

	relay := newTestRelay(t, 0)

	if err := relay.run(tun); err != nil {
		t.Fatalf("relay: %v", err)
	}

	if len(tun.writes) != 0 {
		t.Errorf("wrote %v, want nothing", tun.writes)
	}

	if relay.stats.spoofed[ipv4ToIPv6].Load() != 1 || relay.stats.spoofed[ipv6ToIPv4].Load() != 1 {
		t.Errorf("counted %d spoofed packets, want 1 in each direction", relay.stats.spoofed.total())
	}
}

func TestRelayDropsUnmappedSources(t *testing.T) {
	// An IPv6 host without a mapping has no IPv4 address to leave with, so it can't reach the IPv4 internet.
	tun := &fakeTun{reads: [][]byte{udpPacket(t, netip.MustParseAddr("2001:db8::2"), clientIPv6, 64)}}

	relay := newTestRelay(t, 0)

	if err := relay.run(tun); err != nil {
		t.Fatalf("relay: %v", err)
	}

	if len(tun.writes) != 0 {
		t.Errorf("wrote %v, want nothing", tun.writes)
	}

	if relay.stats.dropped[ipv6ToIPv4].Load() != 1 {
		t.Errorf("counted %d dropped packets, want 1 from IPv6", relay.stats.dropped.total())
	}
}

func TestRelayLogsZeroChecksums(t *testing.T) {
	var logs bytes.Buffer

	defaultLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(defaultLogger) })

	// IPv6 forbids a UDP checksum of zero. The checksum is at byte 6 of the UDP header, after the 40-byte IPv6 header.
	packet := udpPacket(t, serverIPv6, clientIPv6, 64)
	packet[46], packet[47] = 0, 0

	// Only the first one fits in the limit of one logged drop per second.
	tun := &fakeTun{reads: [][]byte{packet, packet}}

	relay := newTestRelay(t, 0)

	if err := relay.run(tun); err != nil {
		t.Fatalf("relay: %v", err)
	}

	if relay.stats.dropped[ipv6ToIPv4].Load() != 2 {
		t.Errorf("counted %d dropped packets, want 2", relay.stats.dropped.total())
	}

	if lines := strings.Count(logs.String(), "UDP checksum is zero"); lines != 1 {
		t.Errorf("logged %d zero checksums, want 1:\n%s", lines, logs.String())
	}
}

func TestRelayRateLimit(t *testing.T) {
	tun := &fakeTun{reads: [][]byte{udpPacket(t, client, server, 64), udpPacket(t, client, server, 64)}}

	relay := newTestRelay(t, 1)

	if err := relay.run(tun); err != nil {
		t.Fatalf("relay: %v", err)
	}

	if len(tun.writes) != 1 {
		t.Errorf("wrote %d packets with a limit of 1 per second, want 1", len(tun.writes))
	}

	if relay.stats.overMaxPPS.Load() != 1 {
		t.Errorf("counted %d packets over max_pps, want 1", relay.stats.overMaxPPS.Load())
	}
}

// udpPacket returns a UDP packet from source to destination with hopLimit, as IPv4 or IPv6.
func udpPacket(t *testing.T, source, destination netip.Addr, hopLimit uint8) []byte {
	t.Helper()

	udp := &layers.UDP{SrcPort: 50000, DstPort: 53}

	var network gopacket.SerializableLayer

	if source.Is4() {
		ip := &layers.IPv4{Version: 4, TTL: hopLimit, Protocol: layers.IPProtocolUDP, SrcIP: net.IP(source.AsSlice()), DstIP: net.IP(destination.AsSlice())}
		udp.SetNetworkLayerForChecksum(ip)
		network = ip
	} else {
		ip := &layers.IPv6{Version: 6, HopLimit: hopLimit, NextHeader: layers.IPProtocolUDP, SrcIP: net.IP(source.AsSlice()), DstIP: net.IP(destination.AsSlice())}
		udp.SetNetworkLayerForChecksum(ip)
		network = ip
	}

	buffer := gopacket.NewSerializeBuffer()
	options := gopacket.SerializeOptions{FixLengths: true, ComputeChecksums: true}

	if err := gopacket.SerializeLayers(buffer, options, network, udp, gopacket.Payload("ping")); err != nil {
		t.Fatal(err)
	}

	return buffer.Bytes()
}
