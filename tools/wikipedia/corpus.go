package main

import (
	"bufio"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"unicode"

	"wordlawn/pkg/alphabet"
	"wordlawn/pkg/wld"
)

const (
	modeFull   = "full"
	modeTitles = "titles"

	// titleMultiplier mirrors Nutrimatic's TITLE_MULTIPLIER so article titles carry strong baseline weight.
	titleMultiplier uint64 = 10

	tierBasic    = 1
	tierNonDigit = 2
	tierDigit    = 3
)

// TitleTier categorizes a title into three priority tiers so cleaner forms win deduplication:
//   - Tier 1: basic entries containing only [a-zA-Z '!?,/.-]
//   - Tier 2: other entries without ASCII digits [0-9]
//   - Tier 3: entries containing ASCII digits [0-9]
func TitleTier(title string) int {
	basic := true
	for i := 0; i < len(title); i++ {
		b := title[i]
		if b >= '0' && b <= '9' {
			return tierDigit
		}
		if basic && !isBasicTitleChar(b) {
			basic = false
		}
	}
	if basic {
		return tierBasic
	}
	return tierNonDigit
}

func isBasicTitleChar(b byte) bool {
	if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') {
		return true
	}
	switch b {
	case ' ', '\'', '!', '?', ',', '/', '.', '-':
		return true
	default:
		return false
	}
}

type entryRecord struct {
	display    string
	count      uint64
	lowerCount uint64
	upperCount uint64
	titleTier  int
	isTitle    bool
	def        string
}

// CorpusAccumulator aggregates words, article titles, incoming wikilinks, and optional lead sentences
// across one or more Wikipedia dump shards into a compact frequency-weighted entry set.
type CorpusAccumulator struct {
	mode         string
	includeDefs  bool
	keepDisambig bool
	minLen       int
	maxLen       int
	maxVocab     int

	entries      map[string]*entryRecord
	pagesSeen    int64
	redirects    int64
	tokensSeen   int64
	linksSeen    int64
	canonScratch [wld.MaxWordLength * 2]byte
}

// NewCorpusAccumulator initializes an accumulator for full-corpus or title-only extraction.
func NewCorpusAccumulator(mode string, includeDefs, keepDisambig bool, minLen, maxLen, maxVocab int) *CorpusAccumulator {
	if minLen <= 0 {
		minLen = 1
	}
	if maxLen <= 0 || maxLen > wld.MaxWordLength {
		maxLen = wld.MaxWordLength
	}
	if maxVocab <= 0 {
		maxVocab = 8_000_000
	}
	return &CorpusAccumulator{
		mode:         mode,
		includeDefs:  includeDefs,
		keepDisambig: keepDisambig,
		minLen:       minLen,
		maxLen:       maxLen,
		maxVocab:     maxVocab,
		entries:      make(map[string]*entryRecord, 65536),
	}
}

// ProcessDumpFile reads a single local Wikipedia dump file (plain, .gz, or .bz2;
// MediaWiki XML or pagetitles list) into the accumulator.
func (ca *CorpusAccumulator) ProcessDumpFile(ctx context.Context, dumpPath string) (int64, error) {
	f, err := os.Open(dumpPath)
	if err != nil {
		return 0, fmt.Errorf("open %s: %w", dumpPath, err)
	}
	defer f.Close()

	br := bufio.NewReaderSize(f, 64*1024)
	magic, _ := br.Peek(3)

	var reader io.Reader = br
	var closer io.Closer
	switch {
	case len(magic) >= 2 && magic[0] == 0x1f && magic[1] == 0x8b:
		gz, err := gzip.NewReader(br)
		if err != nil {
			return 0, fmt.Errorf("open gzip stream %s: %w", dumpPath, err)
		}
		closer = gz
		reader = gz
	case len(magic) >= 3 && magic[0] == 'B' && magic[1] == 'Z' && magic[2] == 'h':
		reader = bzip2.NewReader(br)
	default:
		lower := strings.ToLower(dumpPath)
		if strings.HasSuffix(lower, ".gz") {
			gz, err := gzip.NewReader(br)
			if err != nil {
				return 0, fmt.Errorf("open gzip stream %s: %w", dumpPath, err)
			}
			closer = gz
			reader = gz
		} else if strings.HasSuffix(lower, ".bz2") {
			reader = bzip2.NewReader(br)
		}
	}
	if closer != nil {
		defer closer.Close()
	}

	contentReader := bufio.NewReaderSize(reader, 256*1024)
	isXML, err := looksLikeXML(contentReader)
	if err != nil && err != io.EOF {
		return 0, fmt.Errorf("read %s: %w", dumpPath, err)
	}
	if err == io.EOF {
		return 0, nil
	}

	if isXML {
		return ca.processMediaWikiXML(ctx, contentReader)
	}
	return ca.processPageTitles(ctx, contentReader)
}

func looksLikeXML(br *bufio.Reader) (bool, error) {
	peek, err := br.Peek(512)
	if len(peek) == 0 && err != nil {
		return false, err
	}
	trimmed := bytes.TrimSpace(peek)
	return len(trimmed) > 0 && trimmed[0] == '<', nil
}

func (ca *CorpusAccumulator) processPageTitles(ctx context.Context, br *bufio.Reader) (int64, error) {
	var count int64
	firstLine := true
	for {
		if count&0xFFF == 0 {
			if err := ctx.Err(); err != nil {
				return count, err
			}
		}
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			trimmed := strings.TrimRight(line, "\r\n")
			if firstLine {
				firstLine = false
				if trimmed == "page_title" {
					if err == io.EOF {
						break
					}
					continue
				}
			}
			if trimmed != "" {
				title := strings.ReplaceAll(trimmed, "_", " ")
				ca.recordTitle(title, 1, "")
				count++
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return count, err
		}
	}
	return count, nil
}

func (ca *CorpusAccumulator) processMediaWikiXML(ctx context.Context, r io.Reader) (int64, error) {
	dec := xml.NewDecoder(r)
	var (
		pagesInFile int64
		inPage      bool
		inRevision  bool
		title       string
		ns          string
		text        strings.Builder
		curElem     string
	)

	for {
		if pagesInFile&0xFF == 0 {
			if err := ctx.Err(); err != nil {
				return pagesInFile, err
			}
		}
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return pagesInFile, fmt.Errorf("XML parse error: %w", err)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "page":
				inPage = true
				inRevision = false
				title = ""
				ns = ""
				text.Reset()
				curElem = ""
			case "revision":
				if inPage {
					inRevision = true
				}
			case "title", "ns":
				if inPage && !inRevision {
					curElem = t.Name.Local
				}
			case "text":
				if inPage && inRevision && ca.mode == modeFull {
					curElem = "text"
				}
			}
		case xml.CharData:
			if !inPage {
				continue
			}
			switch curElem {
			case "title":
				title += string(t)
			case "ns":
				ns += string(t)
			case "text":
				text.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "title", "ns", "text":
				curElem = ""
			case "revision":
				inRevision = false
			case "page":
				if inPage && strings.TrimSpace(ns) == "0" {
					cleanTitle := strings.TrimSpace(title)
					if cleanTitle != "" {
						ca.processArticle(cleanTitle, text.String())
						pagesInFile++
					}
				}
				inPage = false
				inRevision = false
			}
		}
	}
	return pagesInFile, nil
}

func (ca *CorpusAccumulator) processArticle(rawTitle, wikitext string) {
	ca.pagesSeen++
	if ca.mode == modeTitles {
		ca.recordTitle(rawTitle, 1, "")
		return
	}

	// Redirects boost their target title rather than polluting body text.
	if target, isRedirect := ParseRedirectTarget(wikitext); isRedirect {
		ca.redirects++
		if target != "" {
			ca.recordTitle(target, 2, "")
		}
		return
	}

	plain := StripWikitext(wikitext, func(target string) {
		ca.linksSeen++
		ca.recordTitle(target, 1, "")
	})

	def := ""
	if ca.includeDefs {
		def = ExtractLeadSentence(plain, 240)
	}
	ca.recordTitle(rawTitle, titleMultiplier, def)
	ca.tokenizeBody(plain)

	if len(ca.entries) > ca.maxVocab {
		ca.pruneLowCountTokens()
	}
}

func (ca *CorpusAccumulator) recordTitle(rawTitle string, weight uint64, def string) {
	title := strings.TrimSpace(rawTitle)
	if !ca.keepDisambig && ca.mode == modeFull {
		title = StripTitleDisambiguator(title)
	}
	if title == "" {
		return
	}
	canon, _ := alphabet.FoldString(title, ca.canonScratch[:0])
	if len(canon) < ca.minLen || len(canon) > ca.maxLen {
		return
	}
	key := alphabet.CanonToASCII(canon)
	tier := TitleTier(title)

	rec, exists := ca.entries[key]
	if !exists {
		ca.entries[key] = &entryRecord{
			display:   title,
			count:     weight,
			titleTier: tier,
			isTitle:   true,
			def:       def,
		}
		return
	}

	rec.count += weight
	// Prefer a cleaner title representation (lower tier number) or upgrade a non-title entry to a title
	// unless lowercase body-text usage clearly dominates a single-word entry.
	if !rec.isTitle {
		rec.isTitle = true
		rec.titleTier = tier
		if strings.ContainsRune(title, ' ') || rec.lowerCount <= rec.upperCount {
			rec.display = title
		}
	} else if tier < rec.titleTier {
		if strings.ContainsRune(title, ' ') || rec.lowerCount <= rec.upperCount {
			rec.display = title
		}
		rec.titleTier = tier
	}
	if def != "" && rec.def == "" {
		rec.def = def
	}
}

func (ca *CorpusAccumulator) tokenizeBody(plain string) {
	n := len(plain)
	i := 0
	for i < n {
		// Skip non-letters.
		for i < n && !isASCIIWordStart(plain[i]) {
			i++
		}
		if i >= n {
			break
		}
		start := i
		hasUpper := false
		for i < n {
			b := plain[i]
			if b >= 'a' && b <= 'z' {
				i++
				continue
			}
			if b >= 'A' && b <= 'Z' {
				hasUpper = true
				i++
				continue
			}
			// Allow internal apostrophe in contractions (e.g., "don't", "o'clock").
			if b == '\'' && i+1 < n && isASCIIWordStart(plain[i+1]) {
				i++
				continue
			}
			break
		}
		tok := plain[start:i]
		if len(tok) == 0 {
			continue
		}
		ca.recordBodyWord(tok, !hasUpper)
	}
}

func isASCIIWordStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func (ca *CorpusAccumulator) recordBodyWord(tok string, isAllLower bool) {
	canon, _ := alphabet.FoldString(tok, ca.canonScratch[:0])
	if len(canon) < ca.minLen || len(canon) > ca.maxLen {
		return
	}
	ca.tokensSeen++
	key := alphabet.CanonToASCII(canon)

	rec, exists := ca.entries[key]
	if !exists {
		disp := tok
		var lc, uc uint64
		if isAllLower {
			disp = key
			lc = 1
		} else {
			uc = 1
		}
		ca.entries[key] = &entryRecord{
			display:    disp,
			count:      1,
			lowerCount: lc,
			upperCount: uc,
			titleTier:  TitleTier(disp),
		}
		return
	}
	rec.count++
	if isAllLower {
		rec.lowerCount++
		// MediaWiki capitalizes every article title, so compare body-text lowercase vs capitalized counts
		// to distinguish common nouns ("pastry", "apple") from proper nouns ("Idaho", "Einstein").
		if !strings.ContainsRune(rec.display, ' ') && rec.lowerCount > rec.upperCount && !strings.ContainsRune(tok, '\'') {
			rec.display = key
		}
	} else {
		rec.upperCount++
	}
}

// pruneLowCountTokens trims non-title singleton noise tokens if memory approaches maxVocab.
func (ca *CorpusAccumulator) pruneLowCountTokens() {
	for k, rec := range ca.entries {
		if !rec.isTitle && rec.count <= 1 {
			delete(ca.entries, k)
		}
	}
}

// RankedEntry represents a finalized entry ready for TSV export or .wld compilation.
type RankedEntry struct {
	Display string
	Count   uint64
	Def     string
}

// Finalize filters, ranks, and exports accumulated entries.
func (ca *CorpusAccumulator) Finalize(minCount uint64, maxEntries int) ([]RankedEntry, uint64) {
	if minCount == 0 {
		minCount = 1
	}
	list := make([]RankedEntry, 0, len(ca.entries))
	for _, rec := range ca.entries {
		if rec.count < minCount {
			continue
		}
		// Reject entries that still have control chars or leading/trailing whitespace.
		disp := strings.TrimSpace(rec.display)
		if disp == "" || hasControlChar(disp) {
			continue
		}
		list = append(list, RankedEntry{
			Display: disp,
			Count:   rec.count,
			Def:     rec.def,
		})
	}

	slices.SortFunc(list, func(a, b RankedEntry) int {
		if a.Count != b.Count {
			if a.Count > b.Count {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Display, b.Display)
	})

	if maxEntries > 0 && len(list) > maxEntries {
		list = list[:maxEntries]
	}

	var maxCount uint64
	if len(list) > 0 {
		maxCount = list[0].Count
	}
	return list, maxCount
}

func hasControlChar(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// BuildWLDEntries converts ranked entries into wld.EntryInput slices with quantized log-frequencies.
func BuildWLDEntries(ranked []RankedEntry, maxCount uint64, hasFreqs bool) []wld.EntryInput {
	out := make([]wld.EntryInput, len(ranked))
	for i, r := range ranked {
		var lf uint16
		if hasFreqs && maxCount > 0 {
			lf = alphabet.QuantizeFreq(float64(r.Count), float64(maxCount))
		}
		var defs []wld.DefinitionRecord
		if r.Def != "" {
			defs = []wld.DefinitionRecord{{Text: r.Def, Format: wld.DefFormatPlain}}
		}
		out[i] = wld.EntryInput{
			Display:     r.Display,
			LogFreq:     lf,
			Definitions: defs,
		}
	}
	return out
}

// WriteTSV writes ranked entries as tab-separated "display\tcount" (or "display" when titles-only).
func WriteTSV(path string, ranked []RankedEntry, includeCounts bool) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	bw := bufio.NewWriterSize(f, 256*1024)
	for _, r := range ranked {
		if includeCounts {
			if _, err := fmt.Fprintf(bw, "%s\t%d\n", r.Display, r.Count); err != nil {
				_ = f.Close()
				return err
			}
		} else {
			if _, err := fmt.Fprintf(bw, "%s\n", r.Display); err != nil {
				_ = f.Close()
				return err
			}
		}
	}
	if err := bw.Flush(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
