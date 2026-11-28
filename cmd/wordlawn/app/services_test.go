package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"wordlawn/pkg/lookup"
	"wordlawn/pkg/profile"
	"wordlawn/pkg/wld"
)

type mockEvent struct {
	name string
	data any
}

type mockBridge struct {
	mu          sync.Mutex
	events      []mockEvent
	openedURLs  []string
	openedDirs  []string
	pickDicts   []string
	completeCh  chan SearchCompleteEvent
}

func newMockBridge() *mockBridge {
	return &mockBridge{completeCh: make(chan SearchCompleteEvent, 8)}
}

func (m *mockBridge) EmitEvent(name string, data any) {
	m.mu.Lock()
	m.events = append(m.events, mockEvent{name: name, data: data})
	m.mu.Unlock()
	if name == EventSearchComplete {
		if ev, ok := data.(SearchCompleteEvent); ok {
			select {
			case m.completeCh <- ev:
			default:
			}
		}
	}
}

func (m *mockBridge) OpenURL(u string) error {
	m.mu.Lock()
	m.openedURLs = append(m.openedURLs, u)
	m.mu.Unlock()
	return nil
}

func (m *mockBridge) OpenDirectory(dir string) error {
	m.mu.Lock()
	m.openedDirs = append(m.openedDirs, dir)
	m.mu.Unlock()
	return nil
}

func (m *mockBridge) PickDictionaryFiles() ([]string, error)                { return m.pickDicts, nil }
func (m *mockBridge) PickDictionaryDirectory() (string, error)              { return "", nil }
func (m *mockBridge) PickInputSourceFile() (string, error)                  { return "", nil }
func (m *mockBridge) PickFrequencyFile() (string, error)                    { return "", nil }
func (m *mockBridge) PickSaveDictionaryFile(string, string) (string, error) { return "", nil }

func makeTestWLD(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name+".wld")
	if err := wld.BuildFile(p, []wld.EntryInput{
		{Display: "held", LogFreq: 55000},
		{Display: "upheld", LogFreq: 49000},
		{Display: "stray", LogFreq: 51000},
		{Display: "pastry", LogFreq: 53000, Definitions: []wld.DefinitionRecord{{Qualifier: "n.", Text: "baked dough"}}},
	}, wld.BuildOptions{HasFreqs: true}); err != nil {
		t.Fatalf("BuildFile: %v", err)
	}
	return p
}

func TestDesktopServicesAndSearchStreaming(t *testing.T) {
	dir := t.TempDir()
	dictPath := makeTestWLD(t, dir, "core")
	cfgPath := filepath.Join(dir, "config.toml")
	t.Setenv("WORDLAWN_DICT_PATH", dir)

	bridge := newMockBridge()
	state, err := NewState(cfgPath, bridge)
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}
	defer state.Close()

	dictSvc := NewDictionaryService(state)
	searchSvc := NewSearchService(state)
	lookupSvc := NewLookupService(state)
	profileSvc := NewProfileService(state)
	defer ShutdownSearch(searchSvc)

	dicts := dictSvc.ListDictionaries()
	if len(dicts) != 1 || dicts[0].Path != dictPath {
		t.Fatalf("unexpected auto-discovered dicts: %+v", dicts)
	}

	// Live validation & query plan preview.
	val := searchSvc.ValidateQuery(ValidateRequest{Query: "X, upX"})
	if !val.Valid || !val.IsMultiSlot || !strings.Contains(val.PlanExplain, "ExactProbe") {
		t.Fatalf("unexpected ValidateQuery result: %+v", val)
	}
	badVal := searchSvc.ValidateQuery(ValidateRequest{Query: "*ing"})
	if badVal.Valid || !strings.Contains(badVal.Hint, ".*") {
		t.Fatalf("expected helpful error on *ing, got %+v", badVal)
	}

	// Client-generated searchId correlation.
	gotID := searchSvc.StartSearch(SearchRequest{
		SearchID: 42,
		Query:    "X, p<X> & !pX",
		SortMode: "freq",
	})
	if gotID != 42 {
		t.Fatalf("StartSearch returned %d, want 42", gotID)
	}
	select {
	case done := <-bridge.completeCh:
		if done.SearchID != 42 || done.TotalMatches != 1 || !done.IsMultiSlot {
			t.Fatalf("unexpected SearchCompleteEvent: %+v", done)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for search:complete")
	}

	// Definition lookup + validated web lookup.
	defRes, err := lookupSvc.GetDefinitions(context.Background(), "pastry")
	if err != nil || len(defRes.Definitions) != 1 || defRes.Definitions[0].PlainText != "baked dough" {
		t.Fatalf("GetDefinitions(pastry) = (%+v, %v)", defRes, err)
	}
	if _, err := lookupSvc.OpenWebLookup("pastry", "onelook"); err != nil {
		t.Fatalf("OpenWebLookup: %v", err)
	}

	// OpenDictionaryDirectory resolves strictly from registered ID.
	if err := dictSvc.OpenDictionaryDirectory(dicts[0].ID); err != nil {
		t.Fatalf("OpenDictionaryDirectory: %v", err)
	}
	if err := dictSvc.OpenDictionaryDirectory("/etc/passwd"); err == nil {
		t.Fatal("expected OpenDictionaryDirectory to reject raw path/unknown ID")
	}

	// Concurrent search + dictionary removal verifies mmap reference-counting safety under -race.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			searchSvc.StartSearch(SearchRequest{Query: "X, upX"})
		}
	}()
	if _, err := dictSvc.RemoveDictionary(dicts[0].ID); err != nil {
		t.Fatalf("RemoveDictionary: %v", err)
	}
	wg.Wait()
	ShutdownSearch(searchSvc)

	// ProfileService validates web templates & CSS breakout characters in fonts.
	badProvs := []lookup.WebProvider{{ID: "evil", Name: "Evil", URLTemplate: "javascript:alert({entry})"}}
	if _, err := profileSvc.UpdateConfig(ConfigPatch{WebProviders: &badProvs}); err == nil {
		t.Fatal("expected UpdateConfig to reject javascript: URLTemplate")
	}
	dirtyFonts := profile.FontConfig{UIFont: `Inter; background:url(x)`, BaseSize: 15}
	updated, err := profileSvc.UpdateConfig(ConfigPatch{Fonts: &dirtyFonts})
	if err != nil {
		t.Fatalf("UpdateConfig fonts: %v", err)
	}
	if strings.ContainsAny(updated.Fonts.UIFont, `;(){}\"'`) {
		t.Fatalf("CSS breakout characters not stripped: %q", updated.Fonts.UIFont)
	}
}

func TestServerModeBlocksHostIO(t *testing.T) {
	dir := t.TempDir()
	_ = makeTestWLD(t, dir, "core")
	t.Setenv("WORDLAWN_DICT_PATH", dir)

	bridge := newMockBridge()
	state, err := NewStateWithOptions(filepath.Join(dir, "config.toml"), bridge, true)
	if err != nil {
		t.Fatalf("NewStateWithOptions: %v", err)
	}
	defer state.Close()

	dictSvc := NewDictionaryService(state)
	toolsSvc := NewToolsService(state)
	lookupSvc := NewLookupService(state)
	profileSvc := NewProfileService(state)

	dicts := dictSvc.ListDictionaries()
	if len(dicts) != 1 {
		t.Fatalf("expected 1 discovered dict in server mode, got %d", len(dicts))
	}

	if _, err := dictSvc.RemoveDictionary(dicts[0].ID); err == nil {
		t.Fatal("expected RemoveDictionary blocked in server mode")
	}
	if err := dictSvc.OpenDictionaryDirectory(dicts[0].ID); err == nil {
		t.Fatal("expected OpenDictionaryDirectory blocked in server mode")
	}
	if _, err := lookupSvc.OpenWebLookup("pastry", "onelook"); err == nil {
		t.Fatal("expected OpenWebLookup blocked in server mode")
	}
	if err := lookupSvc.OpenExternalURL("https://example.com"); err == nil {
		t.Fatal("expected OpenExternalURL blocked in server mode")
	}
	theme := "light"
	if _, err := profileSvc.UpdateConfig(ConfigPatch{Theme: &theme}); err == nil {
		t.Fatal("expected UpdateConfig blocked in server mode")
	}

	// BuildDictionary also blocked in server mode.
	srcTxt := filepath.Join(dir, "in.txt")
	_ = os.WriteFile(srcTxt, []byte("hello\n"), 0o644)
	if _, err := toolsSvc.BuildDictionary(context.Background(), BuildDictionaryRequest{
		InputPath:  srcTxt,
		OutputPath: filepath.Join(dir, "out.wld"),
	}); err == nil {
		t.Fatal("expected BuildDictionary blocked in server mode")
	}
}
