package wld

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"

	"wordlawn/pkg/alphabet"
)

func TestReadWordListAndFreqMap(t *testing.T) {
	src := strings.Join([]string{
		"# comment",
		"stray\t100",
		"pastry\t500",
		"held;past tense\t1000",
		"café|coffee shop",
	}, "\n")

	entries, hasFreq, err := ReadWordList(strings.NewReader(src), TextImportOptions{})
	if err != nil {
		t.Fatalf("ReadWordList: %v", err)
	}
	if !hasFreq || len(entries) != 4 {
		t.Fatalf("hasFreq=%v len=%d, want true, 4", hasFreq, len(entries))
	}

	freqs, err := ReadFreqMap(strings.NewReader("stray 200\npastry 5000\ncafe 800\n"))
	if err != nil {
		t.Fatalf("ReadFreqMap: %v", err)
	}
	if !ApplyFrequencies(entries, freqs) {
		t.Fatal("expected ApplyFrequencies to match entries")
	}

	raw, err := BuildBytes(entries, BuildOptions{HasFreqs: true})
	if err != nil {
		t.Fatalf("BuildBytes: %v", err)
	}
	d, err := OpenBytes(raw, "text-import")
	if err != nil {
		t.Fatalf("OpenBytes: %v", err)
	}
	defer d.Close()

	pastryCanon, _ := alphabet.ASCIIToCanon("pastry")
	strayCanon, _ := alphabet.ASCIIToCanon("stray")
	pid, ok1 := d.LookupWord(pastryCanon)
	sid, ok2 := d.LookupWord(strayCanon)
	if !ok1 || !ok2 {
		t.Fatal("expected pastry and stray in compiled dictionary")
	}
	if d.LogFreq(pid) <= d.LogFreq(sid) {
		t.Fatalf("expected pastry freq (%d) > stray freq (%d)", d.LogFreq(pid), d.LogFreq(sid))
	}
}

// buildSyntheticTSD1 builds a minimal valid TSD1 binary with uncompressed 8-bit Huffman codes
// and one XOR-encoded definition for hermetic testing of ImportTSDBytes.
func buildSyntheticTSD1(t *testing.T) []byte {
	t.Helper()
	numLengths := 6 // L = 0..5, words at L=4 ("held") and L=5 ("stray")
	headerSize := 6 + 12 + 20*numLengths + 1000 + 4 + 2048 + 2

	// Build one Pass 2 definition record for "stray": num_hw=1, hw="stray", qual=" v.", def="wander"
	xorEnc := func(s string) []byte {
		out := make([]byte, len(s)+1)
		for i := 0; i < len(s); i++ {
			out[i] = s[i] ^ 0xBD
		}
		out[len(s)] = 0xBD
		return out
	}
	var defRec bytes.Buffer
	defRec.WriteByte(1) // 1 headword
	defRec.Write(xorEnc("stray"))
	defRec.Write(xorEnc(" v."))
	defRec.Write(xorEnc("wander away"))

	defStart := uint32(headerSize)
	defEnd := defStart + uint32(defRec.Len())

	// Bitstream helper for 8-bit uncompressed codes (MSB-first in header -> bit-reversed LSB-first in stream).
	packBits := func(words []string, linkBits []byte) []byte {
		var out []byte
		var cur byte
		var nb uint
		writeBit := func(b byte) {
			cur |= (b & 1) << nb
			nb++
			if nb == 8 {
				out = append(out, cur)
				cur = 0
				nb = 0
			}
		}
		writeSym := func(sym byte) {
			for bit := 7; bit >= 0; bit-- {
				writeBit((sym >> bit) & 1)
			}
		}
		for i, w := range words {
			for j := 0; j < len(w); j++ {
				writeSym(w[j])
			}
			writeSym(0)
			writeBit(linkBits[i])
		}
		if nb > 0 {
			out = append(out, cur)
		}
		return out
	}

	stream4 := packBits([]string{"held"}, []byte{0})
	stream5 := packBits([]string{"stray\nnoun"}, []byte{1})

	stream4Off := defEnd
	stream5Off := stream4Off + uint32(len(stream4))
	link5Off := stream5Off + uint32(len(stream5))

	totalSize := int(link5Off) + 4
	buf := make([]byte, totalSize)
	copy(buf[0:4], "TSD1")
	binary.LittleEndian.PutUint16(buf[4:6], uint16(numLengths))
	pos := 6
	putU32 := func(v uint32) {
		binary.LittleEndian.PutUint32(buf[pos:pos+4], v)
		pos += 4
	}
	// defPassOffsets[3]
	putU32(defStart)
	putU32(defStart)
	putU32(defEnd)
	// occIndexOffsets[6]
	for i := 0; i < numLengths; i++ {
		putU32(0)
	}
	// defLinkOffsets[6]
	for i := 0; i < numLengths; i++ {
		if i == 5 {
			putU32(link5Off)
		} else {
			putU32(0)
		}
	}
	// defLinkCounts[6]
	for i := 0; i < numLengths; i++ {
		if i == 5 {
			putU32(1)
		} else {
			putU32(0)
		}
	}
	// wordStreamOffsets[6]
	for i := 0; i < numLengths; i++ {
		switch i {
		case 4:
			putU32(stream4Off)
		case 5:
			putU32(stream5Off)
		default:
			putU32(0)
		}
	}
	// wordCounts[6]
	for i := 0; i < numLengths; i++ {
		switch i {
		case 4, 5:
			putU32(1)
		default:
			putU32(0)
		}
	}
	copy(buf[pos:pos+1000], "Synthetic TSD1")
	pos += 1000
	binary.LittleEndian.PutUint16(buf[pos:pos+2], 0)
	binary.LittleEndian.PutUint16(buf[pos+2:pos+4], 26)
	pos += 4
	for b := 0; b < 256; b++ {
		buf[pos] = byte(b)
		buf[pos+1] = 8
		binary.LittleEndian.PutUint16(buf[pos+2:pos+4], 0xFFFF)
		binary.LittleEndian.PutUint32(buf[pos+4:pos+8], uint32(b))
		pos += 8
	}
	binary.LittleEndian.PutUint16(buf[pos:pos+2], 0) // num_cal_rows

	copy(buf[defStart:], defRec.Bytes())
	copy(buf[stream4Off:], stream4)
	copy(buf[stream5Off:], stream5)
	binary.LittleEndian.PutUint32(buf[link5Off:link5Off+4], defStart|0x80000000)
	return buf
}

func TestImportTSDBytes(t *testing.T) {
	tsdRaw := buildSyntheticTSD1(t)
	res, err := ImportTSDBytes(tsdRaw)
	if err != nil {
		t.Fatalf("ImportTSDBytes: %v", err)
	}
	if res.Description != "Synthetic TSD1" {
		t.Fatalf("Description = %q, want Synthetic TSD1", res.Description)
	}
	if len(res.Entries) != 2 {
		t.Fatalf("len(Entries) = %d, want 2", len(res.Entries))
	}

	wldRaw, err := BuildBytes(res.Entries, BuildOptions{Description: res.Description})
	if err != nil {
		t.Fatalf("BuildBytes: %v", err)
	}
	d, err := OpenBytes(wldRaw, "from-tsd")
	if err != nil {
		t.Fatalf("OpenBytes: %v", err)
	}
	defer d.Close()

	stray, _ := alphabet.ASCIIToCanon("stray")
	id, ok := d.LookupWord(stray)
	if !ok {
		t.Fatal("expected stray in imported .wld")
	}
	if d.Annotation(id) != "noun" {
		t.Fatalf("Annotation(stray) = %q, want noun", d.Annotation(id))
	}
	defs, err := d.Definitions(id)
	if err != nil {
		t.Fatalf("Definitions(stray): %v", err)
	}
	if len(defs) != 1 || defs[0].Qualifier != "v." || defs[0].Text != "wander away" {
		t.Fatalf("unexpected definitions: %+v", defs)
	}
}
