package clienthello

import (
	"fmt"
	"io"
)

// Record and handshake framing from RFC 8446 Sections 4 and 5.1.
const (
	recordTypeHandshake      = 22
	handshakeTypeClientHello = 1
	recordHeaderLength       = 5
	handshakeHeaderLength    = 4
	maxRecordLength          = 1 << 14
	maxClientHelloLength     = 1 << 14
)

// MaxHandshakeLength is the size of the longest ClientHello we accept, with its handshake header.
const MaxHandshakeLength = handshakeHeaderLength + maxClientHelloLength

// ReadServerName reads TLS records from r until it has a whole ClientHello, and returns its server name. It
// reads exactly the records it needs, so everything after them is still unread.
func ReadServerName(r io.Reader) (string, error) {
	var message []byte

	for {
		fragment, err := readHandshakeRecord(r)
		if err != nil {
			return "", err
		}

		message = append(message, fragment...)

		serverName, complete, err := ParseHandshake(message)
		if err != nil || complete {
			return serverName, err
		}
	}
}

// ParseHandshake returns the server name once message holds a whole ClientHello handshake message (RFC 8446
// Section 4), and false while it needs more.
func ParseHandshake(message []byte) (string, bool, error) {
	if len(message) < handshakeHeaderLength {
		return "", false, nil
	}

	if message[0] != handshakeTypeClientHello {
		return "", false, fmt.Errorf("%w: handshake type %d", ErrInvalid, message[0])
	}

	length := int(message[1])<<16 | int(message[2])<<8 | int(message[3])
	if length > maxClientHelloLength {
		return "", false, fmt.Errorf("%w: %d bytes is too long", ErrInvalid, length)
	}

	if len(message) < handshakeHeaderLength+length {
		return "", false, nil
	}

	serverName, err := parse(message[handshakeHeaderLength:handshakeHeaderLength+length], false)

	return serverName, err == nil, err
}

// readHandshakeRecord reads one TLS record (RFC 8446 Section 5.1) and returns its fragment.
func readHandshakeRecord(r io.Reader) ([]byte, error) {
	header := make([]byte, recordHeaderLength)
	if _, err := io.ReadFull(r, header); err != nil {
		return nil, err
	}

	if header[0] != recordTypeHandshake {
		return nil, fmt.Errorf("%w: record type %d", ErrInvalid, header[0])
	}

	length := int(header[3])<<8 | int(header[4])
	if length == 0 || length > maxRecordLength {
		return nil, fmt.Errorf("%w: record of %d bytes", ErrInvalid, length)
	}

	fragment := make([]byte, length)
	if _, err := io.ReadFull(r, fragment); err != nil {
		return nil, err
	}

	return fragment, nil
}
