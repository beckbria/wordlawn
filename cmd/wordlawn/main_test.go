package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"wordlawn"
	"wordlawn/build"
	"wordlawn/cmd/wordlawn/app"
)

// TestWailsServiceBindingsAndEmbeddedAssets verifies that every exported Go service method matches
// the exact FQN contract in frontend/src/lib/bindings.ts, and that embedded assets serve cleanly.
func TestWailsServiceBindingsAndEmbeddedAssets(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	state, err := app.NewState(cfgPath, app.NoopBridge{})
	if err != nil {
		t.Fatalf("NewState: %v", err)
	}
	defer state.Close()

	dictSvc, toolsSvc, searchSvc, lookupSvc, profileSvc, services := newServices(state)
	assetHandler := application.AssetFileServerFS(assets)

	_ = application.New(application.Options{
		Name:     "WordlawnTest",
		Services: services,
		Assets: application.AssetOptions{
			Handler: assetHandler,
		},
	})

	bindings := application.NewBindings(nil, nil)
	for _, svc := range services {
		if err := bindings.Add(svc); err != nil {
			t.Fatalf("bindings.Add: %v", err)
		}
	}

	expectedFQNs := []string{
		"wordlawn/cmd/wordlawn/app.DictionaryService.ListDictionaries",
		"wordlawn/cmd/wordlawn/app.DictionaryService.SetEnabled",
		"wordlawn/cmd/wordlawn/app.DictionaryService.SetAlias",
		"wordlawn/cmd/wordlawn/app.DictionaryService.ReorderDictionaries",
		"wordlawn/cmd/wordlawn/app.DictionaryService.BrowseAndAddDictionaries",
		"wordlawn/cmd/wordlawn/app.DictionaryService.BrowseAndAddDirectory",
		"wordlawn/cmd/wordlawn/app.DictionaryService.RemoveDictionary",
		"wordlawn/cmd/wordlawn/app.DictionaryService.OpenDictionaryDirectory",
		"wordlawn/cmd/wordlawn/app.DictionaryService.GetDictionaryWords",
		"wordlawn/cmd/wordlawn/app.ToolsService.BrowseInputDictionarySource",
		"wordlawn/cmd/wordlawn/app.ToolsService.BrowseFrequencyFile",
		"wordlawn/cmd/wordlawn/app.ToolsService.BrowseSaveWLDFile",
		"wordlawn/cmd/wordlawn/app.ToolsService.BuildDictionary",
		"wordlawn/cmd/wordlawn/app.SearchService.ValidateQuery",
		"wordlawn/cmd/wordlawn/app.SearchService.StartSearch",
		"wordlawn/cmd/wordlawn/app.SearchService.CancelSearch",
		"wordlawn/cmd/wordlawn/app.LookupService.GetDefinitions",
		"wordlawn/cmd/wordlawn/app.LookupService.OpenWebLookup",
		"wordlawn/cmd/wordlawn/app.LookupService.OpenExternalURL",
		"wordlawn/cmd/wordlawn/app.ProfileService.GetConfig",
		"wordlawn/cmd/wordlawn/app.ProfileService.UpdateConfig",
		"wordlawn/cmd/wordlawn/app.ProfileService.ResetConfig",
	}

	for _, fqn := range expectedFQNs {
		if bm := bindings.Get(&application.CallOptions{MethodName: fqn}); bm == nil {
			t.Errorf("missing expected Wails bound method FQN: %s", fqn)
		}
	}

	var actualFQNs []string
	for _, inst := range []any{dictSvc, toolsSvc, searchSvc, lookupSvc, profileSvc} {
		rt := reflect.TypeOf(inst)
		elem := rt.Elem()
		prefix := elem.PkgPath() + "." + elem.Name() + "."
		for i := 0; i < rt.NumMethod(); i++ {
			actualFQNs = append(actualFQNs, prefix+rt.Method(i).Name)
		}
	}
	wantSorted := slices.Clone(expectedFQNs)
	slices.Sort(wantSorted)
	slices.Sort(actualFQNs)
	if !slices.Equal(actualFQNs, wantSorted) {
		t.Fatalf("bound service FQN mismatch:\n got: %v\nwant: %v", actualFQNs, wantSorted)
	}

	bindingsTS, err := os.ReadFile(filepath.Join("frontend", "src", "lib", "bindings.ts"))
	if err != nil {
		t.Fatalf("ReadFile(bindings.ts): %v", err)
	}
	fqnRe := regexp.MustCompile(`wordlawn/cmd/wordlawn/app\.[A-Za-z0-9_]+\.[A-Za-z0-9_]+`)
	tsMatches := fqnRe.FindAllString(string(bindingsTS), -1)
	slices.Sort(tsMatches)
	tsFQNs := slices.Compact(tsMatches)
	if !slices.Equal(tsFQNs, actualFQNs) {
		t.Fatalf("frontend bindings.ts FQN drift:\nbindings.ts: %v\nGo services: %v", tsFQNs, actualFQNs)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	assetHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK serving embedded '/', got %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "<title>Wordlawn</title>") {
		t.Fatalf("unexpected embedded index.html body: %s", body)
	}
	if !strings.Contains(body, "script-src 'self'") {
		t.Fatalf("expected strict CSP script-src 'self' in index.html")
	}

	pngMagic := "\x89PNG\r\n\x1a\n"
	if len(build.AppIcon) < len(pngMagic) || string(build.AppIcon[:len(pngMagic)]) != pngMagic {
		t.Fatalf("expected embedded build.AppIcon to be a valid PNG, got %d bytes", len(build.AppIcon))
	}
	iconReq := httptest.NewRequest(http.MethodGet, "/icon.png", nil)
	iconRec := httptest.NewRecorder()
	assetHandler.ServeHTTP(iconRec, iconReq)
	if iconRec.Code != http.StatusOK || !strings.HasPrefix(iconRec.Body.String(), pngMagic) {
		t.Fatalf("expected valid PNG from embedded '/icon.png', got status %d", iconRec.Code)
	}

	bootReq := httptest.NewRequest(http.MethodGet, "/boot.js", nil)
	bootRec := httptest.NewRecorder()
	assetHandler.ServeHTTP(bootRec, bootReq)
	if bootRec.Code != http.StatusOK || !strings.Contains(bootRec.Body.String(), "wordlawn:boot") {
		t.Fatalf("unexpected embedded '/boot.js' response: status=%d body=%s", bootRec.Code, bootRec.Body.String())
	}

	if wordlawn.Version == "" {
		t.Fatal("expected non-empty wordlawn.Version")
	}
}
