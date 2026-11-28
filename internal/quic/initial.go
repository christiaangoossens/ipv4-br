package quic

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/binary"
	"fmt"

	"golang.org/x/crypto/cryptobyte"
)

// version holds what differs between QUIC versions for client Initial packets.
type version struct {
	initialType byte
	salt        []byte
	labelPrefix string
}

// versions are the versions whose Initial packets we can open: version 1 (RFC 9001 Section 5.2) and version 2
// (RFC 9369 Section 3).
var versions = map[uint32]version{
	0x00000001: {
		initialType: 0,
		salt:        []byte{0x38, 0x76, 0x2c, 0xf7, 0xf5, 0x59, 0x34, 0xb3, 0x4d, 0x17, 0x9a, 0xe6, 0xa4, 0xc8, 0x0c, 0xad, 0xcc, 0xbb, 0x7f, 0x0a},
		labelPrefix: "quic ",
	},
	0x6b3343cf: {
		initialType: 1,
		salt:        []byte{0x0d, 0xed, 0xe3, 0xde, 0xf7, 0x00, 0xa6, 0xdb, 0x81, 0x93, 0x81, 0xbe, 0x6e, 0x26, 0x9d, 0xcb, 0xf9, 0xbd, 0x2e, 0xd9},
		labelPrefix: "quicv2 ",
	},
}

// openInitial decrypts the client Initial packet at the start of datagram (RFC 9000 Section 17.2.2). It returns
// the packet's payload and the rest of the datagram, which can hold more packets.
func openInitial(datagram []byte) (payload, rest []byte, err error) {
	packet := cryptobyte.String(datagram)

	var (
		first                   uint8
		versionNumber           uint32
		destinationID, sourceID cryptobyte.String
		tokenLength, length     uint64
	)

	if !packet.ReadUint8(&first) || first&0x80 == 0 || !packet.ReadUint32(&versionNumber) {
		return nil, nil, fmt.Errorf("%w: not a long header packet", ErrInvalid)
	}

	version, ok := versions[versionNumber]
	if !ok {
		return nil, nil, fmt.Errorf("%w: unknown QUIC version %#x", ErrInvalid, versionNumber)
	}

	if (first>>4)&0x03 != version.initialType {
		return nil, nil, fmt.Errorf("%w: not an Initial packet", ErrInvalid)
	}

	if !packet.ReadUint8LengthPrefixed(&destinationID) || len(destinationID) > MaxConnectionIDLength ||
		!packet.ReadUint8LengthPrefixed(&sourceID) || len(sourceID) > MaxConnectionIDLength ||
		!readVarint(&packet, &tokenLength) || tokenLength > uint64(len(packet)) || !packet.Skip(int(tokenLength)) ||
		!readVarint(&packet, &length) || length > uint64(len(packet)) {
		return nil, nil, fmt.Errorf("%w: truncated Initial header", ErrInvalid)
	}

	packetNumberOffset := len(datagram) - len(packet)
	end := packetNumberOffset + int(length)

	payload, err = version.open(destinationID, datagram[:end], packetNumberOffset)
	if err != nil {
		return nil, nil, err
	}

	return payload, datagram[end:], nil
}

// open removes the header protection and the packet protection of a client Initial packet (RFC 9001 Sections
// 5.3 and 5.4), and returns its payload. It works on a copy, so packet stays as it was.
func (version version) open(destinationID, packet []byte, packetNumberOffset int) ([]byte, error) {
	aead, iv, headerKey := version.clientKeys(destinationID)

	sampleOffset := packetNumberOffset + 4
	if len(packet) < sampleOffset+aes.BlockSize {
		return nil, fmt.Errorf("%w: Initial packet too short to sample", ErrInvalid)
	}

	mask := make([]byte, aes.BlockSize)
	headerKey.Encrypt(mask, packet[sampleOffset:sampleOffset+aes.BlockSize])

	header := make([]byte, packetNumberOffset, packetNumberOffset+4)
	copy(header, packet)
	header[0] ^= mask[0] & 0x0f

	packetNumberLength := int(header[0]&0x03) + 1
	nonce := make([]byte, len(iv))
	copy(nonce, iv)

	for i := range packetNumberLength {
		header = append(header, packet[packetNumberOffset+i]^mask[1+i])
		nonce[len(nonce)-packetNumberLength+i] ^= header[packetNumberOffset+i]
	}

	// Packet numbers start at 0 (RFC 9000 Section 12.3), so in a client's first Initials the truncated packet
	// number is the whole packet number.
	payload, err := aead.Open(nil, nonce, packet[len(header):], header)
	if err != nil {
		return nil, fmt.Errorf("%w: Initial packet does not decrypt", ErrInvalid)
	}

	return payload, nil
}

// clientKeys derives the client's Initial packet protection from the Destination Connection ID (RFC 9001
// Section 5.2): the AEAD, its IV and the header protection key.
func (version version) clientKeys(destinationID []byte) (cipher.AEAD, []byte, cipher.Block) {
	initialSecret, err := hkdf.Extract(sha256.New, destinationID, version.salt)
	if err != nil {
		panic(err)
	}

	clientSecret := expandLabel(initialSecret, "client in", sha256.Size)

	block, err := aes.NewCipher(expandLabel(clientSecret, version.labelPrefix+"key", 16))
	if err != nil {
		panic(err)
	}

	aead, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}

	headerKey, err := aes.NewCipher(expandLabel(clientSecret, version.labelPrefix+"hp", 16))
	if err != nil {
		panic(err)
	}

	return aead, expandLabel(clientSecret, version.labelPrefix+"iv", 12), headerKey
}

// expandLabel is HKDF-Expand-Label from RFC 8446 Section 7.1, with an empty context.
func expandLabel(secret []byte, label string, length int) []byte {
	info := binary.BigEndian.AppendUint16(nil, uint16(length))
	info = append(info, byte(len("tls13 "+label)))
	info = append(info, "tls13 "+label...)
	info = append(info, 0)

	key, err := hkdf.Expand(sha256.New, secret, string(info), length)
	if err != nil {
		panic(err)
	}

	return key
}

// readVarint reads a QUIC variable-length integer (RFC 9000 Section 16).
func readVarint(data *cryptobyte.String, value *uint64) bool {
	var first uint8
	if !data.ReadUint8(&first) {
		return false
	}

	*value = uint64(first & 0x3f)

	for range 1<<(first>>6) - 1 {
		var next uint8
		if !data.ReadUint8(&next) {
			return false
		}

		*value = *value<<8 | uint64(next)
	}

	return true
}
