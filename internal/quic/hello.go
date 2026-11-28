package quic

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/christiaangoossens/ipv4-br/internal/clienthello"
	"golang.org/x/crypto/cryptobyte"
)

// ErrInvalid means the input is not a well-formed client Initial packet.
var ErrInvalid = errors.New("invalid QUIC Initial")

// Frame types allowed in Initial packets (RFC 9000 Sections 12.4 and 17.2.2), except CONNECTION_CLOSE: a client
// that closes the connection has nothing left to proxy.
const (
	framePadding    = 0x00
	framePing       = 0x01
	frameACK        = 0x02
	frameACKWithECN = 0x03
	frameCrypto     = 0x06
)

// Hello collects the ClientHello from a client's Initial packets. The ClientHello is sent in CRYPTO frames,
// which can be spread over several packets and arrive in any order.
type Hello struct {
	frames []cryptoFrame
}

// cryptoFrame is the data of one CRYPTO frame (RFC 9000 Section 19.6), at its offset in the ClientHello.
type cryptoFrame struct {
	offset int
	data   []byte
}

// Add reads the Initial packets in a datagram from the client. Once the whole ClientHello is in, it returns its
// server name and true. The server name is empty when the client sent none.
func (hello *Hello) Add(datagram []byte) (string, bool, error) {
	if len(datagram) < MinInitialSize {
		return "", false, fmt.Errorf("%w: a datagram with an Initial needs at least %d bytes", ErrInvalid, MinInitialSize)
	}

	payload, rest, err := openInitial(datagram)
	if err != nil {
		return "", false, err
	}

	// More Initials can follow in the same datagram. Other packets, such as 0-RTT, end the loop.
	for {
		if err := hello.addFrames(payload); err != nil {
			return "", false, err
		}

		if payload, rest, err = openInitial(rest); err != nil {
			break
		}
	}

	return clienthello.ParseHandshake(hello.stream())
}

// addFrames keeps the CRYPTO frames in an Initial packet's payload, and skips the other frames.
func (hello *Hello) addFrames(payload []byte) error {
	frames := cryptobyte.String(payload)

	for !frames.Empty() {
		var frameType uint64
		if !readVarint(&frames, &frameType) {
			return fmt.Errorf("%w: truncated frame", ErrInvalid)
		}

		var ok bool

		switch frameType {
		case framePadding, framePing:
			ok = true
		case frameACK, frameACKWithECN:
			ok = skipACK(&frames, frameType == frameACKWithECN)
		case frameCrypto:
			ok = hello.addCrypto(&frames)
		default:
			return fmt.Errorf("%w: frame type %#x in an Initial packet", ErrInvalid, frameType)
		}

		if !ok {
			return fmt.Errorf("%w: malformed frame of type %#x", ErrInvalid, frameType)
		}
	}

	return nil
}

// addCrypto reads a CRYPTO frame after its type. Data past the longest ClientHello we accept is malformed.
func (hello *Hello) addCrypto(frames *cryptobyte.String) bool {
	var (
		offset, length uint64
		data           []byte
	)

	if !readVarint(frames, &offset) || !readVarint(frames, &length) ||
		offset+length > clienthello.MaxHandshakeLength || !frames.ReadBytes(&data, int(length)) {
		return false
	}

	hello.frames = append(hello.frames, cryptoFrame{offset: int(offset), data: data})

	return true
}

// stream returns the start of the ClientHello: the CRYPTO data from offset 0 up to the first gap.
func (hello *Hello) stream() []byte {
	slices.SortStableFunc(hello.frames, func(a, b cryptoFrame) int { return cmp.Compare(a.offset, b.offset) })

	var stream []byte

	for _, frame := range hello.frames {
		if frame.offset > len(stream) {
			break
		}

		if end := frame.offset + len(frame.data); end > len(stream) {
			stream = append(stream, frame.data[len(stream)-frame.offset:]...)
		}
	}

	return stream
}

// skipACK skips an ACK frame after its type (RFC 9000 Section 19.3).
func skipACK(frames *cryptobyte.String, withECN bool) bool {
	var rangeCount uint64

	// Largest Acknowledged and ACK Delay, then the ACK Range Count and the First ACK Range.
	if !skipVarints(frames, 2) || !readVarint(frames, &rangeCount) || !skipVarints(frames, 1) {
		return false
	}

	// Each ACK Range is a Gap and a length. The count can't be more than the bytes left.
	if rangeCount > uint64(len(*frames)) || !skipVarints(frames, 2*int(rangeCount)) {
		return false
	}

	if withECN {
		return skipVarints(frames, 3)
	}

	return true
}

// skipVarints skips count variable-length integers.
func skipVarints(data *cryptobyte.String, count int) bool {
	var value uint64

	for range count {
		if !readVarint(data, &value) {
			return false
		}
	}

	return true
}
