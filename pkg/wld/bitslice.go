package wld

import (
	"encoding/binary"
	"fmt"
	"math/bits"

	"wordlawn/pkg/alphabet"
)

// MaxBitSliceLength is the maximum word length L indexed in SectionPosBits.
const MaxBitSliceLength = 32

const (
	allLettersMask = (uint32(1) << alphabet.NumLetters) - 1
	posBitsHdrSize = 4 + (MaxBitSliceLength+1)*8
)

func init() {
	extraSectionBuilders = append(extraSectionBuilders, buildPosBitsSection)
	extraSectionParsers = append(extraSectionParsers, parsePosBitsSection)
}

type posBitsEntry struct {
	byteOff      uint32
	wordsPerMask uint32
}

type posBitsSection struct {
	data    []byte
	lengths [MaxBitSliceLength + 1]posBitsEntry
}

func buildPosBitsSection(entries []preparedEntry, bucketOffsets *[MaxWordLength + 2]uint32) ([]sectionSpec, error) {
	var hdr [MaxBitSliceLength + 1]posBitsEntry
	totalPayload := uint64(0)
	for L := 1; L <= MaxBitSliceLength; L++ {
		n := bucketOffsets[L+1] - bucketOffsets[L]
		if n == 0 {
			continue
		}
		wpm := (n + 63) / 64
		hdr[L] = posBitsEntry{
			byteOff:      uint32(totalPayload),
			wordsPerMask: wpm,
		}
		totalPayload += uint64(L) * alphabet.NumLetters * uint64(wpm) * 8
	}

	out := make([]byte, posBitsHdrSize+int(totalPayload))
	binary.LittleEndian.PutUint32(out[0:4], MaxBitSliceLength)
	for L := 0; L <= MaxBitSliceLength; L++ {
		p := 4 + L*8
		binary.LittleEndian.PutUint32(out[p:p+4], hdr[L].byteOff)
		binary.LittleEndian.PutUint32(out[p+4:p+8], hdr[L].wordsPerMask)
	}

	payload := out[posBitsHdrSize:]
	for L := 1; L <= MaxBitSliceLength; L++ {
		wpm := hdr[L].wordsPerMask
		if wpm == 0 {
			continue
		}
		start := bucketOffsets[L]
		end := bucketOffsets[L+1]
		base := hdr[L].byteOff
		for id := start; id < end; id++ {
			rel := id - start
			wordIdx := rel >> 6
			bit := uint64(1) << (rel & 63)
			canon := entries[id].canon
			for pos := 0; pos < L; pos++ {
				c := canon[pos]
				off := base + (uint32(pos)*alphabet.NumLetters+uint32(c))*wpm*8 + wordIdx*8
				v := binary.LittleEndian.Uint64(payload[off : off+8])
				binary.LittleEndian.PutUint64(payload[off:off+8], v|bit)
			}
		}
	}

	return []sectionSpec{{id: SectionPosBits, data: out}}, nil
}

func parsePosBitsSection(d *Dictionary, sections map[SectionID][]byte) error {
	sec, ok := sections[SectionPosBits]
	if !ok || len(sec) == 0 {
		return nil
	}
	if len(sec) < posBitsHdrSize {
		return fmt.Errorf("%w: posbits header too short", ErrInvalidFormat)
	}
	maxL := binary.LittleEndian.Uint32(sec[0:4])
	if maxL != MaxBitSliceLength {
		return fmt.Errorf("%w: unsupported posbits max length %d", ErrInvalidFormat, maxL)
	}
	payloadLen := uint64(len(sec) - posBitsHdrSize)
	ps := &posBitsSection{data: sec}
	for L := 1; L <= MaxBitSliceLength; L++ {
		p := 4 + L*8
		bOff := binary.LittleEndian.Uint32(sec[p : p+4])
		wpm := binary.LittleEndian.Uint32(sec[p+4 : p+8])
		ps.lengths[L] = posBitsEntry{byteOff: bOff, wordsPerMask: wpm}
		if wpm == 0 {
			continue
		}
		wantWPM := (d.BucketCount(L) + 63) / 64
		if wpm != wantWPM {
			return fmt.Errorf("%w: posbits length %d wordsPerMask=%d != %d", ErrInvalidFormat, L, wpm, wantWPM)
		}
		need := uint64(L) * alphabet.NumLetters * uint64(wpm) * 8
		if uint64(bOff)+need > payloadLen {
			return fmt.Errorf("%w: posbits length %d exceeds section size", ErrInvalidFormat, L)
		}
	}
	d.extra[SectionPosBits] = ps
	return nil
}

func (d *Dictionary) posBits() *posBitsSection {
	if v, ok := d.extra[SectionPosBits].(*posBitsSection); ok {
		return v
	}
	return nil
}

// HasPosBits reports whether bit-sliced position masks are available for canonical length L.
func (d *Dictionary) HasPosBits(length int) bool {
	ps := d.posBits()
	return ps != nil && length >= 1 && length <= MaxBitSliceLength && ps.lengths[length].wordsPerMask > 0
}

// EvalPosMasks intersects the 26-bit allowed letter masks posAllowed[0..L-1] against SectionPosBits
// into dst (growing dst if needed), returning the bitset slice and total number of matching entries.
// Any position with mask == 0x3FFFFFF (all 26 letters allowed) is skipped.
func (d *Dictionary) EvalPosMasks(length int, posAllowed []uint32, dst []uint64) ([]uint64, int) {
	ps := d.posBits()
	if ps == nil || length < 1 || length > MaxBitSliceLength || len(posAllowed) != length {
		return nil, 0
	}
	entry := ps.lengths[length]
	wpm := int(entry.wordsPerMask)
	if wpm == 0 {
		return nil, 0
	}

	if cap(dst) < wpm {
		dst = make([]uint64, wpm)
	} else {
		dst = dst[:wpm]
	}

	n := d.BucketCount(length)
	for i := range dst {
		dst[i] = ^uint64(0)
	}
	if rem := n & 63; rem != 0 {
		dst[wpm-1] = (uint64(1) << rem) - 1
	}

	payload := ps.data[posBitsHdrSize:]
	base := int(entry.byteOff)
	stride := wpm * 8

	for pos := 0; pos < length; pos++ {
		allowed := posAllowed[pos] & allLettersMask
		if allowed == allLettersMask {
			continue
		}
		if allowed == 0 {
			clear(dst)
			return dst, 0
		}
		posBase := base + pos*alphabet.NumLetters*stride

		if bits.OnesCount32(allowed) == 1 {
			c := bits.TrailingZeros32(allowed)
			off := posBase + c*stride
			anySet := false
			for w := 0; w < wpm; w++ {
				v := dst[w] & binary.LittleEndian.Uint64(payload[off+w*8:off+w*8+8])
				dst[w] = v
				if v != 0 {
					anySet = true
				}
			}
			if !anySet {
				return dst, 0
			}
			continue
		}

		// Multiple allowed letters at pos: OR their slices into each word and AND with dst.
		anySet := false
		for w := 0; w < wpm; w++ {
			if dst[w] == 0 {
				continue
			}
			var combined uint64
			m := allowed
			for m != 0 {
				c := bits.TrailingZeros32(m)
				off := posBase + c*stride + w*8
				combined |= binary.LittleEndian.Uint64(payload[off : off+8])
				m &= m - 1
			}
			v := dst[w] & combined
			dst[w] = v
			if v != 0 {
				anySet = true
			}
		}
		if !anySet {
			return dst, 0
		}
	}

	count := 0
	for _, word := range dst {
		count += bits.OnesCount64(word)
	}
	return dst, count
}

// ForEachBitSetID invokes fn for each WordID whose bit is set in bitset for length L.
func (d *Dictionary) ForEachBitSetID(length int, bitset []uint64, fn func(WordID) bool) {
	start, end := d.BucketRange(length)
	for wi, word := range bitset {
		for word != 0 {
			bit := bits.TrailingZeros64(word)
			id := start + WordID(wi*64+bit)
			if id >= end {
				return
			}
			if !fn(id) {
				return
			}
			word &= word - 1
		}
	}
}
