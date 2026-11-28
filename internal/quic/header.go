// Package quic reads what a proxy needs from QUIC packets: the ClientHello in a client's first packets, and the
// connection IDs in packet headers.
package quic

import (
	"bytes"
	"encoding/binary"
)

const (
	// MinInitialSize is the smallest datagram a client may send its first Initial packet in (RFC 9000 Section
	// 14.1).
	MinInitialSize = 1200

	// MaxConnectionIDLength is the longest connection ID in QUIC versions 1 and 2 (RFC 9000 Section 17.2).
	MaxConnectionIDLength = 20
)

// IsLongHeader reports whether packet starts with a long header (RFC 8999 Section 5).
func IsLongHeader(packet []byte) bool {
	return len(packet) > 0 && packet[0]&0x80 != 0
}

// SourceConnectionID returns the Source Connection ID of a long header packet, or nil. In a packet from the
// server, it is the connection ID the client sends to from then on. Its place is the same in every QUIC version
// (RFC 8999 Section 5.1). A Version Negotiation packet doesn't count: its ID is copied from the client's packet
// (RFC 8999 Section 6).
func SourceConnectionID(packet []byte) []byte {
	if len(packet) < 6 || !IsLongHeader(packet) || binary.BigEndian.Uint32(packet[1:5]) == 0 {
		return nil
	}

	lengthOffset := 6 + int(packet[5])
	if len(packet) <= lengthOffset {
		return nil
	}

	length := int(packet[lengthOffset])
	if length == 0 || length > MaxConnectionIDLength || len(packet) < lengthOffset+1+length {
		return nil
	}

	return packet[lengthOffset+1 : lengthOffset+1+length]
}

// HasDestinationID reports whether packet is sent to the connection ID id. A short header doesn't say how long
// its connection ID is (RFC 8999 Section 5.2), so for those it checks that the header starts with id.
func HasDestinationID(packet, id []byte) bool {
	if IsLongHeader(packet) {
		return len(packet) >= 6 && len(packet) >= 6+int(packet[5]) && bytes.Equal(packet[6:6+int(packet[5])], id)
	}

	return len(packet) > 1 && bytes.HasPrefix(packet[1:], id)
}
