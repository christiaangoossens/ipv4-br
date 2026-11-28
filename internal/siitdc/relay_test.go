package siitdc

import (
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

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
	tun := &fakeTun{reads: [][]byte{
		udpPacket(t, client, server, 64),
		udpPacket(t, serverIPv6, clientIPv6, 64),
		{0x00, 0x01, 0x02},
	}}

	if err := newTestRelay(t, 0).run(tun); err != nil {
		t.Fatalf("relay: %v", err)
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
}

func TestRelayDropsFakedSources(t *testing.T) {
	tun := &fakeTun{reads: [][]byte{
		// From the internet, but from a server's own IPv4 address: it would arrive with the server's IPv6 address.
		udpPacket(t, server, server, 64),
		// From inside, but from the SIIT prefix: it would leave with any IPv4 source the sender likes.
		udpPacket(t, clientIPv6, clientIPv6, 64),
	}}

	if err := newTestRelay(t, 0).run(tun); err != nil {
		t.Fatalf("relay: %v", err)
	}

	if len(tun.writes) != 0 {
		t.Errorf("wrote %v, want nothing", tun.writes)
	}
}

func TestRelayRateLimit(t *testing.T) {
	tun := &fakeTun{reads: [][]byte{udpPacket(t, client, server, 64), udpPacket(t, client, server, 64)}}

	if err := newTestRelay(t, 1).run(tun); err != nil {
		t.Fatalf("relay: %v", err)
	}

	if len(tun.writes) != 1 {
		t.Errorf("wrote %d packets with a limit of 1 per second, want 1", len(tun.writes))
	}
}

func TestRateLimit(t *testing.T) {
	limit := rateLimit{max: 2}
	start := time.Now()

	first := limit.allow(start)
	second := limit.allow(start)
	third := limit.allow(start.Add(500 * time.Millisecond))

	if !first || !second || third {
		t.Errorf("with a limit of 2 per second, got %v, %v, %v for 3 packets", first, second, third)
	}

	if !limit.allow(start.Add(time.Second)) {
		t.Error("the limit did not start over after a second")
	}

	unlimited := rateLimit{}
	for range 100 {
		if !unlimited.allow(start) {
			t.Fatal("a limit of 0 refused a packet")
		}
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
