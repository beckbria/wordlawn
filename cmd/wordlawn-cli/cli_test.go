package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"wordlawn/pkg/search"
	"wordlawn/pkg/wld"
)

func TestWordlawnCLIEndToEnd(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WORDLAWN_CONFIG", filepath.Join(dir, "config.toml"))

	corePath := filepath.Join(dir, "core.wld")
	statesPath := filepath.Join(dir, "states.wld")

	if err := wld.BuildFile(corePath, []wld.EntryInput{
		{Display: "held", LogFreq: 55000},
		{Display: "upheld", LogFreq: 49000},
		{Display: "stray", LogFreq: 51000},
		{Display: "pastry", LogFreq: 53000, Definitions: []wld.DefinitionRecord{{Qualifier: "n.", Text: "baked dough"}}},
		{Display: "late", LogFreq: 58000},
		{Display: "plate", LogFreq: 54000},
		{Display: "hairdo", LogFreq: 45000},
		{Display: "new", LogFreq: 62000},
		{Display: "hampshire", LogFreq: 58000},
	}, wld.BuildOptions{HasFreqs: true}); err != nil {
		t.Fatalf("BuildFile core: %v", err)
	}
	if err := wld.BuildFile(statesPath, []wld.EntryInput{
		{Display: "Idaho", LogFreq: 50000},
	}, wld.BuildOptions{HasFreqs: true}); err != nil {
		t.Fatalf("BuildFile states: %v", err)
	}

	t.Run("multi-slot text and JSON output", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		code := run([]string{"-d", "core=" + corePath, "X, p<X> & !pX"}, nil, &out, &errBuf)
		if code != 0 {
			t.Fatalf("exit=%d stderr=%s", code, errBuf.String())
		}
		if got := strings.TrimSpace(out.String()); got != "stray / pastry" {
			t.Fatalf("stdout = %q, want %q", got, "stray / pastry")
		}

		out.Reset()
		errBuf.Reset()
		code = run([]string{"-d", "states=" + statesPath, "-d", "core=" + corePath, "--format", "json", "states::X, core::<1X>"}, nil, &out, &errBuf)
		if code != 0 {
			t.Fatalf("json exit=%d stderr=%s", code, errBuf.String())
		}
		var tuples []search.ResultTuple
		if err := json.Unmarshal(out.Bytes(), &tuples); err != nil {
			t.Fatalf("Unmarshal JSON: %v", err)
		}
		if len(tuples) != 1 || tuples[0].Slots[0].Word != "Idaho" || tuples[0].Slots[1].Word != "hairdo" {
			t.Fatalf("unexpected JSON tuples: %+v", tuples)
		}
	})

	t.Run("explain, define, and REPL", func(t *testing.T) {
		var out, errBuf bytes.Buffer
		if code := run([]string{"-d", corePath, "--explain", "X, upX"}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "ExactProbe") {
			t.Fatalf("explain code=%d out=%q err=%q", code, out.String(), errBuf.String())
		}

		out.Reset()
		errBuf.Reset()
		if code := run([]string{"-d", corePath, "--define", "pastry"}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "baked dough") {
			t.Fatalf("define code=%d out=%q err=%q", code, out.String(), errBuf.String())
		}

		out.Reset()
		errBuf.Reset()
		replIn := strings.NewReader(":dicts\nX, upX\n:phrase on\n$bank(aehimnprsw)\n:quit\n")
		if code := run([]string{"-d", corePath, "-n", "3", "-i"}, replIn, &out, &errBuf); code != 0 {
			t.Fatalf("repl code=%d err=%q", code, errBuf.String())
		}
		got := out.String()
		if !strings.Contains(got, "held / upheld") || !strings.Contains(got, "new hampshire") {
			t.Fatalf("unexpected REPL output:\n%s", got)
		}
	})
}
