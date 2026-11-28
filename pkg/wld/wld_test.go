package wld

import (
	"errors"
	"path/filepath"
	"testing"

	"wordlawn/pkg/alphabet"
)

func TestBuildOpenAndLookup(t *testing.T) {
	entries := []EntryInput{
		{Display: "stray", LogFreq: 45000, Definitions: []DefinitionRecord{{Qualifier: " v.", Text: "wander away"}}},
		{Display: "pastry", LogFreq: 48000, Annotation: "noun", Definitions: []DefinitionRecord{{Text: "baked dough"}}},
		{Display: "held", LogFreq: 52000},
		{Display: "upheld", LogFreq: 41000},
		{Display: "polish", LogFreq: 40000},
		{Display: "Polish", LogFreq: 47000},
		{Display: "café", LogFreq: 39000},
		{Display: "New York", LogFreq: 60000},
		{Display: "don't", LogFreq: 55000},
		// Duplicate display merges max frequency and definitions.
		{Display: "stray", LogFreq: 46000, Definitions: []DefinitionRecord{{Qualifier: " n.", Text: "lost animal"}}},
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "core.wld")
	if err := BuildFile(path, entries, BuildOptions{
		Description: "Core test dictionary",
		HasFreqs:    true,
	}); err != nil {
		t.Fatalf("BuildFile: %v", err)
	}

	d, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d.Close()

	if d.Name() != "core" {
		t.Fatalf("Name() = %q, want core", d.Name())
	}
	if d.Description() != "Core test dictionary" {
		t.Fatalf("Description() = %q", d.Description())
	}
	if d.WordCount() != 9 {
		t.Fatalf("WordCount() = %d, want 9", d.WordCount())
	}
	if !d.HasFrequencies() || !d.HasDefinitions() {
		t.Fatalf("expected HasFrequencies and HasDefinitions to be true")
	}

	t.Run("lookup prioritizes highest frequency for shared canonical key", func(t *testing.T) {
		polishCanon, _ := alphabet.ASCIIToCanon("polish")
		start, end := d.LookupRange(polishCanon)
		if end-start != 2 {
			t.Fatalf("LookupRange(polish) count = %d, want 2", end-start)
		}
		if got := d.DisplayString(start); got != "Polish" {
			t.Fatalf("highest-freq polish = %q, want Polish", got)
		}
		if got := d.DisplayString(start + 1); got != "polish" {
			t.Fatalf("second polish = %q, want polish", got)
		}
	})

	t.Run("diacritics, annotations, and merged definitions round-trip", func(t *testing.T) {
		cafeCanon, _ := alphabet.ASCIIToCanon("cafe")
		id, ok := d.LookupWord(cafeCanon)
		if !ok || d.DisplayString(id) != "café" {
			t.Fatalf("cafe lookup = (%d, %v, %q)", id, ok, d.DisplayString(id))
		}

		pastryCanon, _ := alphabet.ASCIIToCanon("pastry")
		pid, ok := d.LookupWord(pastryCanon)
		if !ok || d.DisplayString(pid) != "pastry" || d.Annotation(pid) != "noun" {
			t.Fatalf("pastry = (%v, %q, annot=%q)", ok, d.DisplayString(pid), d.Annotation(pid))
		}

		strayCanon, _ := alphabet.ASCIIToCanon("stray")
		sid, ok := d.LookupWord(strayCanon)
		if !ok || d.LogFreq(sid) != 46000 {
			t.Fatalf("stray freq = %d, want 46000", d.LogFreq(sid))
		}
		defs, err := d.Definitions(sid)
		if err != nil {
			t.Fatalf("Definitions(stray): %v", err)
		}
		if len(defs) != 2 || defs[0].Text != "wander away" || defs[1].Text != "lost animal" {
			t.Fatalf("unexpected definitions: %+v", defs)
		}
	})

	t.Run("corrupt headers rejected cleanly", func(t *testing.T) {
		if _, err := OpenBytes([]byte("BAD!"), "bad"); !errors.Is(err, ErrInvalidFormat) {
			t.Fatalf("expected ErrInvalidFormat for short buffer, got %v", err)
		}
		badMagic := make([]byte, headerSize)
		copy(badMagic, "NOPE")
		if _, err := OpenBytes(badMagic, "bad"); !errors.Is(err, ErrInvalidMagic) {
			t.Fatalf("expected ErrInvalidMagic, got %v", err)
		}
	})
}
