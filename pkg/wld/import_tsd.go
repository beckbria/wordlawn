package wld

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"strings"

	"wordlawn/pkg/alphabet"
)

// TSDImportResult holds the extracted entries and metadata from a Tisane/TEA .tsd file.
type TSDImportResult struct {
	Description string
	Entries     []EntryInput
}

type tsdCharEntry struct {
	mappedChar  byte
	huffCodeLen uint8
	letterIndex int16
	huffCode    uint32
}

type tsdHuffman struct {
	fastSym [256]uint8
	fastLen [256]uint8
	nodes   [][2]int32
}

func reverseBits32(code uint32, length uint8) uint32 {
	var r uint32
	for i := uint8(0); i < length; i++ {
		r = (r << 1) | (code & 1)
		code >>= 1
	}
	return r
}

func buildTSDHuffman(table *[256]tsdCharEntry) (*tsdHuffman, error) {
	dec := &tsdHuffman{nodes: make([][2]int32, 1, 512)}
	for b := 0; b < 256; b++ {
		hlen := table[b].huffCodeLen
		if hlen == 0 {
			continue
		}
		if hlen > 32 {
			return nil, fmt.Errorf("tsd: invalid huffman length %d for byte 0x%02X", hlen, b)
		}
		hcode := table[b].huffCode
		cur := int32(0)
		for bitIdx := int(hlen) - 1; bitIdx >= 0; bitIdx-- {
			bit := (hcode >> bitIdx) & 1
			next := dec.nodes[cur][bit]
			if bitIdx == 0 {
				if next != 0 {
					return nil, fmt.Errorf("tsd: huffman prefix collision for byte 0x%02X", b)
				}
				dec.nodes[cur][bit] = -1 - int32(b)
			} else {
				if next < 0 {
					return nil, fmt.Errorf("tsd: huffman leaf collision for byte 0x%02X", b)
				}
				if next == 0 {
					next = int32(len(dec.nodes))
					dec.nodes = append(dec.nodes, [2]int32{})
					dec.nodes[cur][bit] = next
				}
				cur = next
			}
		}
		if hlen <= 8 {
			rev := reverseBits32(hcode, hlen)
			fill := 1 << (8 - hlen)
			for hi := 0; hi < fill; hi++ {
				idx := int(rev) | (hi << hlen)
				dec.fastSym[idx] = byte(b)
				dec.fastLen[idx] = hlen
			}
		}
	}
	return dec, nil
}

type tsdBitReader struct {
	data      []byte
	pos       int
	bitBuf    uint64
	bitsAvail uint
}

func (br *tsdBitReader) refill() {
	for br.bitsAvail <= 56 && br.pos < len(br.data) {
		br.bitBuf |= uint64(br.data[br.pos]) << br.bitsAvail
		br.pos++
		br.bitsAvail += 8
	}
}

func (br *tsdBitReader) readBit() (uint8, error) {
	if br.bitsAvail == 0 {
		br.refill()
		if br.bitsAvail == 0 {
			return 0, io.ErrUnexpectedEOF
		}
	}
	bit := uint8(br.bitBuf & 1)
	br.bitBuf >>= 1
	br.bitsAvail--
	return bit, nil
}

func (br *tsdBitReader) decodeSym(h *tsdHuffman) (byte, error) {
	if br.bitsAvail < 8 {
		br.refill()
	}
	if br.bitsAvail == 0 {
		return 0, io.ErrUnexpectedEOF
	}
	if fl := h.fastLen[br.bitBuf&0xFF]; fl != 0 && br.bitsAvail >= uint(fl) {
		sym := h.fastSym[br.bitBuf&0xFF]
		br.bitBuf >>= fl
		br.bitsAvail -= uint(fl)
		return sym, nil
	}
	cur := int32(0)
	for {
		bit, err := br.readBit()
		if err != nil {
			return 0, err
		}
		next := h.nodes[cur][bit]
		if next == 0 {
			return 0, fmt.Errorf("tsd: corrupt Huffman code in bitstream")
		}
		if next < 0 {
			return byte(-1 - next), nil
		}
		cur = next
	}
}

func readXORString(data []byte, pos int) (string, int, error) {
	start := pos
	for pos < len(data) && data[pos] != 0xBD {
		pos++
	}
	if pos >= len(data) {
		return "", pos, fmt.Errorf("tsd: unterminated XOR definition string")
	}
	raw := make([]byte, pos-start)
	for i := range raw {
		raw[i] = data[start+i] ^ 0xBD
	}
	return alphabet.DecodeCP1252(raw), pos + 1, nil
}

func decodeTSDDefinition(data []byte, off uint32) (DefinitionRecord, error) {
	if int(off) >= len(data) {
		return DefinitionRecord{}, fmt.Errorf("tsd: definition offset %d out of bounds", off)
	}
	pos := int(off)
	numHeadwords := int(data[pos])
	pos++
	var qual string
	for i := 0; i < numHeadwords; i++ {
		var err error
		if _, pos, err = readXORString(data, pos); err != nil {
			return DefinitionRecord{}, err
		}
		q, nextPos, err := readXORString(data, pos)
		if err != nil {
			return DefinitionRecord{}, err
		}
		pos = nextPos
		if i == 0 && qual == "" {
			qual = q
		}
	}
	text, _, err := readXORString(data, pos)
	if err != nil {
		return DefinitionRecord{}, err
	}
	format := DefFormatPlain
	if strings.HasPrefix(text, `{\rtf`) {
		format = DefFormatRTF
	}
	return DefinitionRecord{
		Qualifier: strings.TrimSpace(qual),
		Text:      text,
		Format:    format,
	}, nil
}

// ImportTSDBytes decodes a TEA/Tisane TSD0 or TSD1 binary dictionary into Wordlawn EntryInputs.
func ImportTSDBytes(data []byte) (*TSDImportResult, error) {
	if len(data) < 6 {
		return nil, fmt.Errorf("tsd: file too small (%d bytes)", len(data))
	}
	magic := string(data[0:4])
	if magic != "TSD0" && magic != "TSD1" {
		return nil, fmt.Errorf("tsd: invalid magic %q (expected TSD0 or TSD1)", magic)
	}
	isTSD1 := magic == "TSD1"
	numLengths := int(binary.LittleEndian.Uint16(data[4:6]))
	if numLengths > 101 {
		return nil, fmt.Errorf("tsd: num_lengths %d exceeds 101", numLengths)
	}

	var prefixSize int
	if isTSD1 {
		prefixSize = 6 + 12 + 20*numLengths + 1000 + 4 + 2048 + 2
	} else {
		prefixSize = 6 + 8*numLengths + 80 + 4 + 2048 + 2
	}
	if prefixSize > len(data) {
		return nil, fmt.Errorf("tsd: header (%d bytes) exceeds file size (%d bytes)", prefixSize, len(data))
	}

	pos := 6
	readU32Slice := func(n int) []uint32 {
		s := make([]uint32, n)
		for i := range s {
			s[i] = binary.LittleEndian.Uint32(data[pos : pos+4])
			pos += 4
		}
		return s
	}

	var defPassOffsets [3]uint32
	var defLinkOffsets, defLinkCounts []uint32
	if isTSD1 {
		for i := 0; i < 3; i++ {
			defPassOffsets[i] = binary.LittleEndian.Uint32(data[pos : pos+4])
			pos += 4
		}
		_ = readU32Slice(numLengths) // occIndexOffsets
		defLinkOffsets = readU32Slice(numLengths)
		defLinkCounts = readU32Slice(numLengths)
	}
	wordStreamOffsets := readU32Slice(numLengths)
	wordCounts := readU32Slice(numLengths)

	descLen := 80
	if isTSD1 {
		descLen = 1000
	}
	descRaw := data[pos : pos+descLen]
	pos += descLen
	if nul := bytes.IndexByte(descRaw, 0); nul >= 0 {
		descRaw = descRaw[:nul]
	}
	description := alphabet.DecodeCP1252(descRaw)

	// Skip numUsed (int16) and numTotal (int16).
	pos += 4
	var charTable [256]tsdCharEntry
	for b := 0; b < 256; b++ {
		charTable[b] = tsdCharEntry{
			mappedChar:  data[pos],
			huffCodeLen: data[pos+1],
			letterIndex: int16(binary.LittleEndian.Uint16(data[pos+2 : pos+4])),
			huffCode:    binary.LittleEndian.Uint32(data[pos+4 : pos+8]),
		}
		pos += 8
	}

	huff, err := buildTSDHuffman(&charTable)
	if err != nil {
		return nil, err
	}

	var totalWords uint64
	for _, wc := range wordCounts {
		totalWords += uint64(wc)
	}
	entries := make([]EntryInput, 0, totalWords)
	defCache := make(map[uint32]DefinitionRecord)
	var wordBuf []byte

	for L := 1; L < numLengths; L++ {
		wc := wordCounts[L]
		if wc == 0 {
			continue
		}
		streamStart := int(wordStreamOffsets[L])
		if streamStart <= 0 || streamStart >= len(data) {
			return nil, fmt.Errorf("tsd: invalid word stream offset %d for length %d", streamStart, L)
		}

		// Pre-parse Block 4 link groups for TSD1 definitions at length L.
		var linkGroups [][]uint32
		if isTSD1 && defLinkCounts[L] > 0 {
			ltOff := int(defLinkOffsets[L])
			ltCnt := int(defLinkCounts[L])
			if ltOff+ltCnt*4 > len(data) {
				return nil, fmt.Errorf("tsd: link table out of bounds for length %d", L)
			}
			var curGroup []uint32
			for i := 0; i < ltCnt; i++ {
				v := binary.LittleEndian.Uint32(data[ltOff+i*4 : ltOff+i*4+4])
				curGroup = append(curGroup, v&0x7FFFFFFF)
				if v&0x80000000 != 0 {
					linkGroups = append(linkGroups, curGroup)
					curGroup = nil
				}
			}
		}

		br := tsdBitReader{data: data[streamStart:]}
		linkGroupIdx := 0

		for i := uint32(0); i < wc; i++ {
			wordBuf = wordBuf[:0]
			for {
				sym, err := br.decodeSym(huff)
				if err != nil {
					return nil, fmt.Errorf("tsd: decode length %d word %d: %w", L, i, err)
				}
				if sym == 0 {
					break
				}
				wordBuf = append(wordBuf, sym)
			}

			var defs []DefinitionRecord
			if isTSD1 {
				hasLinks, err := br.readBit()
				if err != nil {
					return nil, fmt.Errorf("tsd: read link bit length %d word %d: %w", L, i, err)
				}
				if hasLinks == 1 {
					if linkGroupIdx < len(linkGroups) {
						for _, off := range linkGroups[linkGroupIdx] {
							if off >= defPassOffsets[0] && off < defPassOffsets[2] {
								rec, cached := defCache[off]
								if !cached {
									rec, err = decodeTSDDefinition(data, off)
									if err != nil {
										return nil, err
									}
									defCache[off] = rec
								}
								defs = append(defs, rec)
							}
						}
					}
					linkGroupIdx++
				}
			}

			var disp, annot string
			if nl := bytes.IndexByte(wordBuf, 0x0A); nl >= 0 {
				disp = alphabet.DecodeCP1252(wordBuf[:nl])
				annot = alphabet.DecodeCP1252(wordBuf[nl+1:])
			} else {
				disp = alphabet.DecodeCP1252(wordBuf)
			}
			entries = append(entries, EntryInput{
				Display:     disp,
				Annotation:  annot,
				Definitions: defs,
			})
		}
	}

	return &TSDImportResult{
		Description: description,
		Entries:     entries,
	}, nil
}

// ImportTSDFile reads and decodes a TEA/Tisane .tsd file from disk.
func ImportTSDFile(path string) (*TSDImportResult, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ImportTSDBytes(data)
}
