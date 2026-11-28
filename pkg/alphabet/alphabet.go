// Package alphabet implements case/diacritic canonicalization, entry category classification,
// and algebraic word signatures (letter-bank masks, multiset hashes, Caesar diffs, isomorphs).
package alphabet

import (
	"math"
	"unicode"
	"unicode/utf8"
)

const (
	// NumLetters is the size of the canonical English/Latin folded alphabet ('a'..'z').
	NumLetters = 26
	// MaxWordLength is the maximum canonical alphabetic letter length indexed by .wld files.
	MaxWordLength = 64
	// DefaultLogFreq is the neutral quantized frequency assigned when no corpus count is known.
	DefaultLogFreq uint16 = 32768
)

// EntryFlags classifies the raw display surface of a dictionary entry.
type EntryFlags uint8

const (
	FlagLower       EntryFlags = 1 << iota // Pure lowercase alphabetic (e.g. "word")
	FlagCapitalized                        // Contains uppercase letter(s), no spaces or punctuation (e.g. "Idaho")
	FlagPunct                              // Contains non-space punctuation, no spaces (e.g. "don't", "well-known")
	FlagPhrase                             // Contains at least one ASCII space (e.g. "New York")
	FlagHasDef                             // Entry has one or more local definitions
	FlagNonASCII                           // Display string differs from lowercase ASCII canonical bytes
)

// EntryCategoryMask masks the four mutually exclusive surface categories (Lower, Capitalized, Punct, Phrase).
const EntryCategoryMask = FlagLower | FlagCapitalized | FlagPunct | FlagPhrase

// FoldRune maps a Unicode rune to its canonical letter index (0..25 for 'a'..'z').
// Non-alphabetic runes (spaces, punctuation, digits) return (0, false).
func FoldRune(r rune) (byte, bool) {
	if r >= 'a' && r <= 'z' {
		return byte(r - 'a'), true
	}
	if r >= 'A' && r <= 'Z' {
		return byte(r - 'A'), true
	}
	if r < 0x80 {
		return 0, false
	}
	switch r {
	case 'À', 'Á', 'Â', 'Ã', 'Ä', 'Å', 'à', 'á', 'â', 'ã', 'ä', 'å',
		'Ā', 'ā', 'Ă', 'ă', 'Ą', 'ą':
		return 'a' - 'a', true
	case 'Ç', 'ç', 'Ć', 'ć', 'Ĉ', 'ĉ', 'Ċ', 'ċ', 'Č', 'č':
		return 'c' - 'a', true
	case 'Ď', 'ď', 'Đ', 'đ', 'Ð', 'ð':
		return 'd' - 'a', true
	case 'È', 'É', 'Ê', 'Ë', 'è', 'é', 'ê', 'ë',
		'Ē', 'ē', 'Ĕ', 'ĕ', 'Ė', 'ė', 'Ę', 'ę', 'Ě', 'ě':
		return 'e' - 'a', true
	case 'Ĝ', 'ĝ', 'Ğ', 'ğ', 'Ġ', 'ġ', 'Ģ', 'ģ':
		return 'g' - 'a', true
	case 'Ĥ', 'ĥ', 'Ħ', 'ħ':
		return 'h' - 'a', true
	case 'Ì', 'Í', 'Î', 'Ï', 'ì', 'í', 'î', 'ï',
		'Ĩ', 'ĩ', 'Ī', 'ī', 'Ĭ', 'ĭ', 'Į', 'į', 'İ', 'ı':
		return 'i' - 'a', true
	case 'Ĵ', 'ĵ':
		return 'j' - 'a', true
	case 'Ķ', 'ķ':
		return 'k' - 'a', true
	case 'Ĺ', 'ĺ', 'Ļ', 'ļ', 'Ľ', 'ľ', 'Ŀ', 'ŀ', 'Ł', 'ł':
		return 'l' - 'a', true
	case 'Ñ', 'ñ', 'Ń', 'ń', 'Ņ', 'ņ', 'Ň', 'ň':
		return 'n' - 'a', true
	case 'Ò', 'Ó', 'Ô', 'Õ', 'Ö', 'Ø', 'ò', 'ó', 'ô', 'õ', 'ö', 'ø',
		'Ō', 'ō', 'Ŏ', 'ŏ', 'Ő', 'ő':
		return 'o' - 'a', true
	case 'Ŕ', 'ŕ', 'Ŗ', 'ŗ', 'Ř', 'ř':
		return 'r' - 'a', true
	case 'Ś', 'ś', 'Ŝ', 'ŝ', 'Ş', 'ş', 'Š', 'š':
		return 's' - 'a', true
	case 'Ţ', 'ţ', 'Ť', 'ť', 'Ŧ', 'ŧ':
		return 't' - 'a', true
	case 'Ù', 'Ú', 'Û', 'Ü', 'ù', 'ú', 'û', 'ü',
		'Ũ', 'ũ', 'Ū', 'ū', 'Ŭ', 'ŭ', 'Ů', 'ů', 'Ű', 'ű', 'Ų', 'ų':
		return 'u' - 'a', true
	case 'Ŵ', 'ŵ':
		return 'w' - 'a', true
	case 'Ý', 'ý', 'Ÿ', 'ÿ', 'Ŷ', 'ŷ':
		return 'y' - 'a', true
	case 'Ź', 'ź', 'Ż', 'ż', 'Ž', 'ž':
		return 'z' - 'a', true
	}
	return 0, false
}

// FoldString extracts the canonical letter indices (0..25) of display into dst and classifies
// display's surface EntryFlags. Multi-letter ligatures like ß/æ/œ expand to ss/ae/oe.
func FoldString(display string, dst []byte) ([]byte, EntryFlags) {
	out := dst[:0]
	hasUpper := false
	hasSpace := false
	hasPunct := false
	differsFromLowerASCII := false

	for _, r := range display {
		switch r {
		case 'ß':
			out = append(out, 's'-'a', 's'-'a')
			differsFromLowerASCII = true
			continue
		case 'Æ':
			out = append(out, 'a'-'a', 'e'-'a')
			hasUpper = true
			differsFromLowerASCII = true
			continue
		case 'æ':
			out = append(out, 'a'-'a', 'e'-'a')
			differsFromLowerASCII = true
			continue
		case 'Œ':
			out = append(out, 'o'-'a', 'e'-'a')
			hasUpper = true
			differsFromLowerASCII = true
			continue
		case 'œ':
			out = append(out, 'o'-'a', 'e'-'a')
			differsFromLowerASCII = true
			continue
		}

		if idx, ok := FoldRune(r); ok {
			out = append(out, idx)
			if r >= 'A' && r <= 'Z' {
				hasUpper = true
				differsFromLowerASCII = true
			} else if r < 'a' || r > 'z' {
				differsFromLowerASCII = true
				if unicode.IsUpper(r) {
					hasUpper = true
				}
			}
			continue
		}

		differsFromLowerASCII = true
		if r == ' ' {
			hasSpace = true
		} else {
			hasPunct = true
		}
	}

	var flags EntryFlags
	switch {
	case hasSpace:
		flags = FlagPhrase
	case hasPunct:
		flags = FlagPunct
	case hasUpper:
		flags = FlagCapitalized
	default:
		flags = FlagLower
	}
	if differsFromLowerASCII {
		flags |= FlagNonASCII
	}
	return out, flags
}

// CanonToASCII converts canonical letter indices (0..25) to lowercase ASCII bytes.
func CanonToASCII(canon []byte) string {
	buf := make([]byte, len(canon))
	for i, c := range canon {
		if c < NumLetters {
			buf[i] = 'a' + c
		} else {
			buf[i] = '?'
		}
	}
	return string(buf)
}

// ASCIIToCanon converts ASCII letters ('a'..'z' or 'A'..'Z') to canonical indices (0..25).
// Returns (nil, false) if s contains any non-letter byte.
func ASCIIToCanon(s string) ([]byte, bool) {
	out := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			out[i] = c - 'a'
		} else if c >= 'A' && c <= 'Z' {
			out[i] = c - 'A'
		} else {
			return nil, false
		}
	}
	return out, true
}

// AlphaMask computes the 26-bit distinct-letter presence mask for canonical indices.
func AlphaMask(canon []byte) uint32 {
	var mask uint32
	for _, c := range canon {
		if c < NumLetters {
			mask |= 1 << c
		}
	}
	return mask
}

// LetterCounts tallies the multiplicity of each canonical letter (0..25).
func LetterCounts(canon []byte) [NumLetters]uint8 {
	var counts [NumLetters]uint8
	for _, c := range canon {
		if c < NumLetters && counts[c] < 255 {
			counts[c]++
		}
	}
	return counts
}

// splitmix64 provides deterministic mixing constants for algebraic hashes.
func splitmix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

var multisetSeeds [NumLetters]uint64

func init() {
	for i := range multisetSeeds {
		multisetSeeds[i] = splitmix64(uint64(i+1) * 0x517cc1b727220a95)
	}
}

// MultisetHash computes an order-independent 64-bit hash of a 26-letter frequency vector.
func MultisetHash(counts *[NumLetters]uint8) uint64 {
	var h uint64 = 0xcbf29ce484222325
	var total uint64
	for i := 0; i < NumLetters; i++ {
		n := uint64(counts[i])
		if n == 0 {
			continue
		}
		total += n
		h ^= splitmix64(multisetSeeds[i] ^ (n * 0x9e3779b97f4a7c15))
	}
	return splitmix64(h ^ (total << 48))
}

// MultisetHashCanon computes the 64-bit anagram multiset hash directly from canonical bytes.
func MultisetHashCanon(canon []byte) uint64 {
	counts := LetterCounts(canon)
	return MultisetHash(&counts)
}

// DiffHash computes the 64-bit zero-normalized Caesar-shift signature hash.
// Two canonical words of the same length have the same DiffHash whenever one is a Caesar shift of the other.
func DiffHash(canon []byte) uint64 {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	h := uint64(offset64) ^ uint64(len(canon))
	h *= prime64
	if len(canon) <= 1 {
		return h
	}
	base := canon[0]
	for i := 1; i < len(canon); i++ {
		d := canon[i] - base
		if canon[i] < base {
			d = canon[i] + NumLetters - base
		}
		h ^= uint64(d)
		h *= prime64
	}
	return h
}

// IsoSignature appends the canonical cryptogram isomorph pattern of canon into dst,
// numbering each distinct letter by its order of first appearance (0, 1, 2, ...).
func IsoSignature(dst, canon []byte) []byte {
	var seen [NumLetters]byte
	for i := range seen {
		seen[i] = 0xFF
	}
	out := dst[:0]
	var next byte
	for _, c := range canon {
		if c >= NumLetters {
			out = append(out, 0xFF)
			continue
		}
		id := seen[c]
		if id == 0xFF {
			id = next
			seen[c] = id
			next++
		}
		out = append(out, id)
	}
	return out
}

// IsoHash computes a 64-bit hash of canon's cryptogram isomorph signature.
func IsoHash(canon []byte) uint64 {
	var buf [MaxWordLength]byte
	var sig []byte
	if len(canon) <= len(buf) {
		sig = IsoSignature(buf[:0], canon)
	} else {
		sig = IsoSignature(nil, canon)
	}
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	h := uint64(offset64) ^ uint64(len(sig))
	h *= prime64
	for _, b := range sig {
		h ^= uint64(b)
		h *= prime64
	}
	return h
}

// QuantizeFreq maps a positive raw corpus frequency count onto 1..65535 using log1p scaling
// relative to maxCount, preserving monotonicity for joint multi-word log-frequency summation.
func QuantizeFreq(count, maxCount float64) uint16 {
	if count <= 0 || math.IsNaN(count) || math.IsInf(count, 0) {
		return 1
	}
	if maxCount < count {
		maxCount = count
	}
	if maxCount <= 1 {
		return 65535
	}
	ratio := math.Log1p(count) / math.Log1p(maxCount)
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	v := uint16(math.Round(1 + ratio*65534))
	if v == 0 {
		return 1
	}
	return v
}

// cp1252ExtTable maps Windows-1252 bytes 0x80..0x9F to Unicode runes (0xA0..0xFF match Latin-1).
var cp1252ExtTable = [32]rune{
	0x20AC, 0x0081, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021,
	0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0x008D, 0x017D, 0x008F,
	0x0090, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
	0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0x009D, 0x017E, 0x0178,
}

// DecodeCP1252 decodes a raw Windows-1252 byte slice to valid UTF-8.
func DecodeCP1252(raw []byte) string {
	isASCII := true
	for _, b := range raw {
		if b >= 0x80 {
			isASCII = false
			break
		}
	}
	if isASCII {
		return string(raw)
	}
	out := make([]byte, 0, len(raw)+16)
	var enc [utf8.UTFMax]byte
	for _, b := range raw {
		var r rune
		switch {
		case b < 0x80:
			out = append(out, b)
			continue
		case b < 0xA0:
			r = cp1252ExtTable[b-0x80]
		default:
			r = rune(b)
		}
		n := utf8.EncodeRune(enc[:], r)
		out = append(out, enc[:n]...)
	}
	return string(out)
}
