package clienthello

import (
	"fmt"

	"golang.org/x/crypto/cryptobyte"
)

// IsDTLSHandshake reports whether datagram starts with a DTLS handshake record, as a client's first datagram does.
func IsDTLSHandshake(datagram []byte) bool {
	return len(datagram) > 0 && datagram[0] == recordTypeHandshake
}

// DTLSHello collects the ClientHello from a client's first DTLS datagrams. A ClientHello can be split into
// fragments, over several records and datagrams (RFC 6347 Section 4.2.3, the same in RFC 9147 for DTLS 1.3).
type DTLSHello struct {
	fragments Fragments
	length    int
}

// Add reads the records in a datagram from the client. Once the whole ClientHello is in, it returns its server
// name and true. The server name is empty when the client sent none.
func (hello *DTLSHello) Add(datagram []byte) (string, bool, error) {
	records := cryptobyte.String(datagram)
	found := false

	// Other records can follow the ClientHello in the same datagram, such as encrypted early data in DTLS 1.3.
	for IsDTLSHandshake(records) {
		var (
			epoch  uint16
			record cryptobyte.String
		)

		// The record header from RFC 6347 Section 4.1: type, version, epoch, sequence number and length.
		if !records.Skip(3) || !records.ReadUint16(&epoch) || !records.Skip(6) || !records.ReadUint16LengthPrefixed(&record) {
			return "", false, fmt.Errorf("%w: truncated DTLS record", ErrInvalid)
		}

		// Records in a later epoch are encrypted.
		if epoch != 0 {
			break
		}

		if err := hello.addFragments(record); err != nil {
			return "", false, err
		}

		found = true
	}

	if !found {
		return "", false, fmt.Errorf("%w: no plaintext DTLS handshake record", ErrInvalid)
	}

	body := hello.fragments.Bytes()
	if len(body) < hello.length || hello.length == 0 {
		return "", false, nil
	}

	serverName, err := parse(body[:hello.length], true)

	return serverName, err == nil, err
}

// addFragments reads the handshake fragments in a record (RFC 6347 Section 4.2.2).
func (hello *DTLSHello) addFragments(record cryptobyte.String) error {
	for !record.Empty() {
		var (
			messageType                    uint8
			length, offset, fragmentLength uint32
			data                           []byte
		)

		// Type, length, message sequence, fragment offset and fragment length.
		if !record.ReadUint8(&messageType) || !record.ReadUint24(&length) || !record.Skip(2) ||
			!record.ReadUint24(&offset) || !record.ReadUint24(&fragmentLength) || !record.ReadBytes(&data, int(fragmentLength)) {
			return fmt.Errorf("%w: truncated DTLS handshake fragment", ErrInvalid)
		}

		if messageType != handshakeTypeClientHello {
			return fmt.Errorf("%w: handshake type %d", ErrInvalid, messageType)
		}

		if length > maxClientHelloLength || offset+fragmentLength > length || (hello.length != 0 && int(length) != hello.length) {
			return fmt.Errorf("%w: DTLS fragment doesn't fit its ClientHello", ErrInvalid)
		}

		hello.length = int(length)
		hello.fragments.Add(int(offset), data)
	}

	return nil
}
