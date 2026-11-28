package quic_test

import (
	"testing"

	"github.com/christiaangoossens/ipv4-br/internal/quic"
	"github.com/christiaangoossens/ipv4-br/internal/quic/quictest"
)

func FuzzHello(f *testing.F) {
	f.Add(quictest.RFC9001ClientInitial)
	f.Add(quictest.RFCCryptoFrame)

	// The fuzzer can't get past the encryption, so its input is used both as a datagram and as the payload of a
	// valid Initial packet.
	f.Fuzz(func(t *testing.T, input []byte) {
		var hello quic.Hello

		hello.Add(input)
		hello.Add(initialWith(input))
	})
}
