package wld

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"

	"wordlawn/internal/fsutil"
	"wordlawn/pkg/alphabet"
)

type preparedEntry struct {
	canon      []byte
	display    string
	annotation string
	logFreq    uint16
	flags      alphabet.EntryFlags
	defs       []DefinitionRecord
}

// sectionBuilderHook allows index builders (DAFSA, bit-slices, CSR) to append optional
// sections to a WLD1 image once prepared entries have been assigned final dense WordIDs.
type sectionBuilderHook func(entries []preparedEntry, bucketOffsets *[MaxWordLength + 2]uint32) ([]sectionSpec, error)

var extraSectionBuilders []sectionBuilderHook

// BuildBytes compiles entries into an in-memory WLD1 binary dictionary image.
func BuildBytes(entries []EntryInput, opts BuildOptions) ([]byte, error) {
	minLen := opts.MinLen
	if minLen <= 0 {
		minLen = 1
	}
	maxLen := opts.MaxLen
	if maxLen <= 0 || maxLen > MaxWordLength {
		maxLen = MaxWordLength
	}
	if minLen > maxLen {
		return nil, fmt.Errorf("wld: invalid length range [%d, %d]", minLen, maxLen)
	}

	// Deduplicate identical display strings while preserving highest frequency and merging definitions.
	byDisplay := make(map[string]int, len(entries))
	prepared := make([]preparedEntry, 0, len(entries))
	var canonScratch [MaxWordLength * 2]byte

	for _, in := range entries {
		disp := strings.TrimSpace(in.Display)
		if disp == "" {
			continue
		}
		canonSlice, flags := alphabet.FoldString(disp, canonScratch[:0])
		L := len(canonSlice)
		if L < minLen || L > maxLen {
			continue
		}
		freq := in.LogFreq
		if freq == 0 {
			freq = alphabet.DefaultLogFreq
		}
		annot := strings.TrimSpace(in.Annotation)
		if annot != "" {
			flags |= alphabet.FlagNonASCII
		}
		if len(in.Definitions) > 0 {
			flags |= alphabet.FlagHasDef
		}

		if existingIdx, ok := byDisplay[disp]; ok {
			pe := &prepared[existingIdx]
			if freq > pe.logFreq {
				pe.logFreq = freq
			}
			if pe.annotation == "" && annot != "" {
				pe.annotation = annot
				pe.flags |= alphabet.FlagNonASCII
			}
			if len(in.Definitions) > 0 {
				pe.defs = append(pe.defs, in.Definitions...)
				pe.flags |= alphabet.FlagHasDef
			}
			continue
		}

		canonCopy := make([]byte, L)
		copy(canonCopy, canonSlice)
		var defsCopy []DefinitionRecord
		if len(in.Definitions) > 0 {
			defsCopy = append([]DefinitionRecord(nil), in.Definitions...)
		}
		byDisplay[disp] = len(prepared)
		prepared = append(prepared, preparedEntry{
			canon:      canonCopy,
			display:    disp,
			annotation: annot,
			logFreq:    freq,
			flags:      flags,
			defs:       defsCopy,
		})
	}

	// Order by (canonLen, canonBytes, -logFreq, display) so length buckets and canonical keys are contiguous.
	slices.SortFunc(prepared, func(a, b preparedEntry) int {
		if len(a.canon) != len(b.canon) {
			if len(a.canon) < len(b.canon) {
				return -1
			}
			return 1
		}
		if c := bytes.Compare(a.canon, b.canon); c != 0 {
			return c
		}
		if a.logFreq != b.logFreq {
			if a.logFreq > b.logFreq {
				return -1
			}
			return 1
		}
		return strings.Compare(a.display, b.display)
	})

	var bucketOffsets [MaxWordLength + 2]uint32
	actualMaxLen := 0
	for _, pe := range prepared {
		if len(pe.canon) > actualMaxLen {
			actualMaxLen = len(pe.canon)
		}
		bucketOffsets[len(pe.canon)+1]++
	}
	for l := 1; l <= MaxWordLength+1; l++ {
		bucketOffsets[l] += bucketOffsets[l-1]
	}

	// Encode core sections: bucket offsets, word metadata, canonical arena, display arena.
	bucketBytes := make([]byte, (MaxWordLength+2)*4)
	for i, off := range bucketOffsets {
		binary.LittleEndian.PutUint32(bucketBytes[i*4:i*4+4], off)
	}

	metaBytes := make([]byte, len(prepared)*wordMetaSize)
	var canonArena bytes.Buffer
	var displayArena bytes.Buffer
	var links []defLink
	var uniqueDefs []DefinitionRecord
	defToIdx := make(map[defKey]uint32)

	for i, pe := range prepared {
		wid := WordID(i)
		canonOff := uint32(canonArena.Len())
		canonArena.Write(pe.canon)

		dispOff := noDisplayOffset
		if pe.flags&alphabet.FlagNonASCII != 0 || pe.annotation != "" {
			dispOff = uint32(displayArena.Len())
			payload := pe.display
			if pe.annotation != "" {
				payload = pe.display + "\n" + pe.annotation
			}
			if len(payload) > 0xFFFF {
				payload = payload[:0xFFFF]
			}
			var lb [2]byte
			binary.LittleEndian.PutUint16(lb[:], uint16(len(payload)))
			displayArena.Write(lb[:])
			displayArena.WriteString(payload)
		}

		p := i * wordMetaSize
		binary.LittleEndian.PutUint32(metaBytes[p:p+4], canonOff)
		binary.LittleEndian.PutUint32(metaBytes[p+4:p+8], dispOff)
		binary.LittleEndian.PutUint16(metaBytes[p+8:p+10], pe.logFreq)
		metaBytes[p+10] = byte(pe.flags)
		metaBytes[p+11] = byte(len(pe.canon))

		if len(pe.defs) > 0 {
			seenForWord := make(map[uint32]bool, len(pe.defs))
			for _, d := range pe.defs {
				key := defKey{format: d.Format, qualifier: d.Qualifier, text: d.Text}
				idx, ok := defToIdx[key]
				if !ok {
					idx = uint32(len(uniqueDefs))
					defToIdx[key] = idx
					uniqueDefs = append(uniqueDefs, d)
				}
				if !seenForWord[idx] {
					seenForWord[idx] = true
					links = append(links, defLink{wordID: wid, defIdx: idx})
				}
			}
		}
	}

	sections := []sectionSpec{
		{id: SectionBucketOffsets, data: bucketBytes},
		{id: SectionWordMeta, data: metaBytes},
		{id: SectionCanonArena, data: canonArena.Bytes()},
		{id: SectionDisplayArena, data: displayArena.Bytes()},
	}

	var hFlags HeaderFlags
	if opts.HasFreqs {
		hFlags |= HeaderFlagHasFreqs
	}
	if len(links) > 0 {
		defSec, err := encodeDefinitionsSection(links, uniqueDefs)
		if err != nil {
			return nil, err
		}
		sections = append(sections, sectionSpec{id: SectionDefinitions, data: defSec})
		hFlags |= HeaderFlagHasDefs
	}

	for _, hook := range extraSectionBuilders {
		extra, err := hook(prepared, &bucketOffsets)
		if err != nil {
			return nil, err
		}
		sections = append(sections, extra...)
	}

	descBytes := []byte(opts.Description)
	dirStart := uint64(headerSize)
	dirBytesLen := uint64(len(sections)) * sectionEntrySize
	descOff := dirStart + dirBytesLen
	curOff := alignUp(descOff+uint64(len(descBytes)), sectionAlign)

	sectionOffsets := make([]uint64, len(sections))
	for i, sec := range sections {
		sectionOffsets[i] = curOff
		curOff = alignUp(curOff+uint64(len(sec.data)), sectionAlign)
	}

	out := make([]byte, curOff)
	copy(out[0:4], Magic)
	binary.LittleEndian.PutUint16(out[4:6], FormatVersion)
	binary.LittleEndian.PutUint16(out[6:8], uint16(actualMaxLen))
	binary.LittleEndian.PutUint32(out[8:12], uint32(len(prepared)))
	binary.LittleEndian.PutUint32(out[12:16], uint32(len(sections)))
	binary.LittleEndian.PutUint32(out[16:20], uint32(hFlags))
	binary.LittleEndian.PutUint32(out[20:24], uint32(descOff))
	binary.LittleEndian.PutUint32(out[24:28], uint32(len(descBytes)))

	for i, sec := range sections {
		p := int(dirStart) + i*sectionEntrySize
		binary.LittleEndian.PutUint32(out[p:p+4], uint32(sec.id))
		binary.LittleEndian.PutUint32(out[p+4:p+8], 0)
		binary.LittleEndian.PutUint64(out[p+8:p+16], sectionOffsets[i])
		binary.LittleEndian.PutUint64(out[p+16:p+24], uint64(len(sec.data)))
	}

	copy(out[descOff:descOff+uint64(len(descBytes))], descBytes)
	for i, sec := range sections {
		copy(out[sectionOffsets[i]:sectionOffsets[i]+uint64(len(sec.data))], sec.data)
	}
	return out, nil
}

// BuildFile compiles entries into a WLD1 binary dictionary and writes it atomically to outputPath.
func BuildFile(outputPath string, entries []EntryInput, opts BuildOptions) error {
	data, err := BuildBytes(entries, opts)
	if err != nil {
		return err
	}
	return fsutil.WritePublicBytes(outputPath, data)
}
