package search

import (
	"context"
	"strings"
	"testing"

	"wordlawn/pkg/wld"
)

func buildRelationalFixtures(t *testing.T) (core *wld.Dictionary, states *wld.Dictionary) {
	t.Helper()
	coreEntries := []wld.EntryInput{
		{Display: "held", LogFreq: 55000},
		{Display: "upheld", LogFreq: 48000},
		{Display: "stairs", LogFreq: 52000},
		{Display: "upstairs", LogFreq: 50000},
		{Display: "stray", LogFreq: 49000},
		{Display: "pastry", LogFreq: 51000},
		{Display: "late", LogFreq: 58000},
		{Display: "plate", LogFreq: 54000},
		{Display: "hairdo", LogFreq: 44000},
		{Display: "marine", LogFreq: 53000},
		{Display: "taxed", LogFreq: 46000},
		{Display: "star", LogFreq: 57000},
		{Display: "parts", LogFreq: 56000},
		{Display: "strap", LogFreq: 48000},
		{Display: "spark", LogFreq: 47000},
		{Display: "par", LogFreq: 46000},
		{Display: "eat", LogFreq: 59000},
		{Display: "tea", LogFreq: 58000},
		{Display: "cat", LogFreq: 60000},
		{Display: "he", LogFreq: 64000},
		{Display: "cheat", LogFreq: 49000},
		{Display: "superb", LogFreq: 50000},
		{Display: "owl", LogFreq: 47000},
		{Display: "super", LogFreq: 57000},
		{Display: "bowl", LogFreq: 52000},
		{Display: "crushing", LogFreq: 46000},
		{Display: "blow", LogFreq: 51000},
		{Display: "blushing", LogFreq: 43000},
		{Display: "crow", LogFreq: 48000},
		{Display: "cheer", LogFreq: 49000},
		{Display: "jolly", LogFreq: 47000},
		{Display: "shoe", LogFreq: 54000},
		{Display: "cold", LogFreq: 58000},
		{Display: "schooled", LogFreq: 45000},
		{Display: "desert", LogFreq: 52000},
		{Display: "stressed", LogFreq: 50000},
		{Display: "old", LogFreq: 63000},
		{Display: "west", LogFreq: 62000},
		{Display: "action", LogFreq: 61000},
		{Display: "masculine", LogFreq: 48000},
		{Display: "male", LogFreq: 57000},
	}
	rawCore, err := wld.BuildBytes(coreEntries, wld.BuildOptions{HasFreqs: true})
	if err != nil {
		t.Fatalf("BuildBytes core: %v", err)
	}
	core, err = wld.OpenBytes(rawCore, "core")
	if err != nil {
		t.Fatalf("OpenBytes core: %v", err)
	}
	t.Cleanup(func() { _ = core.Close() })

	stateEntries := []wld.EntryInput{
		{Display: "Idaho", LogFreq: 50000},
		{Display: "Maine", LogFreq: 52000},
		{Display: "Texas", LogFreq: 58000},
	}
	rawStates, err := wld.BuildBytes(stateEntries, wld.BuildOptions{HasFreqs: true})
	if err != nil {
		t.Fatalf("BuildBytes states: %v", err)
	}
	states, err = wld.OpenBytes(rawStates, "states")
	if err != nil {
		t.Fatalf("OpenBytes states: %v", err)
	}
	t.Cleanup(func() { _ = states.Close() })
	return core, states
}

func formatTuple(r ResultTuple) string {
	parts := make([]string, len(r.Slots))
	for i, s := range r.Slots {
		parts[i] = s.Word
	}
	out := strings.Join(parts, " / ")
	if len(r.Bindings) > 0 {
		var bs []string
		for _, b := range r.Bindings {
			bs = append(bs, b.Name+"="+b.Value)
		}
		out += " [" + strings.Join(bs, ", ") + "]"
	}
	return out
}

func TestMultiSlotRelationalCookbook(t *testing.T) {
	core, states := buildRelationalFixtures(t)
	eng := NewEngine()
	coreOnly := []DictBinding{{Alias: "core", Name: "core", Dict: core}}
	bothDicts := []DictBinding{
		{Alias: "core", Name: "core", Dict: core},
		{Alias: "states", Name: "states", Dict: states},
	}

	tests := []struct {
		name     string
		query    string
		dicts    []DictBinding
		wantHit  string
		forbid   string
	}{
		{"prefix addition", "X, upX", coreOnly, "held / upheld", ""},
		{"anagram + prefix inclusive", "X, p<X>", coreOnly, "late / plate", ""},
		{"anagram + prefix non-trivial", "X, p<X> & !pX", coreOnly, "stray / pastry", "late / plate"},
		{"cross-dict transaddition", "states::X, core::<1X>", bothDicts, "Idaho / hairdo [1=r]", ""},
		{"multi-step chain", "A, B: <pA>, ~B", coreOnly, "star / parts / strap", ""},
		{"behead and curtail", "1X2, X", coreOnly, "spark / par [1=s, 2=k]", ""},
		{"cyclic shift", "1X, X1; 1X != X1", coreOnly, "tea / eat [1=t, X=ea]", ""},
		{"cryptic container", "AB, Y, AYB", coreOnly, "cat / he / cheat [A=c, B=at]", ""},
		{"four-word resegmentation", "AX, Y, A, XY", coreOnly, "superb / owl / super / bowl [X=b]", ""},
		{"spoonerisms", "(A:#+)(X:@.*), (B:#+)(Y:@.*), BX, AY; A < B", coreOnly, "blushing / crow / crushing / blow [A=bl, B=cr, X=ushing, Y=ow]", ""},
		{"caesar shift pairs", "X: .{5,}, Y: $rot(X); X < Y", coreOnly, "cheer / jolly [rot=7]", ""},
		{"alternating split", "X: .{3,}, Y: .{3,}, $alt(X, Y)", coreOnly, "shoe / cold / schooled", ""},
		{"letter bank pairs", "X: .{5,}, Y: $bank(X); len(X) < len(Y)", coreOnly, "desert / stressed", ""},
		{"kangaroo words", "X: .{4,}, $superseq(X) & !.*X.*", coreOnly, "male / masculine", ""},
		{"fodder exact cover", "X, Y, Z; <XYZ> = clinteastwood, X <= Y, Y <= Z", coreOnly, "action / old / west", ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sum, err := eng.Search(context.Background(), Request{
				Query:        tc.query,
				Dictionaries: tc.dicts,
				Sort:         SortFreq,
			})
			if err != nil {
				t.Fatalf("Search(%q): %v", tc.query, err)
			}
			var rendered []string
			found := false
			for _, r := range sum.Results {
				s := formatTuple(r)
				rendered = append(rendered, s)
				if s == tc.wantHit {
					found = true
				}
				if tc.forbid != "" && s == tc.forbid {
					t.Fatalf("Search(%q) unexpectedly matched forbidden %q (plan=%s)", tc.query, tc.forbid, sum.PlanExplain)
				}
			}
			if !found {
				t.Fatalf("Search(%q) missing %q; got %v (plan=%s)", tc.query, tc.wantHit, rendered, sum.PlanExplain)
			}
		})
	}
}
