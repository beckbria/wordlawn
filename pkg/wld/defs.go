package wld

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"
	"sort"
)

const defsPerBlock = 64

type defLink struct {
	wordID WordID
	defIdx uint32
}

type defKey struct {
	format    DefFormat
	qualifier string
	text      string
}

func encodeDefinitionsSection(links []defLink, defs []DefinitionRecord) ([]byte, error) {
	if len(links) == 0 || len(defs) == 0 {
		return nil, nil
	}
	numBlocks := (len(defs) + defsPerBlock - 1) / defsPerBlock
	blockOffsets := make([]uint32, numBlocks+1)
	var compressed bytes.Buffer
	var rawBlock bytes.Buffer
	var lenBuf [4]byte

	for b := 0; b < numBlocks; b++ {
		rawBlock.Reset()
		start := b * defsPerBlock
		end := start + defsPerBlock
		if end > len(defs) {
			end = len(defs)
		}
		for i := start; i < end; i++ {
			d := defs[i]
			rawBlock.WriteByte(byte(d.Format))
			q := d.Qualifier
			if len(q) > 0xFFFF {
				q = q[:0xFFFF]
			}
			binary.LittleEndian.PutUint16(lenBuf[:2], uint16(len(q)))
			rawBlock.Write(lenBuf[:2])
			rawBlock.WriteString(q)
			binary.LittleEndian.PutUint32(lenBuf[:4], uint32(len(d.Text)))
			rawBlock.Write(lenBuf[:4])
			rawBlock.WriteString(d.Text)
		}

		blockOffsets[b] = uint32(compressed.Len())
		zw := zlib.NewWriter(&compressed)
		if _, err := zw.Write(rawBlock.Bytes()); err != nil {
			_ = zw.Close()
			return nil, fmt.Errorf("compress definition block %d: %w", b, err)
		}
		if err := zw.Close(); err != nil {
			return nil, fmt.Errorf("finalize definition block %d: %w", b, err)
		}
	}
	blockOffsets[numBlocks] = uint32(compressed.Len())

	headerBytes := 12 + len(links)*8 + len(blockOffsets)*4
	out := make([]byte, headerBytes+compressed.Len())
	binary.LittleEndian.PutUint32(out[0:4], uint32(len(links)))
	binary.LittleEndian.PutUint32(out[4:8], uint32(len(defs)))
	binary.LittleEndian.PutUint32(out[8:12], uint32(numBlocks))

	pos := 12
	for _, lk := range links {
		binary.LittleEndian.PutUint32(out[pos:pos+4], uint32(lk.wordID))
		binary.LittleEndian.PutUint32(out[pos+4:pos+8], lk.defIdx)
		pos += 8
	}
	for _, off := range blockOffsets {
		binary.LittleEndian.PutUint32(out[pos:pos+4], off)
		pos += 4
	}
	copy(out[pos:], compressed.Bytes())
	return out, nil
}

type defsSection struct {
	data         []byte
	numLinks     uint32
	numDefs      uint32
	numBlocks    uint32
	linksOff     int
	blockOffsOff int
	payloadOff   int
}

func parseDefsSection(sec []byte) (*defsSection, error) {
	if len(sec) == 0 {
		return nil, nil
	}
	if len(sec) < 12 {
		return nil, fmt.Errorf("%w: definitions header too short", ErrInvalidFormat)
	}
	numLinks := binary.LittleEndian.Uint32(sec[0:4])
	numDefs := binary.LittleEndian.Uint32(sec[4:8])
	numBlocks := binary.LittleEndian.Uint32(sec[8:12])

	linksOff := 12
	blockOffsOff := linksOff + int(numLinks)*8
	payloadOff := blockOffsOff + int(numBlocks+1)*4
	if linksOff < 0 || blockOffsOff < linksOff || payloadOff < blockOffsOff || payloadOff > len(sec) {
		return nil, fmt.Errorf("%w: definitions section bounds overflow", ErrInvalidFormat)
	}
	payloadLen := uint32(len(sec) - payloadOff)
	var prev uint32
	for b := uint32(0); b <= numBlocks; b++ {
		off := binary.LittleEndian.Uint32(sec[blockOffsOff+int(b)*4 : blockOffsOff+int(b)*4+4])
		if off < prev || off > payloadLen {
			return nil, fmt.Errorf("%w: invalid definition block offset %d", ErrInvalidFormat, off)
		}
		prev = off
	}
	return &defsSection{
		data:         sec,
		numLinks:     numLinks,
		numDefs:      numDefs,
		numBlocks:    numBlocks,
		linksOff:     linksOff,
		blockOffsOff: blockOffsOff,
		payloadOff:   payloadOff,
	}, nil
}

func (ds *defsSection) linkAt(i int) (WordID, uint32) {
	p := ds.linksOff + i*8
	return WordID(binary.LittleEndian.Uint32(ds.data[p : p+4])),
		binary.LittleEndian.Uint32(ds.data[p+4 : p+8])
}

func (ds *defsSection) lookup(id WordID) ([]DefinitionRecord, error) {
	if ds == nil || ds.numLinks == 0 {
		return nil, nil
	}
	n := int(ds.numLinks)
	idx := sort.Search(n, func(i int) bool {
		wid, _ := ds.linkAt(i)
		return wid >= id
	})
	if idx >= n {
		return nil, nil
	}
	var out []DefinitionRecord
	for i := idx; i < n; i++ {
		wid, defIdx := ds.linkAt(i)
		if wid != id {
			break
		}
		rec, err := ds.readDef(defIdx)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, nil
}

func (ds *defsSection) readDef(defIdx uint32) (DefinitionRecord, error) {
	if defIdx >= ds.numDefs {
		return DefinitionRecord{}, fmt.Errorf("%w: definition index %d out of range", ErrInvalidFormat, defIdx)
	}
	blockIdx := int(defIdx / defsPerBlock)
	slot := int(defIdx % defsPerBlock)
	start := binary.LittleEndian.Uint32(ds.data[ds.blockOffsOff+blockIdx*4 : ds.blockOffsOff+blockIdx*4+4])
	end := binary.LittleEndian.Uint32(ds.data[ds.blockOffsOff+(blockIdx+1)*4 : ds.blockOffsOff+(blockIdx+1)*4+4])

	zr, err := zlib.NewReader(bytes.NewReader(ds.data[ds.payloadOff+int(start) : ds.payloadOff+int(end)]))
	if err != nil {
		return DefinitionRecord{}, fmt.Errorf("%w: open definition zlib block: %v", ErrInvalidFormat, err)
	}
	raw, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil {
		return DefinitionRecord{}, fmt.Errorf("%w: decompress definition block: %v", ErrInvalidFormat, err)
	}

	pos := 0
	for i := 0; i <= slot; i++ {
		if pos+7 > len(raw) {
			return DefinitionRecord{}, fmt.Errorf("%w: truncated definition record", ErrInvalidFormat)
		}
		format := DefFormat(raw[pos])
		pos++
		qLen := int(binary.LittleEndian.Uint16(raw[pos : pos+2]))
		pos += 2
		if pos+qLen+4 > len(raw) {
			return DefinitionRecord{}, fmt.Errorf("%w: truncated definition qualifier", ErrInvalidFormat)
		}
		qual := string(raw[pos : pos+qLen])
		pos += qLen
		tLen := int(binary.LittleEndian.Uint32(raw[pos : pos+4]))
		pos += 4
		if pos+tLen > len(raw) {
			return DefinitionRecord{}, fmt.Errorf("%w: truncated definition text", ErrInvalidFormat)
		}
		if i == slot {
			return DefinitionRecord{
				Qualifier: qual,
				Text:      string(raw[pos : pos+tLen]),
				Format:    format,
			}, nil
		}
		pos += tLen
	}
	return DefinitionRecord{}, fmt.Errorf("%w: definition slot %d missing", ErrInvalidFormat, slot)
}
