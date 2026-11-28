package wld

import (
	"encoding/binary"
	"fmt"
	"slices"
	"sort"

	"wordlawn/pkg/alphabet"
)

func init() {
	extraSectionBuilders = append(extraSectionBuilders, buildCSRSections)
	extraSectionParsers = append(extraSectionParsers, parseCSRSections)
}

type csr32 struct {
	data       []byte
	numKeys    int
	offsetsOff int
	valuesOff  int
}

type csr64 struct {
	data       []byte
	numKeys    int
	offsetsOff int
	valuesOff  int
}

type csrIndexes struct {
	alphaMasks []byte // N * 4 little-endian uint32
	bank       *csr32
	anag       *csr64
	diff       *csr64
}

type kv32 struct {
	key uint32
	id  WordID
}

type kv64 struct {
	key uint64
	id  WordID
}

func buildCSRSections(entries []preparedEntry, _ *[MaxWordLength + 2]uint32) ([]sectionSpec, error) {
	n := len(entries)
	alphaBytes := make([]byte, n*4)
	bankPairs := make([]kv32, n)
	anagPairs := make([]kv64, n)
	diffPairs := make([]kv64, n)

	for i, e := range entries {
		id := WordID(i)
		mask := alphabet.AlphaMask(e.canon)
		binary.LittleEndian.PutUint32(alphaBytes[i*4:i*4+4], mask)
		bankPairs[i] = kv32{key: mask, id: id}
		anagPairs[i] = kv64{key: alphabet.MultisetHashCanon(e.canon), id: id}
		diffPairs[i] = kv64{key: alphabet.DiffHash(e.canon), id: id}
	}

	return []sectionSpec{
		{id: SectionAlphaMasks, data: alphaBytes},
		{id: SectionBankCSR, data: encodeCSR32(bankPairs)},
		{id: SectionAnagCSR, data: encodeCSR64(anagPairs)},
		{id: SectionDiffCSR, data: encodeCSR64(diffPairs)},
	}, nil
}

func encodeCSR32(pairs []kv32) []byte {
	slices.SortFunc(pairs, func(a, b kv32) int {
		if a.key != b.key {
			if a.key < b.key {
				return -1
			}
			return 1
		}
		if a.id < b.id {
			return -1
		}
		if a.id > b.id {
			return 1
		}
		return 0
	})
	numKeys := 0
	for i := range pairs {
		if i == 0 || pairs[i].key != pairs[i-1].key {
			numKeys++
		}
	}
	keysOff := 8
	offsetsOff := keysOff + numKeys*4
	valuesOff := offsetsOff + (numKeys+1)*4
	out := make([]byte, valuesOff+len(pairs)*4)
	binary.LittleEndian.PutUint32(out[0:4], uint32(numKeys))
	binary.LittleEndian.PutUint32(out[4:8], uint32(len(pairs)))

	kIdx := 0
	for i, p := range pairs {
		if i == 0 || p.key != pairs[i-1].key {
			binary.LittleEndian.PutUint32(out[keysOff+kIdx*4:keysOff+kIdx*4+4], p.key)
			binary.LittleEndian.PutUint32(out[offsetsOff+kIdx*4:offsetsOff+kIdx*4+4], uint32(i))
			kIdx++
		}
		binary.LittleEndian.PutUint32(out[valuesOff+i*4:valuesOff+i*4+4], uint32(p.id))
	}
	binary.LittleEndian.PutUint32(out[offsetsOff+numKeys*4:offsetsOff+numKeys*4+4], uint32(len(pairs)))
	return out
}

func encodeCSR64(pairs []kv64) []byte {
	slices.SortFunc(pairs, func(a, b kv64) int {
		if a.key != b.key {
			if a.key < b.key {
				return -1
			}
			return 1
		}
		if a.id < b.id {
			return -1
		}
		if a.id > b.id {
			return 1
		}
		return 0
	})
	numKeys := 0
	for i := range pairs {
		if i == 0 || pairs[i].key != pairs[i-1].key {
			numKeys++
		}
	}
	keysOff := 8
	offsetsOff := keysOff + numKeys*8
	valuesOff := offsetsOff + (numKeys+1)*4
	out := make([]byte, valuesOff+len(pairs)*4)
	binary.LittleEndian.PutUint32(out[0:4], uint32(numKeys))
	binary.LittleEndian.PutUint32(out[4:8], uint32(len(pairs)))

	kIdx := 0
	for i, p := range pairs {
		if i == 0 || p.key != pairs[i-1].key {
			binary.LittleEndian.PutUint64(out[keysOff+kIdx*8:keysOff+kIdx*8+8], p.key)
			binary.LittleEndian.PutUint32(out[offsetsOff+kIdx*4:offsetsOff+kIdx*4+4], uint32(i))
			kIdx++
		}
		binary.LittleEndian.PutUint32(out[valuesOff+i*4:valuesOff+i*4+4], uint32(p.id))
	}
	binary.LittleEndian.PutUint32(out[offsetsOff+numKeys*4:offsetsOff+numKeys*4+4], uint32(len(pairs)))
	return out
}

func parseCSR32(sec []byte, wordCount uint32) (*csr32, error) {
	if len(sec) < 8 {
		return nil, fmt.Errorf("%w: csr32 header too short", ErrInvalidFormat)
	}
	numKeys := int(binary.LittleEndian.Uint32(sec[0:4]))
	numVals := int(binary.LittleEndian.Uint32(sec[4:8]))
	offsetsOff := 8 + numKeys*4
	valuesOff := offsetsOff + (numKeys+1)*4
	if numKeys < 0 || numVals < 0 || valuesOff+numVals*4 != len(sec) {
		return nil, fmt.Errorf("%w: csr32 size mismatch", ErrInvalidFormat)
	}
	var prev uint32
	for i := 0; i <= numKeys; i++ {
		off := binary.LittleEndian.Uint32(sec[offsetsOff+i*4 : offsetsOff+i*4+4])
		if off < prev || int(off) > numVals {
			return nil, fmt.Errorf("%w: csr32 invalid offset", ErrInvalidFormat)
		}
		prev = off
	}
	for i := 0; i < numVals; i++ {
		if binary.LittleEndian.Uint32(sec[valuesOff+i*4:valuesOff+i*4+4]) >= wordCount {
			return nil, fmt.Errorf("%w: csr32 wordID out of bounds", ErrInvalidFormat)
		}
	}
	return &csr32{data: sec, numKeys: numKeys, offsetsOff: offsetsOff, valuesOff: valuesOff}, nil
}

func parseCSR64(sec []byte, wordCount uint32) (*csr64, error) {
	if len(sec) < 8 {
		return nil, fmt.Errorf("%w: csr64 header too short", ErrInvalidFormat)
	}
	numKeys := int(binary.LittleEndian.Uint32(sec[0:4]))
	numVals := int(binary.LittleEndian.Uint32(sec[4:8]))
	offsetsOff := 8 + numKeys*8
	valuesOff := offsetsOff + (numKeys+1)*4
	if numKeys < 0 || numVals < 0 || valuesOff+numVals*4 != len(sec) {
		return nil, fmt.Errorf("%w: csr64 size mismatch", ErrInvalidFormat)
	}
	var prev uint32
	for i := 0; i <= numKeys; i++ {
		off := binary.LittleEndian.Uint32(sec[offsetsOff+i*4 : offsetsOff+i*4+4])
		if off < prev || int(off) > numVals {
			return nil, fmt.Errorf("%w: csr64 invalid offset", ErrInvalidFormat)
		}
		prev = off
	}
	for i := 0; i < numVals; i++ {
		if binary.LittleEndian.Uint32(sec[valuesOff+i*4:valuesOff+i*4+4]) >= wordCount {
			return nil, fmt.Errorf("%w: csr64 wordID out of bounds", ErrInvalidFormat)
		}
	}
	return &csr64{data: sec, numKeys: numKeys, offsetsOff: offsetsOff, valuesOff: valuesOff}, nil
}

func (c *csr32) lookup(key uint32, dst []WordID) []WordID {
	if c == nil || c.numKeys == 0 {
		return dst[:0]
	}
	idx := sort.Search(c.numKeys, func(i int) bool {
		return binary.LittleEndian.Uint32(c.data[8+i*4:8+i*4+4]) >= key
	})
	if idx >= c.numKeys || binary.LittleEndian.Uint32(c.data[8+idx*4:8+idx*4+4]) != key {
		return dst[:0]
	}
	start := binary.LittleEndian.Uint32(c.data[c.offsetsOff+idx*4 : c.offsetsOff+idx*4+4])
	end := binary.LittleEndian.Uint32(c.data[c.offsetsOff+(idx+1)*4 : c.offsetsOff+(idx+1)*4+4])
	out := dst[:0]
	for i := start; i < end; i++ {
		out = append(out, WordID(binary.LittleEndian.Uint32(c.data[c.valuesOff+int(i)*4:c.valuesOff+int(i)*4+4])))
	}
	return out
}

func (c *csr64) lookup(key uint64, dst []WordID) []WordID {
	if c == nil || c.numKeys == 0 {
		return dst[:0]
	}
	idx := sort.Search(c.numKeys, func(i int) bool {
		return binary.LittleEndian.Uint64(c.data[8+i*8:8+i*8+8]) >= key
	})
	if idx >= c.numKeys || binary.LittleEndian.Uint64(c.data[8+idx*8:8+idx*8+8]) != key {
		return dst[:0]
	}
	start := binary.LittleEndian.Uint32(c.data[c.offsetsOff+idx*4 : c.offsetsOff+idx*4+4])
	end := binary.LittleEndian.Uint32(c.data[c.offsetsOff+(idx+1)*4 : c.offsetsOff+(idx+1)*4+4])
	out := dst[:0]
	for i := start; i < end; i++ {
		out = append(out, WordID(binary.LittleEndian.Uint32(c.data[c.valuesOff+int(i)*4:c.valuesOff+int(i)*4+4])))
	}
	return out
}

func parseCSRSections(d *Dictionary, sections map[SectionID][]byte) error {
	idx := &csrIndexes{}
	if sec, ok := sections[SectionAlphaMasks]; ok && len(sec) > 0 {
		if uint64(len(sec)) != uint64(d.wordCount)*4 {
			return fmt.Errorf("%w: alphaMasks size mismatch", ErrInvalidFormat)
		}
		idx.alphaMasks = sec
	}
	if sec, ok := sections[SectionBankCSR]; ok && len(sec) > 0 {
		var err error
		if idx.bank, err = parseCSR32(sec, d.wordCount); err != nil {
			return fmt.Errorf("bankCSR: %w", err)
		}
	}
	if sec, ok := sections[SectionAnagCSR]; ok && len(sec) > 0 {
		var err error
		if idx.anag, err = parseCSR64(sec, d.wordCount); err != nil {
			return fmt.Errorf("anagCSR: %w", err)
		}
	}
	if sec, ok := sections[SectionDiffCSR]; ok && len(sec) > 0 {
		var err error
		if idx.diff, err = parseCSR64(sec, d.wordCount); err != nil {
			return fmt.Errorf("diffCSR: %w", err)
		}
	}
	d.extra[SectionAlphaMasks] = idx
	return nil
}

func (d *Dictionary) csr() *csrIndexes {
	if v, ok := d.extra[SectionAlphaMasks].(*csrIndexes); ok {
		return v
	}
	return nil
}

// AlphaMask returns the 26-bit distinct-letter mask of entry id in O(1).
func (d *Dictionary) AlphaMask(id WordID) uint32 {
	if idx := d.csr(); idx != nil && len(idx.alphaMasks) > 0 {
		p := int(id) * 4
		return binary.LittleEndian.Uint32(idx.alphaMasks[p : p+4])
	}
	return alphabet.AlphaMask(d.CanonBytes(id))
}

// LookupBank returns all WordIDs whose exact 26-bit distinct-letter bank equals mask.
func (d *Dictionary) LookupBank(mask uint32, dst []WordID) []WordID {
	idx := d.csr()
	if idx == nil || idx.bank == nil {
		return dst[:0]
	}
	return idx.bank.lookup(mask, dst)
}

// LookupAnagramCounts returns all WordIDs whose canonical letter multiset exactly equals counts.
func (d *Dictionary) LookupAnagramCounts(counts *[alphabet.NumLetters]uint8, dst []WordID) []WordID {
	idx := d.csr()
	if idx == nil || idx.anag == nil {
		return dst[:0]
	}
	h := alphabet.MultisetHash(counts)
	cands := idx.anag.lookup(h, dst[:0])
	// Verify exact letter counts to eliminate any theoretical 64-bit hash collision.
	out := cands[:0]
	for _, id := range cands {
		got := alphabet.LetterCounts(d.CanonBytes(id))
		if got == *counts {
			out = append(out, id)
		}
	}
	return out
}

// LookupAnagramCanon returns all WordIDs that are exact anagrams of canon.
func (d *Dictionary) LookupAnagramCanon(canon []byte, dst []WordID) []WordID {
	counts := alphabet.LetterCounts(canon)
	return d.LookupAnagramCounts(&counts, dst)
}

// LookupCaesarDiff returns all WordIDs that are Caesar shifts (including shift 0) of canon.
func (d *Dictionary) LookupCaesarDiff(canon []byte, dst []WordID) []WordID {
	idx := d.csr()
	if idx == nil || idx.diff == nil || len(canon) == 0 {
		return dst[:0]
	}
	h := alphabet.DiffHash(canon)
	cands := idx.diff.lookup(h, dst[:0])
	out := cands[:0]
	for _, id := range cands {
		w := d.CanonBytes(id)
		if len(w) != len(canon) {
			continue
		}
		shift := (int(w[0]) - int(canon[0]) + alphabet.NumLetters) % alphabet.NumLetters
		match := true
		for i := 1; i < len(canon); i++ {
			if (int(canon[i])+shift)%alphabet.NumLetters != int(w[i]) {
				match = false
				break
			}
		}
		if match {
			out = append(out, id)
		}
	}
	return out
}
