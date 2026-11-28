package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"wordlawn/pkg/alphabet"
	"wordlawn/pkg/wld"
)

func TestUserAgentValidationAndFormat(t *testing.T) {
	if _, err := ValidateURL("https://example.com/wordlawn"); err != nil {
		t.Fatalf("expected valid URL: %v", err)
	}
	if _, err := ValidateURL("ftp://example.com"); err == nil {
		t.Fatal("expected error for ftp URL")
	}
	if _, err := ValidateEmail("puzzle@example.com"); err != nil {
		t.Fatalf("expected valid email: %v", err)
	}
	if _, err := ValidateEmail("User <puzzle@example.com>"); err == nil {
		t.Fatal("expected error for non-bare email")
	}
	ua := FormatUserAgent("https://example.com", "puzzle@example.com")
	if !strings.HasPrefix(ua, "WordlawnDictionary/") || !strings.Contains(ua, "https://example.com; puzzle@example.com") {
		t.Fatalf("unexpected User-Agent: %q", ua)
	}

	in := bufio.NewReader(strings.NewReader("bad-url\nhttps://example.com\nbad-email\npuzzle@example.com\n"))
	var out bytes.Buffer
	gotUA, err := PromptUserAgent(in, &out)
	if err != nil {
		t.Fatalf("PromptUserAgent: %v", err)
	}
	if gotUA != ua {
		t.Fatalf("PromptUserAgent = %q, want %q", gotUA, ua)
	}
}

func TestResolveFullDumpSkipsIncompleteAndSortsShardsNumerically(t *testing.T) {
	var wantUA = FormatUserAgent("https://example.com", "user@example.com")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != wantUA {
			t.Errorf("missing/wrong User-Agent on %s: %q", r.URL.Path, r.Header.Get("User-Agent"))
		}
		switch r.URL.Path {
		case "/enwiki/":
			w.Write([]byte(`<a href="20261001/">20261001/</a><a href="20261101/">20261101/</a><a href="20261120/">20261120/</a>`))
		case "/enwiki/20261120/":
			// Incomplete dump directory (no pages-articles files yet).
			w.Write([]byte(`<a href="enwiki-20261120-abstract.xml.gz">abstract</a>`))
		case "/enwiki/20261101/":
			w.Write([]byte(`
				<a href="enwiki-20261101-pages-articles.xml.bz2">monolithic</a>
				<a href="enwiki-20261101-pages-articles-multistream.xml.bz2">multi-mono</a>
				<a href="enwiki-20261101-pages-articles-multistream-index1.txt-p1p41242.bz2">idx</a>
				<a href="enwiki-20261101-pages-meta-history1.xml-p1p100.bz2">history</a>
				<a href="enwiki-20261101-pages-articles10.xml-p500p999.bz2">shard10</a>
				<a href="enwiki-20261101-pages-articles2.xml-p100p499.bz2">shard2</a>
				<a href="enwiki-20261101-pages-articles1.xml-p1p99.bz2">shard1</a>
			`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewWikimediaClient(wantUA)
	client.RequestDelay = 0
	plan, err := client.ResolveDumpURLs(context.Background(), srv.URL+"/enwiki/", modeFull)
	if err != nil {
		t.Fatalf("ResolveDumpURLs: %v", err)
	}
	if plan.Date != "20261101" {
		t.Fatalf("Date = %q, want 20261101", plan.Date)
	}
	if len(plan.URLs) != 3 {
		t.Fatalf("got %d URLs (%v), want exactly 3 non-overlapping shards", len(plan.URLs), plan.URLs)
	}
	// Verify numeric shard order: 1, 2, 10.
	wantOrder := []string{"pages-articles1.xml", "pages-articles2.xml", "pages-articles10.xml"}
	for i, sub := range wantOrder {
		if !strings.Contains(plan.URLs[i], sub) {
			t.Fatalf("URL[%d] = %q, want substring %q", i, plan.URLs[i], sub)
		}
	}

	if _, err := client.ResolveDumpURLs(context.Background(), srv.URL+"/enwiki/20261101/enwiki-20261101-pages-meta-history1.xml.bz2", modeFull); err == nil {
		t.Fatal("expected history dump URL to be rejected")
	}
}

func TestSequentialDownloadPipelineEnforcesSingleConnectionAndBuildsWLD(t *testing.T) {
	shard1XML := `<mediawiki>
<page><title>New Hampshire</title><ns>0</ns><revision><text>{{Infobox state|name=NH}}'''New Hampshire''' is a state in [[New England]]. It borders [[Vermont]] and [[Maine]].&lt;ref&gt;Citation noise&lt;/ref&gt;[[Category:US states]]</text></revision></page>
<page><title>Talk:New Hampshire</title><ns>1</ns><revision><text>talkpageword should be ignored</text></revision></page>
<page><title>Galaxy Quest (film)</title><ns>0</ns><revision><text>'''Galaxy Quest''' is a comedy science fiction film about actors in space. Many fans love [[New Hampshire]] and comedy films.</text></revision></page>
<page><title>NH</title><ns>0</ns><revision><text>#REDIRECT [[New Hampshire]]</text></revision></page>
</mediawiki>`

	shard2XML := `<mediawiki>
<page><title>Pastry</title><ns>0</ns><revision><text>'''Pastry''' is baked food made with a dough of flour, water, and shortening. A stray pastry is still delicious pastry.</text></revision></page>
<page><title>Stray</title><ns>0</ns><revision><text>A stray animal or stray cat wanders through [[New Hampshire]] looking for pastry and [[Galaxy Quest]].</text></revision></page>
</mediawiki>`

	gzBytes := func(s string) []byte {
		var buf bytes.Buffer
		gw := gzip.NewWriter(&buf)
		_, _ = gw.Write([]byte(s))
		_ = gw.Close()
		return buf.Bytes()
	}

	var (
		activeReqs atomic.Int32
		peakReqs   atomic.Int32
		seen429    atomic.Bool
		wantUA     = FormatUserAgent("https://example.com", "solver@example.com")
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != wantUA {
			t.Errorf("request %s missing expected User-Agent: got %q", r.URL.Path, r.Header.Get("User-Agent"))
		}
		cur := activeReqs.Add(1)
		for {
			prev := peakReqs.Load()
			if cur <= prev || peakReqs.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
		defer activeReqs.Add(-1)

		switch r.URL.Path {
		case "/enwiki/20261101/":
			w.Write([]byte(`
				<a href="enwiki-20261101-pages-articles1.xml-p1p50.gz">s1</a>
				<a href="enwiki-20261101-pages-articles2.xml-p51p99.gz">s2</a>
			`))
		case "/enwiki/20261101/enwiki-20261101-pages-articles1.xml-p1p50.gz":
			if !seen429.Swap(true) {
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			w.Write(gzBytes(shard1XML))
		case "/enwiki/20261101/enwiki-20261101-pages-articles2.xml-p51p99.gz":
			w.Write(gzBytes(shard2XML))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	workDir := t.TempDir()
	outWLD := filepath.Join(t.TempDir(), "wiki-out.wld")

	stdin := strings.NewReader("https://example.com\nsolver@example.com\ny\n")
	var stdout, stderr bytes.Buffer
	code := run([]string{
		"-u", srv.URL + "/enwiki/20261101/",
		"-o", outWLD,
		"--work-dir", workDir,
		"--defs",
		"--delay", "0s",
		"--min-count", "1",
	}, stdin, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run exited %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}

	if peakReqs.Load() != 1 {
		t.Fatalf("Wikimedia ToU violation: peak concurrent HTTP requests = %d, want 1", peakReqs.Load())
	}

	// Verify downloaded shards were cleaned up after processing.
	remaining, err := os.ReadDir(workDir)
	if err != nil {
		t.Fatalf("ReadDir(workDir): %v", err)
	}
	if len(remaining) != 0 {
		t.Fatalf("expected downloaded shards to be deleted, found %d entries", len(remaining))
	}

	// Output filename must enforce dump date.
	expectedOut := EnsureOutputFilename(outWLD, "enwiki", "20261101", false)
	d, err := wld.Open(expectedOut)
	if err != nil {
		t.Fatalf("wld.Open(%q): %v", expectedOut, err)
	}
	defer d.Close()

	if !d.HasFrequencies() {
		t.Fatal("expected full-mode Wikipedia .wld to have HasFrequencies() == true")
	}
	if !d.HasDefinitions() {
		t.Fatal("expected --defs Wikipedia .wld to have HasDefinitions() == true")
	}

	// Verify disambiguator stripped ("Galaxy Quest"), phrase frequency, lowercase common word ("pastry"),
	// talk-namespace exclusion, and lead-sentence definition.
	hasEntry := func(canon string) (string, uint16, []wld.DefinitionRecord, bool) {
		for id := wld.WordID(0); id < wld.WordID(d.WordCount()); id++ {
			if alphabet.CanonToASCII(d.CanonBytes(id)) == canon {
				defs, _ := d.Definitions(id)
				return d.DisplayString(id), d.LogFreq(id), defs, true
			}
		}
		return "", 0, nil, false
	}

	if disp, _, defs, ok := hasEntry("newhampshire"); !ok || disp != "New Hampshire" || len(defs) == 0 {
		t.Fatalf("expected 'New Hampshire' with definition, got ok=%v disp=%q defs=%+v", ok, disp, defs)
	}
	if disp, _, _, ok := hasEntry("galaxyquest"); !ok || disp != "Galaxy Quest" {
		t.Fatalf("expected disambiguator-stripped 'Galaxy Quest', got ok=%v disp=%q", ok, disp)
	}
	if disp, _, _, ok := hasEntry("pastry"); !ok || disp != "pastry" {
		t.Fatalf("expected common word 'pastry' in lowercase, got ok=%v disp=%q", ok, disp)
	}
	if _, _, _, ok := hasEntry("talkpageword"); ok {
		t.Fatal("expected ns=1 talk page content to be excluded")
	}
}

func TestLocalPageTitlesMode(t *testing.T) {
	dir := t.TempDir()
	inPath := filepath.Join(dir, "enwiki-20261116-all-titles-in-ns-0.gz")
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	_, _ = gw.Write([]byte("page_title\nGalaxy_Quest\ngalaxyquest\nWest_Hall\nWesthall\nGalaxy_Quest_2\n"))
	_ = gw.Close()
	if err := os.WriteFile(inPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	outPath := filepath.Join(dir, "titles-20261116.wld")
	var stdout, stderr bytes.Buffer
	code := run([]string{"--mode", "titles", "-o", outPath, inPath}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("titles mode exited %d: %s", code, stderr.String())
	}

	d, err := wld.Open(outPath)
	if err != nil {
		t.Fatalf("wld.Open: %v", err)
	}
	defer d.Close()

	if d.HasFrequencies() {
		t.Fatal("expected titles mode to have HasFrequencies() == false")
	}
	if d.WordCount() != 2 {
		t.Fatalf("expected 2 deduplicated canonical entries (Galaxy Quest, West Hall), got %d", d.WordCount())
	}
}
