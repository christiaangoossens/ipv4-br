package quictest

import (
	"bytes"
	"testing"

	"github.com/christiaangoossens/ipv4-br/internal/quic"
)

func TestInitialMatchesRFCSamples(t *testing.T) {
	payload := append(bytes.Clone(RFCCryptoFrame), make([]byte, 1162-len(RFCCryptoFrame))...)

	for version, want := range map[uint32][]byte{
		Version1: RFC9001ClientInitial,
		Version2: RFC9369ClientInitial,
	} {
		packet := Initial(version, RFCDestinationID, 2, payload)
		if !bytes.Equal(packet, want) {
			t.Errorf("version %#x: the packet differs from the RFC sample", version)
		}
	}
}

func TestInitialsFillDatagrams(t *testing.T) {
	hello := ClientHello("www.example.com")

	packets := Initials(Version1, RFCDestinationID, hello, 100)
	if len(packets) < 2 {
		t.Fatalf("got %d packets for a %d-byte hello, want at least 2", len(packets), len(hello))
	}

	for i, packet := range packets {
		if len(packet) != quic.MinInitialSize {
			t.Errorf("packet %d is %d bytes, want %d", i, len(packet), quic.MinInitialSize)
		}
	}
}
