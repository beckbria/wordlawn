package main

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"wordlawn/pkg/wld"
)

// DeriveDumpBase strips common archive/XML extensions from inputName
// (e.g., "english-wordnet-2025-plus.xml.gz" -> "english-wordnet-2025-plus").
func DeriveDumpBase(inputName string) string {
	base := filepath.Base(strings.TrimSpace(inputName))
	for _, suffix := range []string{".gz", ".bz2", ".xz", ".xml", ".zip"} {
		if len(base) > len(suffix) && strings.EqualFold(base[len(base)-len(suffix):], suffix) {
			base = base[:len(base)-len(suffix)]
		}
	}
	if base == "" || base == "." || base == "/" {
		return "english-wordnet"
	}
	return base
}

// DeriveOutputFilename derives the output filename from the input dump filename
// (".wld" by default, or ".txt" when txtOnly is true).
func DeriveOutputFilename(inputName, requestedOutput string, txtOnly bool) string {
	wantExt := ".wld"
	if txtOnly {
		wantExt = ".txt"
	}
	if trimmed := strings.TrimSpace(requestedOutput); trimmed != "" {
		ext := filepath.Ext(trimmed)
		if strings.EqualFold(ext, wantExt) {
			return trimmed
		}
		if strings.EqualFold(ext, ".txt") || strings.EqualFold(ext, ".wld") {
			return strings.TrimSuffix(trimmed, ext) + wantExt
		}
		return trimmed + wantExt
	}
	return DeriveDumpBase(inputName) + wantExt
}

type lexEntry struct {
	lemma      string
	pos        string
	forms      []string
	synsetIDs  []string
}

type synsetDef struct {
	pos  string
	text string
}

// ExtractEntriesFromFile streams an Open English WordNet LMF XML dump (.xml or .xml.gz)
// and returns wld.EntryInput records containing all lemmas, inflected forms, and optional definitions.
func ExtractEntriesFromFile(ctx context.Context, path string, includeDefs bool) ([]wld.EntryInput, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open %s: %w", path, err)
	}
	defer f.Close()

	br := bufio.NewReaderSize(f, 64*1024)
	magic, _ := br.Peek(2)

	var reader io.Reader = br
	if (len(magic) >= 2 && magic[0] == 0x1f && magic[1] == 0x8b) || strings.HasSuffix(strings.ToLower(path), ".gz") {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return nil, fmt.Errorf("failed to open gzip stream %s: %w", path, err)
		}
		defer gz.Close()
		reader = gz
	}

	return ExtractEntriesFromLMFXML(ctx, bufio.NewReaderSize(reader, 256*1024), includeDefs)
}

// ExtractEntriesFromLMFXML parses a WordNet LMF XML stream into EntryInput records, linking each
// LexicalEntry's <Sense synset="..."/> elements to their corresponding <Synset><Definition> text.
func ExtractEntriesFromLMFXML(ctx context.Context, r io.Reader, includeDefs bool) ([]wld.EntryInput, error) {
	dec := xml.NewDecoder(r)
	dec.Strict = false

	var (
		lexEntries   []lexEntry
		synsetDefs   = make(map[string]synsetDef, 120000)
		inLexEntry   bool
		curLex       lexEntry
		inSynset     bool
		curSynsetID  string
		curSynsetPOS string
		inDef        bool
		defBuf       strings.Builder
		tokCount     int
	)

	for {
		tokCount++
		if tokCount&0xFFFF == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}

		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("XML parse error: %w", err)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "LexicalEntry":
				inLexEntry = true
				curLex = lexEntry{}
			case "Lemma":
				if inLexEntry {
					curLex.lemma = strings.TrimSpace(getAttr(t.Attr, "writtenForm"))
					curLex.pos = normalizePOS(getAttr(t.Attr, "partOfSpeech"))
				}
			case "Form":
				if inLexEntry {
					if form := strings.TrimSpace(getAttr(t.Attr, "writtenForm")); form != "" {
						curLex.forms = append(curLex.forms, form)
					}
				}
			case "Sense":
				if inLexEntry && includeDefs {
					if sid := strings.TrimSpace(getAttr(t.Attr, "synset")); sid != "" {
						curLex.synsetIDs = append(curLex.synsetIDs, sid)
					}
				}
			case "Synset":
				if includeDefs {
					inSynset = true
					curSynsetID = strings.TrimSpace(getAttr(t.Attr, "id"))
					curSynsetPOS = normalizePOS(getAttr(t.Attr, "partOfSpeech"))
				}
			case "Definition":
				if inSynset && includeDefs {
					inDef = true
					defBuf.Reset()
				}
			}
		case xml.CharData:
			if inDef {
				defBuf.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "LexicalEntry":
				if inLexEntry && (curLex.lemma != "" || len(curLex.forms) > 0) {
					lexEntries = append(lexEntries, curLex)
				}
				inLexEntry = false
			case "Definition":
				if inDef && curSynsetID != "" {
					if text := strings.TrimSpace(defBuf.String()); text != "" {
						if _, exists := synsetDefs[curSynsetID]; !exists {
							synsetDefs[curSynsetID] = synsetDef{pos: curSynsetPOS, text: text}
						}
					}
				}
				inDef = false
			case "Synset":
				inSynset = false
				curSynsetID = ""
				curSynsetPOS = ""
				inDef = false
			}
		}
	}

	// Merge words and deduplicate definitions per display string while preserving encounter order.
	byDisplay := make(map[string]int, len(lexEntries))
	defSeen := make(map[string]map[string]struct{})
	entries := make([]wld.EntryInput, 0, len(lexEntries))

	addWord := func(word string, defs []wld.DefinitionRecord) {
		if word == "" {
			return
		}
		idx, exists := byDisplay[word]
		if !exists {
			idx = len(entries)
			byDisplay[word] = idx
			entries = append(entries, wld.EntryInput{Display: word})
		}
		if len(defs) == 0 {
			return
		}
		seen := defSeen[word]
		if seen == nil {
			seen = make(map[string]struct{}, len(defs))
			defSeen[word] = seen
		}
		for _, d := range defs {
			key := d.Qualifier + "\x00" + d.Text
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			entries[idx].Definitions = append(entries[idx].Definitions, d)
		}
	}

	for _, le := range lexEntries {
		var defs []wld.DefinitionRecord
		if includeDefs && len(le.synsetIDs) > 0 {
			defs = make([]wld.DefinitionRecord, 0, len(le.synsetIDs))
			for _, sid := range le.synsetIDs {
				sd, ok := synsetDefs[sid]
				if !ok || sd.text == "" {
					continue
				}
				pos := sd.pos
				if pos == "" {
					pos = le.pos
				}
				defs = append(defs, wld.DefinitionRecord{
					Qualifier: pos,
					Text:      sd.text,
					Format:    wld.DefFormatPlain,
				})
			}
		}
		if le.lemma != "" {
			addWord(le.lemma, defs)
		}
		for _, form := range le.forms {
			if form == le.lemma {
				continue
			}
			var formDefs []wld.DefinitionRecord
			if includeDefs && le.lemma != "" {
				formDefs = []wld.DefinitionRecord{{
					Qualifier: le.pos,
					Text:      fmt.Sprintf("inflected form of %s", le.lemma),
					Format:    wld.DefFormatPlain,
				}}
			}
			addWord(form, formDefs)
		}
	}

	return entries, nil
}

func normalizePOS(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "n", "noun":
		return "n."
	case "v", "verb":
		return "v."
	case "a", "s", "adj", "adjective":
		return "adj."
	case "r", "adv", "adverb":
		return "adv."
	default:
		return strings.TrimSpace(raw)
	}
}

func getAttr(attrs []xml.Attr, name string) string {
	for _, a := range attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}
