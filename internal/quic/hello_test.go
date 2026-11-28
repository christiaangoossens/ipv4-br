package quic_test

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/christiaangoossens/ipv4-br/internal/clienthello"
	"github.com/christiaangoossens/ipv4-br/internal/quic"
	"github.com/christiaangoossens/ipv4-br/internal/quic/quictest"
)

// destinationID is a random-looking Destination Connection ID of the minimum 8 bytes.
var destinationID = []byte{1, 2, 3, 4, 5, 6, 7, 8}

func TestHelloRFCSamples(t *testing.T) {
	for name, packet := range map[string][]byte{
		"RFC 9001": quictest.RFC9001ClientInitial,
		"RFC 9369": quictest.RFC9369ClientInitial,
	} {
		var hello quic.Hello

		serverName, done, err := hello.Add(packet)
		if err != nil || !done || serverName != "example.com" {
			t.Errorf("%s: got %q, %v, %v, want example.com", name, serverName, done, err)
		}
	}
}

// TestHelloRealClients reads the first datagrams of one connection from real clients to www.example.com, one
// hex line each, captured with a UDP socket.
func TestHelloRealClients(t *testing.T) {
	files, _ := filepath.Glob("testdata/*-initials.hex")
	if len(files) == 0 {
		t.Fatal("no captured clients in testdata")
	}

	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}

		var (
			hello      quic.Hello
			serverName string
			done       bool
		)

		for line := range strings.FieldsSeq(string(data)) {
			datagram, err := hex.DecodeString(line)
			if err != nil {
				t.Fatalf("%s: %v", file, err)
			}

			if serverName, done, err = hello.Add(datagram); err != nil {
				t.Fatalf("%s: %v", file, err)
			}
		}

		if !done || serverName != "www.example.com" {
			t.Errorf("%s: got %q, %v, want www.example.com", file, serverName, done)
		}
	}
}

func TestHelloAcrossPackets(t *testing.T) {
	for _, chunk := range []int{1, 13, 100} {
		packets := quictest.Initials(quictest.Version1, destinationID, quictest.ClientHello("www.example.com"), chunk)

		for name, order := range map[string][][]byte{
			"in order":  packets,
			"reordered": slices.Concat(packets[1:], packets[:1]),
		} {
			var hello quic.Hello

			for i, packet := range order {
				serverName, done, err := hello.Add(packet)
				if err != nil {
					t.Fatalf("%s in chunks of %d: packet %d: %v", name, chunk, i, err)
				}

				last := i == len(order)-1
				if done != last || (last && serverName != "www.example.com") {
					t.Errorf("%s in chunks of %d: packet %d: got %q, %v", name, chunk, i, serverName, done)
				}
			}
		}
	}
}

func TestHelloRetransmissions(t *testing.T) {
	// A client that resends a lost Initial sends the same data again, possibly split differently. The overlap
	// covers the server name, so a mistake there changes the name.
	clientHello := quictest.ClientHello("www.example.com")
	packets := quictest.Initials(quictest.Version1, destinationID, clientHello, 40)
	overlapping := initialWith(quictest.Crypto(20, clientHello[20:80]))
	inside := initialWith(quictest.Crypto(5, clientHello[5:15]))

	var (
		hello      quic.Hello
		serverName string
		done       bool
		err        error
	)

	for _, packet := range slices.Concat([][]byte{packets[0], packets[0], inside, overlapping}, packets[1:]) {
		if serverName, done, err = hello.Add(packet); err != nil {
			t.Fatal(err)
		}
	}

	if !done || serverName != "www.example.com" {
		t.Errorf("got %q, %v, want www.example.com", serverName, done)
	}
}

func TestHelloWithToken(t *testing.T) {
	// A returning visitor sends the token the server gave it in an earlier connection.
	payload := quictest.Pad(destinationID, quictest.Crypto(0, quictest.ClientHello("www.example.com")))
	packet := quictest.InitialWithToken(quictest.Version1, destinationID, []byte("token from the server"), 0, payload)

	var hello quic.Hello

	serverName, done, err := hello.Add(packet)
	if err != nil || !done || serverName != "www.example.com" {
		t.Errorf("got %q, %v, %v, want www.example.com", serverName, done, err)
	}
}

func TestHelloSkipsACKs(t *testing.T) {
	// The 0x10 bytes would be a frame not allowed in an Initial, if the ACK frames weren't skipped whole.
	ack := []byte{0x02, 0x05, 0x00, 0x01, 0x00, 0x10, 0x10}
	ackWithECN := []byte{0x03, 0x05, 0x00, 0x00, 0x00, 0x10, 0x10, 0x10}
	crypto := quictest.Crypto(0, quictest.ClientHello("www.example.com"))

	var hello quic.Hello

	serverName, done, err := hello.Add(initialWith(slices.Concat(ack, ackWithECN, crypto)))
	if err != nil || !done || serverName != "www.example.com" {
		t.Errorf("got %q, %v, %v, want www.example.com", serverName, done, err)
	}
}

func TestHelloShuffledFrames(t *testing.T) {
	// Like Chrome: CRYPTO frames out of order within one packet, with a PING frame between them.
	clientHello := quictest.ClientHello("www.example.com")

	payload := slices.Concat(
		quictest.Crypto(100, clientHello[100:]),
		[]byte{0x01},
		quictest.Crypto(0, clientHello[:100]),
	)

	var hello quic.Hello

	serverName, done, err := hello.Add(quictest.Initial(quictest.Version2, destinationID, 0, quictest.Pad(destinationID, payload)))
	if err != nil || !done || serverName != "www.example.com" {
		t.Errorf("got %q, %v, %v, want www.example.com", serverName, done, err)
	}
}

func TestHelloWithoutServerName(t *testing.T) {
	var hello quic.Hello

	serverName, done, err := hello.Add(quictest.Initials(quictest.Version1, destinationID, quictest.ClientHello(""), 2000)[0])
	if err != nil || !done || serverName != "" {
		t.Errorf("got %q, %v, %v, want no server name", serverName, done, err)
	}
}

func TestHelloCoalesced(t *testing.T) {
	// A client may send 0-RTT data in the same datagram, after its Initial.
	packet := slices.Concat(quictest.RFC9001ClientInitial, []byte{0xd0, 0, 0, 0, 1, 0, 0, 1, 0})

	var hello quic.Hello

	serverName, done, err := hello.Add(packet)
	if err != nil || !done || serverName != "example.com" {
		t.Errorf("got %q, %v, %v, want example.com", serverName, done, err)
	}
}

func TestHelloLimitsCoalescedInitials(t *testing.T) {
	clientHello := quictest.ClientHello("www.example.com")
	chunk := len(clientHello)/5 + 1

	// The ClientHello in 5 small Initials in one datagram: the last one is padded to make the datagram big enough.
	var datagram []byte

	for i := range 5 {
		data := clientHello[i*chunk : min((i+1)*chunk, len(clientHello))]
		payload := quictest.Crypto(i*chunk, data)

		if i == 4 {
			payload = quictest.Pad(destinationID, payload)
		}

		datagram = append(datagram, quictest.Initial(quictest.Version1, destinationID, uint32(i), payload)...)
	}

	var hello quic.Hello

	if _, done, err := hello.Add(datagram); err != nil || done {
		t.Errorf("got done %v, %v: the fifth Initial in a datagram should be ignored", done, err)
	}

	// An Initial to another connection ID is ignored too, so the ClientHello in it doesn't count.
	otherID := []byte{9, 9, 9, 9, 9, 9, 9, 9}
	first := quictest.Initial(quictest.Version1, destinationID, 0, quictest.Crypto(0, []byte{}))
	other := quictest.Initial(quictest.Version1, otherID, 0, quictest.Pad(otherID, quictest.Crypto(0, clientHello)))

	var otherHello quic.Hello

	if _, done, err := otherHello.Add(slices.Concat(first, other)); err != nil || done {
		t.Errorf("got done %v, %v: an Initial to another connection ID should be ignored", done, err)
	}
}

func TestHelloRejects(t *testing.T) {
	sample := quictest.RFC9001ClientInitial

	tampered := slices.Clone(sample)
	tampered[len(tampered)-1] ^= 1

	unknownVersion := slices.Clone(sample)
	unknownVersion[4] = 2

	handshake := slices.Clone(sample)
	handshake[0] = 0xe0

	notClientHello := slices.Clone(quictest.RFCCryptoFrame)
	notClientHello[4] = 2

	tooLong := quictest.Crypto(clienthello.MaxHandshakeLength, []byte{1})

	stream := slices.Concat([]byte{0x08, 0}, quictest.RFCCryptoFrame)

	// The Token Length is at byte 15 of the sample, the 2-byte Length right after it. Neither is protected.
	tokenPastEnd := slices.Clone(sample)
	tokenPastEnd[15], tokenPastEnd[16] = 0x7f, 0xff

	lengthPastEnd := slices.Clone(sample)
	lengthPastEnd[16], lengthPastEnd[17] = 0x7f, 0xff

	longID := make([]byte, 21)
	idOver20 := quictest.Initial(quictest.Version1, longID, 0, quictest.Pad(longID, quictest.RFCCryptoFrame))

	for name, datagram := range map[string][]byte{
		"empty":                {},
		"short header":         slices.Concat([]byte{0x40}, sample[1:]),
		"datagram under 1200":  sample[:1199],
		"tampered":             tampered,
		"unknown version":      unknownVersion,
		"handshake packet":     handshake,
		"token past the end":   tokenPastEnd,
		"length past the end":  lengthPastEnd,
		"destination ID of 21": idOver20,
		"not a ClientHello":    initialWith(notClientHello),
		"hello too long":       initialWith(tooLong),
		"frame not in Initial": initialWith(stream),
	} {
		var hello quic.Hello

		if _, _, err := hello.Add(datagram); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// initialWith returns a padded version 1 Initial with payload.
func initialWith(payload []byte) []byte {
	return quictest.Initial(quictest.Version1, destinationID, 0, quictest.Pad(destinationID, payload))
}
