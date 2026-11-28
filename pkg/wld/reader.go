package wld

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"wordlawn/internal/mmap"
	"wordlawn/pkg/alphabet"
)

// sectionParserHook lets index modules parse optional WLD1 sections during Open.
type sectionParserHook func(d *Dictionary, sections map[SectionID][]byte) error

var extraSectionParsers []sectionParserHook

// Dictionary is an immutable, concurrency-safe handle to a mapped WLD1 dictionary.
// Multiple goroutines may read concurrently without locking; callers must ensure
// all readers finish before calling Close.
type Dictionary struct {
	region *mmap.Region
	path   string
	name   string

	version       uint16
	maxWordLength int
	wordCount     uint32
	headerFlags   HeaderFlags
	description   string

	bucketOffsets [MaxWordLength + 2]uint32
	wordMeta      []byte
	canonArena    []byte
	displayArena  []byte
	defs          *defsSection

	// Extension slots populated by index modules (DAFSA, bit-slices, CSR).
	extra map[SectionID]any
}

// Open maps a .wld dictionary file from disk read-only and validates its header and sections.
func Open(path string) (*Dictionary, error) {
	reg, err := mmap.Open(path)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	d, err := openRegion(reg, path, name)
	if err != nil {
		_ = reg.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return d, nil
}

// OpenBytes opens an in-memory WLD1 byte slice as a Dictionary.
func OpenBytes(data []byte, name string) (*Dictionary, error) {
	return openRegion(mmap.FromBytes(data), "", name)
}

func openRegion(reg *mmap.Region, path, name string) (*Dictionary, error) {
	raw := reg.Bytes()
	if len(raw) < headerSize {
		return nil, fmt.Errorf("%w: file too small (%d bytes)", ErrInvalidFormat, len(raw))
	}
	if string(raw[0:4]) != Magic {
		return nil, ErrInvalidMagic
	}
	version := binary.LittleEndian.Uint16(raw[4:6])
	if version != FormatVersion {
		return nil, fmt.Errorf("%w: unsupported version %d", ErrInvalidFormat, version)
	}
	maxLen := int(binary.LittleEndian.Uint16(raw[6:8]))
	if maxLen > MaxWordLength {
		return nil, fmt.Errorf("%w: max word length %d exceeds %d", ErrInvalidFormat, maxLen, MaxWordLength)
	}
	wordCount := binary.LittleEndian.Uint32(raw[8:12])
	secCount := binary.LittleEndian.Uint32(raw[12:16])
	hFlags := HeaderFlags(binary.LittleEndian.Uint32(raw[16:20]))
	descOff := uint64(binary.LittleEndian.Uint32(raw[20:24]))
	descLen := uint64(binary.LittleEndian.Uint32(raw[24:28]))

	dirEnd := uint64(headerSize) + uint64(secCount)*sectionEntrySize
	if dirEnd > uint64(len(raw)) || descOff+descLen > uint64(len(raw)) {
		return nil, fmt.Errorf("%w: directory or description exceeds file bounds", ErrInvalidFormat)
	}

	sections := make(map[SectionID][]byte, secCount)
	for i := uint32(0); i < secCount; i++ {
		p := headerSize + int(i)*sectionEntrySize
		id := SectionID(binary.LittleEndian.Uint32(raw[p : p+4]))
		off := binary.LittleEndian.Uint64(raw[p+8 : p+16])
		byteLen := binary.LittleEndian.Uint64(raw[p+16 : p+24])
		if off > uint64(len(raw)) || byteLen > uint64(len(raw))-off {
			return nil, fmt.Errorf("%w: section %d out of bounds", ErrInvalidFormat, id)
		}
		sections[id] = raw[off : off+byteLen]
	}

	d := &Dictionary{
		region:        reg,
		path:          path,
		name:          name,
		version:       version,
		maxWordLength: maxLen,
		wordCount:     wordCount,
		headerFlags:   hFlags,
		description:   string(raw[descOff : descOff+descLen]),
		extra:         make(map[SectionID]any),
	}

	bSec, ok := sections[SectionBucketOffsets]
	if !ok || len(bSec) != (MaxWordLength+2)*4 {
		return nil, fmt.Errorf("%w: missing or invalid bucket offsets section", ErrInvalidFormat)
	}
	var prev uint32
	for i := range d.bucketOffsets {
		v := binary.LittleEndian.Uint32(bSec[i*4 : i*4+4])
		if v < prev || v > wordCount {
			return nil, fmt.Errorf("%w: non-monotonic bucket offset at %d", ErrInvalidFormat, i)
		}
		d.bucketOffsets[i] = v
		prev = v
	}
	if d.bucketOffsets[MaxWordLength+1] != wordCount {
		return nil, fmt.Errorf("%w: final bucket offset %d != wordCount %d", ErrInvalidFormat, d.bucketOffsets[MaxWordLength+1], wordCount)
	}

	metaSec, ok := sections[SectionWordMeta]
	if !ok || uint64(len(metaSec)) != uint64(wordCount)*wordMetaSize {
		return nil, fmt.Errorf("%w: missing or invalid word metadata section", ErrInvalidFormat)
	}
	canonSec, ok := sections[SectionCanonArena]
	if !ok {
		return nil, fmt.Errorf("%w: missing canonical arena section", ErrInvalidFormat)
	}
	dispSec, ok := sections[SectionDisplayArena]
	if !ok {
		return nil, fmt.Errorf("%w: missing display arena section", ErrInvalidFormat)
	}

	d.wordMeta = metaSec
	d.canonArena = canonSec
	d.displayArena = dispSec

	// Validate per-word arena offsets once on load so hot-path reads cannot panic on corrupt files.
	for i := uint32(0); i < wordCount; i++ {
		p := int(i) * wordMetaSize
		cOff := uint64(binary.LittleEndian.Uint32(metaSec[p : p+4]))
		dOff := binary.LittleEndian.Uint32(metaSec[p+4 : p+8])
		cLen := uint64(metaSec[p+11])
		if cLen == 0 || cLen > MaxWordLength || cOff+cLen > uint64(len(canonSec)) {
			return nil, fmt.Errorf("%w: word %d canonical span out of bounds", ErrInvalidFormat, i)
		}
		if dOff != noDisplayOffset {
			if uint64(dOff)+2 > uint64(len(dispSec)) {
				return nil, fmt.Errorf("%w: word %d display header out of bounds", ErrInvalidFormat, i)
			}
			dLen := uint64(binary.LittleEndian.Uint16(dispSec[dOff : dOff+2]))
			if uint64(dOff)+2+dLen > uint64(len(dispSec)) {
				return nil, fmt.Errorf("%w: word %d display payload out of bounds", ErrInvalidFormat, i)
			}
		}
	}

	if defSec, ok := sections[SectionDefinitions]; ok && len(defSec) > 0 {
		parsedDefs, err := parseDefsSection(defSec)
		if err != nil {
			return nil, err
		}
		d.defs = parsedDefs
	}

	for _, parser := range extraSectionParsers {
		if err := parser(d, sections); err != nil {
			return nil, err
		}
	}

	return d, nil
}

// Close unmaps the underlying file region.
func (d *Dictionary) Close() error {
	if d == nil || d.region == nil {
		return nil
	}
	return d.region.Close()
}

// Path returns the filesystem path this dictionary was opened from (empty for in-memory instances).
func (d *Dictionary) Path() string { return d.path }

// Name returns the dictionary's display name (derived from filename or passed to OpenBytes).
func (d *Dictionary) Name() string { return d.name }

// Description returns the dictionary description stored in the WLD1 header.
func (d *Dictionary) Description() string { return d.description }

// FileSize returns the byte size of the mapped .wld file.
func (d *Dictionary) FileSize() int64 {
	if d == nil || d.region == nil {
		return 0
	}
	return int64(d.region.Len())
}

// WordCount returns the total number of entries in the dictionary.
func (d *Dictionary) WordCount() uint32 { return d.wordCount }

// MaxWordLength returns the longest populated canonical word length.
func (d *Dictionary) MaxWordLength() int { return d.maxWordLength }

// HasFrequencies reports whether entries carry non-default corpus frequency weights.
func (d *Dictionary) HasFrequencies() bool { return d.headerFlags&HeaderFlagHasFreqs != 0 }

// HasDefinitions reports whether the dictionary embeds local definitions.
func (d *Dictionary) HasDefinitions() bool { return d.defs != nil && d.defs.numLinks > 0 }

// BucketRange returns the half-open WordID range [start, end) of all entries with canonical length L.
func (d *Dictionary) BucketRange(length int) (start, end WordID) {
	if length < 1 || length > MaxWordLength {
		return 0, 0
	}
	return WordID(d.bucketOffsets[length]), WordID(d.bucketOffsets[length+1])
}

// BucketCount returns the number of entries of canonical length L.
func (d *Dictionary) BucketCount(length int) uint32 {
	start, end := d.BucketRange(length)
	return uint32(end - start)
}

// CanonBytes returns a zero-allocation read-only slice of canonical letter indices (0..25) for id.
func (d *Dictionary) CanonBytes(id WordID) []byte {
	p := int(id) * wordMetaSize
	cOff := binary.LittleEndian.Uint32(d.wordMeta[p : p+4])
	cLen := uint32(d.wordMeta[p+11])
	return d.canonArena[cOff : cOff+cLen]
}

// CanonLen returns the canonical letter count of id.
func (d *Dictionary) CanonLen(id WordID) int {
	return int(d.wordMeta[int(id)*wordMetaSize+11])
}

// LogFreq returns the quantized frequency score (1..65535) of id.
func (d *Dictionary) LogFreq(id WordID) uint16 {
	p := int(id) * wordMetaSize
	return binary.LittleEndian.Uint16(d.wordMeta[p+8 : p+10])
}

// EntryFlags returns the surface category & metadata flags of id.
func (d *Dictionary) EntryFlags(id WordID) alphabet.EntryFlags {
	return alphabet.EntryFlags(d.wordMeta[int(id)*wordMetaSize+10])
}

func (d *Dictionary) rawDisplayPayload(id WordID) ([]byte, bool) {
	p := int(id) * wordMetaSize
	dOff := binary.LittleEndian.Uint32(d.wordMeta[p+4 : p+8])
	if dOff == noDisplayOffset {
		return nil, false
	}
	dLen := uint32(binary.LittleEndian.Uint16(d.displayArena[dOff : dOff+2]))
	return d.displayArena[dOff+2 : dOff+2+dLen], true
}

// DisplayString returns the UTF-8 display headword (excluding any inline annotation) for id.
func (d *Dictionary) DisplayString(id WordID) string {
	if raw, ok := d.rawDisplayPayload(id); ok {
		if nl := bytes.IndexByte(raw, '\n'); nl >= 0 {
			return string(raw[:nl])
		}
		return string(raw)
	}
	return alphabet.CanonToASCII(d.CanonBytes(id))
}

// Annotation returns the optional inline annotation stored for id ("" if none).
func (d *Dictionary) Annotation(id WordID) string {
	if raw, ok := d.rawDisplayPayload(id); ok {
		if nl := bytes.IndexByte(raw, '\n'); nl >= 0 {
			return string(raw[nl+1:])
		}
	}
	return ""
}

// LookupRange returns the contiguous WordID range [start, end) of all entries whose canonical bytes
// equal canon, ordered by descending LogFreq. Returns (0, 0) if absent.
func (d *Dictionary) LookupRange(canon []byte) (start, end WordID) {
	L := len(canon)
	bStart, bEnd := d.BucketRange(L)
	n := int(bEnd - bStart)
	if n == 0 {
		return 0, 0
	}
	lo := sort.Search(n, func(i int) bool {
		return bytes.Compare(d.CanonBytes(bStart+WordID(i)), canon) >= 0
	})
	if lo >= n || !bytes.Equal(d.CanonBytes(bStart+WordID(lo)), canon) {
		return 0, 0
	}
	hi := lo + 1
	for hi < n && bytes.Equal(d.CanonBytes(bStart+WordID(hi)), canon) {
		hi++
	}
	return bStart + WordID(lo), bStart + WordID(hi)
}

// LookupWord returns the highest-frequency WordID matching canon, or (0, false) if not found.
func (d *Dictionary) LookupWord(canon []byte) (WordID, bool) {
	start, end := d.LookupRange(canon)
	if start == end {
		return 0, false
	}
	return start, true
}

// Definitions returns all local definitions attached to id (nil if none).
func (d *Dictionary) Definitions(id WordID) ([]DefinitionRecord, error) {
	if d.defs == nil || d.EntryFlags(id)&alphabet.FlagHasDef == 0 {
		return nil, nil
	}
	return d.defs.lookup(id)
}
