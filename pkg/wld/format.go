// Package wld implements the Wordlawn (.wld) immutable mmap-ready multi-index dictionary format.
package wld

import (
	"errors"

	"wordlawn/pkg/alphabet"
)

const (
	// Magic is the 4-byte ASCII signature at offset 0 of every WLD1 file.
	Magic = "WLD1"
	// FormatVersion is the binary schema revision of WLD1.
	FormatVersion uint16 = 1
	// MaxWordLength is the maximum canonical word length supported in .wld files.
	MaxWordLength = alphabet.MaxWordLength

	headerSize       = 64
	sectionEntrySize = 24
	wordMetaSize     = 12
	sectionAlign     = 64
	noDisplayOffset  = ^uint32(0)
)

// HeaderFlags describe optional capabilities present in a .wld dictionary.
type HeaderFlags uint32

const (
	HeaderFlagHasFreqs HeaderFlags = 1 << iota // Entries carry non-default corpus frequency weights
	HeaderFlagHasDefs                          // SectionDefinitions is present
)

// SectionID identifies typed, 64-byte-aligned sections inside a WLD1 file.
type SectionID uint32

const (
	SectionBucketOffsets SectionID = 1
	SectionWordMeta      SectionID = 2
	SectionCanonArena    SectionID = 3
	SectionDisplayArena  SectionID = 4
	SectionDefinitions   SectionID = 5
	SectionForwardDAFSA  SectionID = 6
	SectionReverseDAFSA  SectionID = 7
	SectionPosBits       SectionID = 8
	SectionAlphaMasks    SectionID = 9
	SectionBankCSR       SectionID = 10
	SectionAnagCSR       SectionID = 11
	SectionDiffCSR       SectionID = 12
)

// WordID uniquely identifies a dictionary entry in [0, WordCount).
// IDs are ordered by (canonLen, canonBytes, -logFreq, display) so every length L forms a contiguous range.
type WordID uint32

// DefFormat indicates how a definition text payload should be rendered.
type DefFormat uint8

const (
	DefFormatPlain DefFormat = 0
	DefFormatRTF   DefFormat = 1
)

// DefinitionRecord is a decoded definition associated with a dictionary entry.
type DefinitionRecord struct {
	Qualifier string
	Text      string
	Format    DefFormat
}

// EntryInput describes one input word/phrase fed to the .wld builder.
type EntryInput struct {
	Display     string
	Annotation  string
	LogFreq     uint16
	Definitions []DefinitionRecord
}

// BuildOptions controls .wld compilation.
type BuildOptions struct {
	Description string
	MinLen      int
	MaxLen      int
	HasFreqs    bool
}

var (
	// ErrInvalidMagic indicates the file does not start with "WLD1".
	ErrInvalidMagic = errors.New("wld: invalid magic header (expected WLD1)")
	// ErrInvalidFormat indicates a corrupt, truncated, or unsupported .wld container.
	ErrInvalidFormat = errors.New("wld: invalid or corrupt dictionary format")
)

type sectionSpec struct {
	id   SectionID
	data []byte
}

func alignUp(n, align uint64) uint64 {
	return (n + align - 1) &^ (align - 1)
}
