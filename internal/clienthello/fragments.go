package clienthello

import (
	"cmp"
	"slices"
)

// Fragments puts a ClientHello back together from pieces that can arrive in any order, overlap or repeat, as
// they do over UDP.
type Fragments struct {
	pieces []piece
}

// piece is data at its offset in the ClientHello.
type piece struct {
	offset int
	data   []byte
}

// Add adds data at offset.
func (fragments *Fragments) Add(offset int, data []byte) {
	fragments.pieces = append(fragments.pieces, piece{offset, data})
}

// Bytes returns the ClientHello from its start up to the first gap.
func (fragments *Fragments) Bytes() []byte {
	slices.SortStableFunc(fragments.pieces, func(a, b piece) int { return cmp.Compare(a.offset, b.offset) })

	var message []byte

	for _, piece := range fragments.pieces {
		if piece.offset > len(message) {
			break
		}

		if end := piece.offset + len(piece.data); end > len(message) {
			message = append(message, piece.data[len(message)-piece.offset:]...)
		}
	}

	return message
}
