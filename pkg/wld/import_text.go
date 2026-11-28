package wld

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"wordlawn/pkg/alphabet"
)

// TextImportOptions configures plain-text and TSV word list parsing.
type TextImportOptions struct {
	// TSV forces tab-separated parsing (word[\tfreq] or word\tannotation[\tfreq]).
	// When false, lines containing '\t' are still auto-parsed if the trailing field is numeric.
	TSV bool
}

type rawTextEntry struct {
	display    string
	annotation string
	defText    string
	freq       float64
	hasFreq    bool
}

// ReadWordList parses a UTF-8 plain text or TSV word list into EntryInputs.
// Supported line forms:
//   - word
//   - word;annotation
//   - word|definition (or word;annotation|definition)
//   - word\tfrequency (or word\tannotation\tfrequency)
func ReadWordList(r io.Reader, opts TextImportOptions) ([]EntryInput, bool, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 8*1024*1024)

	var raw []rawTextEntry
	var maxFreq float64
	anyFreq := false

	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r\n")
		if len(raw) == 0 {
			line = strings.TrimPrefix(line, "\uFEFF")
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "|") {
			continue
		}

		var rec rawTextEntry
		if opts.TSV || strings.ContainsRune(line, '\t') {
			parts := strings.Split(line, "\t")
			rec.display = strings.TrimSpace(parts[0])
			switch len(parts) {
			case 2:
				if f, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64); err == nil && f > 0 {
					rec.freq = f
					rec.hasFreq = true
				} else {
					rec.annotation = strings.TrimSpace(parts[1])
				}
			default:
				if len(parts) >= 3 {
					rec.annotation = strings.TrimSpace(parts[1])
					if f, err := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64); err == nil && f > 0 {
						rec.freq = f
						rec.hasFreq = true
					}
				}
			}
		} else {
			head := line
			if bar := strings.IndexByte(line, '|'); bar >= 0 {
				head = line[:bar]
				rec.defText = strings.TrimSpace(line[bar+1:])
			}
			if semi := strings.IndexByte(head, ';'); semi >= 0 {
				rec.display = strings.TrimSpace(head[:semi])
				rec.annotation = strings.TrimSpace(head[semi+1:])
			} else {
				rec.display = strings.TrimSpace(head)
			}
		}

		if rec.display == "" {
			continue
		}
		if rec.hasFreq {
			anyFreq = true
			if rec.freq > maxFreq {
				maxFreq = rec.freq
			}
		}
		raw = append(raw, rec)
	}
	if err := sc.Err(); err != nil {
		return nil, false, fmt.Errorf("read word list: %w", err)
	}

	entries := make([]EntryInput, 0, len(raw))
	for _, rec := range raw {
		var lf uint16
		if rec.hasFreq {
			lf = alphabet.QuantizeFreq(rec.freq, maxFreq)
		}
		var defs []DefinitionRecord
		if rec.defText != "" {
			format := DefFormatPlain
			if strings.HasPrefix(rec.defText, `{\rtf`) {
				format = DefFormatRTF
			}
			defs = []DefinitionRecord{{Text: rec.defText, Format: format}}
		}
		entries = append(entries, EntryInput{
			Display:     rec.display,
			Annotation:  rec.annotation,
			LogFreq:     lf,
			Definitions: defs,
		})
	}
	return entries, anyFreq, nil
}

// ReadWordListFile reads a plain text or TSV word list from path.
func ReadWordListFile(path string, opts TextImportOptions) ([]EntryInput, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	return ReadWordList(f, opts)
}

// ReadFreqMap reads a word-frequency table (TSV or whitespace-delimited "word count" lines)
// and returns a map from canonical ASCII lowercase word to quantized uint16 LogFreq.
func ReadFreqMap(r io.Reader) (map[string]uint16, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)

	rawCounts := make(map[string]float64)
	var maxCount float64
	var scratch [MaxWordLength * 2]byte

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if len(rawCounts) == 0 {
			line = strings.TrimPrefix(line, "\uFEFF")
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var wordStr, numStr string
		if tab := strings.LastIndexByte(line, '\t'); tab >= 0 {
			wordStr = strings.TrimSpace(line[:tab])
			numStr = strings.TrimSpace(line[tab+1:])
		} else if sp := strings.LastIndexByte(line, ' '); sp >= 0 {
			wordStr = strings.TrimSpace(line[:sp])
			numStr = strings.TrimSpace(line[sp+1:])
		} else {
			continue
		}
		cnt, err := strconv.ParseFloat(numStr, 64)
		if err != nil || cnt <= 0 {
			continue
		}
		canon, _ := alphabet.FoldString(wordStr, scratch[:0])
		if len(canon) == 0 || len(canon) > MaxWordLength {
			continue
		}
		key := alphabet.CanonToASCII(canon)
		if cnt > rawCounts[key] {
			rawCounts[key] = cnt
		}
		if cnt > maxCount {
			maxCount = cnt
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read frequency map: %w", err)
	}

	out := make(map[string]uint16, len(rawCounts))
	for k, cnt := range rawCounts {
		out[k] = alphabet.QuantizeFreq(cnt, maxCount)
	}
	return out, nil
}

// ReadFreqMapFile reads a frequency table from path.
func ReadFreqMapFile(path string) (map[string]uint16, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ReadFreqMap(f)
}

// ApplyFrequencies overlays a canonical-key LogFreq map onto entries, returning true if any matched.
func ApplyFrequencies(entries []EntryInput, freqs map[string]uint16) bool {
	if len(freqs) == 0 {
		return false
	}
	matched := false
	var scratch [MaxWordLength * 2]byte
	for i := range entries {
		canon, _ := alphabet.FoldString(entries[i].Display, scratch[:0])
		if len(canon) == 0 {
			continue
		}
		if lf, ok := freqs[alphabet.CanonToASCII(canon)]; ok {
			entries[i].LogFreq = lf
			matched = true
		} else if entries[i].LogFreq == 0 {
			entries[i].LogFreq = 1
		}
	}
	return matched
}
