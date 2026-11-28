package lookup

import (
	"context"
	"strings"
	"testing"

	"wordlawn/pkg/wld"
)

func TestURLValidationSecurity(t *testing.T) {
	validTemplates := []string{
		"https://www.onelook.com/?w={entry}",
		"https://en.wiktionary.org/wiki/{entry}",
		"http://example.org/search?q={entry}&lang=en",
	}
	for _, tpl := range validTemplates {
		if err := ValidateURLTemplate(tpl); err != nil {
			t.Fatalf("ValidateURLTemplate(%q) failed: %v", tpl, err)
		}
	}

	badTemplates := []string{
		"",
		"javascript:alert({entry})",
		"file:///etc/passwd?q={entry}",
		"https://{entry}.evil.com/path",
		"https://user:pass@example.com/{entry}",
		"https://example.com/no-placeholder",
		"https://example.com/{entry} with space",
		"https://example.com/{entry}\u202e",
		`https://example.com/"{entry}"`,
	}
	for _, tpl := range badTemplates {
		if err := ValidateURLTemplate(tpl); err == nil {
			t.Fatalf("ValidateURLTemplate(%q): expected rejection", tpl)
		}
	}

	if _, err := ValidateExternalURL("mailto:test@example.com", true); err != nil {
		t.Fatalf("expected mailto allowed when allowMailto=true: %v", err)
	}
	if _, err := ValidateExternalURL("mailto:test@example.com", false); err == nil {
		t.Fatal("expected mailto rejected when allowMailto=false")
	}
}

func TestRTFSanitizationAndLookup(t *testing.T) {
	rawHTML, plain := RenderDefinition(`{\rtf1\ansi {\b pastry} <script>alert(1)</script>\par {\i baked dough}}`, wld.DefFormatRTF)
	if strings.Contains(rawHTML, "<script>") {
		t.Fatalf("XSS script tag not escaped: %q", rawHTML)
	}
	if !strings.Contains(rawHTML, "<b>pastry</b>") || !strings.Contains(rawHTML, "<i>baked dough</i>") {
		t.Fatalf("unexpected sanitized RTF HTML: %q", rawHTML)
	}
	if !strings.Contains(plain, "pastry") || !strings.Contains(plain, "baked dough") {
		t.Fatalf("unexpected plain text: %q", plain)
	}

	wldBytes, err := wld.BuildBytes([]wld.EntryInput{
		{Display: "pastry", Definitions: []wld.DefinitionRecord{{Qualifier: "n.", Text: "baked dough", Format: wld.DefFormatPlain}}},
	}, wld.BuildOptions{})
	if err != nil {
		t.Fatalf("BuildBytes: %v", err)
	}
	d, err := wld.OpenBytes(wldBytes, "core")
	if err != nil {
		t.Fatalf("OpenBytes: %v", err)
	}
	defer d.Close()

	res, err := Lookup(context.Background(), "Pastry", []*wld.Dictionary{d}, Options{})
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if len(res.Definitions) != 1 || res.Definitions[0].PlainText != "baked dough" {
		t.Fatalf("unexpected definitions: %+v", res.Definitions)
	}
	if len(res.WebLinks) == 0 || !strings.Contains(res.WebLinks[0].URL, "Pastry") {
		t.Fatalf("unexpected web links: %+v", res.WebLinks)
	}
}
