package main

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"wordlawn/pkg/alphabet"
	"wordlawn/pkg/wld"
)

const sampleLMFXML = `<?xml version="1.0" encoding="UTF-8"?>
<LexicalResource>
  <Lexicon id="oewn" label="Open English Wordnet" language="en">
    <LexicalEntry id="oewn-cat-n">
      <Lemma writtenForm="cat" partOfSpeech="n"/>
      <Form writtenForm="cats"/>
      <Sense id="oewn-cat-n-1" synset="oewn-02121620-n"/>
    </LexicalEntry>
    <LexicalEntry id="oewn-pastry-n">
      <Lemma writtenForm="pastry" partOfSpeech="n"/>
      <Sense id="oewn-pastry-n-1" synset="oewn-07622061-n"/>
    </LexicalEntry>
    <Synset id="oewn-02121620-n" partOfSpeech="n">
      <Definition>feline mammal usually having thick soft fur</Definition>
    </Synset>
    <Synset id="oewn-07622061-n" partOfSpeech="n">
      <Definition>any of various baked foods made of dough or batter</Definition>
    </Synset>
  </Lexicon>
</LexicalResource>`

func TestSelectLatestWordnetDumpPrefersNewestPlusGzip(t *testing.T) {
	links := []string{
		"/static/english-wordnet-2024-plus.xml.gz",
		"/static/english-wordnet-2025.xml.gz",
		"/static/english-wordnet-2025-plus.xml",
		"/static/english-wordnet-2025-plus.xml.gz",
	}
	best, err := SelectLatestWordnetDump("https://en-word.net/downloads", links)
	if err != nil {
		t.Fatalf("SelectLatestWordnetDump: %v", err)
	}
	if best.Filename != "english-wordnet-2025-plus.xml.gz" || best.Year != 2025 || !best.IsPlus || !best.IsGzip {
		t.Fatalf("unexpected candidate: %+v", best)
	}
}

func TestRemoteWordnetDownloadAndBuildWLDWithDefinitionsAndFreqs(t *testing.T) {
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	_, _ = gw.Write([]byte(sampleLMFXML))
	_ = gw.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "WordlawnDictionary/") {
			t.Errorf("missing WordlawnDictionary User-Agent: %q", r.Header.Get("User-Agent"))
		}
		switch r.URL.Path {
		case "/downloads":
			w.Write([]byte(`<a href="/files/english-wordnet-2025-plus.xml.gz">OEWN 2025 Plus</a>`))
		case "/files/english-wordnet-2025-plus.xml.gz":
			w.Write(gzBuf.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	tmpDir := t.TempDir()
	freqPath := filepath.Join(tmpDir, "freq.tsv")
	if err := os.WriteFile(freqPath, []byte("cat\t5000\npastry\t800\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	outWLD := filepath.Join(tmpDir, "wordnet.wld")

	var stdout, stderr bytes.Buffer
	code := run([]string{"-u", srv.URL + "/downloads", "--freq", freqPath, "-o", outWLD}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run exited %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}

	d, err := wld.Open(outWLD)
	if err != nil {
		t.Fatalf("wld.Open: %v", err)
	}
	defer d.Close()

	if d.WordCount() != 3 {
		t.Fatalf("WordCount = %d, want 3 (cat, cats, pastry)", d.WordCount())
	}
	if !d.HasDefinitions() {
		t.Fatal("expected WordNet .wld to contain embedded definitions")
	}
	if !d.HasFrequencies() {
		t.Fatal("expected --freq overlay to set HasFrequencies() == true")
	}

	foundCatDef := false
	for id := wld.WordID(0); id < wld.WordID(d.WordCount()); id++ {
		if alphabet.CanonToASCII(d.CanonBytes(id)) == "cat" {
			defs, err := d.Definitions(id)
			if err != nil {
				t.Fatalf("Definitions(cat): %v", err)
			}
			for _, rec := range defs {
				if rec.Qualifier == "n." && strings.Contains(rec.Text, "feline mammal") {
					foundCatDef = true
				}
			}
		}
	}
	if !foundCatDef {
		t.Fatal("expected 'cat' to carry WordNet noun definition")
	}
}
