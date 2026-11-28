package search

import (
	"context"
	"slices"
	"testing"

	"wordlawn/pkg/wld"
)

func buildSearchFixture(t *testing.T) *wld.Dictionary {
	t.Helper()
	entries := []wld.EntryInput{
		{Display: "crossword", LogFreq: 55000},
		{Display: "listen", LogFreq: 54000},
		{Display: "silent", LogFreq: 52000},
		{Display: "tinsel", LogFreq: 40000},
		{Display: "new", LogFreq: 62000},
		{Display: "hampshire", LogFreq: 58000},
		{Display: "wheat", LogFreq: 56000},
		{Display: "germ", LogFreq: 51000},
		{Display: "charlton", LogFreq: 53000},
		{Display: "heston", LogFreq: 52000},
		{Display: "desert", LogFreq: 50000},
		{Display: "stressed", LogFreq: 49000},
		{Display: "cheer", LogFreq: 48000},
		{Display: "jolly", LogFreq: 47000},
		{Display: "matador", LogFreq: 46000},
		{Display: "aorta", LogFreq: 45000},
		{Display: "hitter", LogFreq: 44000},
		{Display: "thicket", LogFreq: 43000},
		{Display: "upheld", LogFreq: 42000},
		{Display: "upstairs", LogFreq: 46500},
		{Display: "entertainment", LogFreq: 57000},
	}
	raw, err := wld.BuildBytes(entries, wld.BuildOptions{HasFreqs: true})
	if err != nil {
		t.Fatalf("BuildBytes: %v", err)
	}
	d, err := wld.OpenBytes(raw, "core")
	if err != nil {
		t.Fatalf("OpenBytes: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestSingleSlotIndexedSearch(t *testing.T) {
	d := buildSearchFixture(t)
	eng := NewEngine()
	dicts := []DictBinding{{Alias: "core", Name: "core", Dict: d}}

	tests := []struct {
		name     string
		query    string
		sortMode SortMode
		wantTop  string
		wantAll  []string
	}{
		{"posbits template", "c.o..w.rd", SortFreq, "crossword", []string{"crossword"}},
		{"anagram CSR freq ranked", "<listen>", SortFreq, "listen", []string{"listen", "silent", "tinsel"}},
		{"prefix DAFSA", "up.*", SortFreq, "upstairs", []string{"upstairs", "upheld"}},
		{"suffix reverse DAFSA", ".*ment", SortFreq, "entertainment", []string{"entertainment"}},
		{"smart balance rack", "<ehiktt. - .?>", SortSmartBalance, "thicket", []string{"thicket", "hitter"}},
		{"bank CSR", "$bank(desert)", SortFreq, "desert", []string{"desert", "stressed"}},
		{"caesar diff CSR", "$rot(cheer)", SortFreq, "jolly", []string{"jolly"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sum, err := eng.Search(context.Background(), Request{
				Query:        tc.query,
				Dictionaries: dicts,
				Sort:         tc.sortMode,
				ShowBalances: true,
			})
			if err != nil {
				t.Fatalf("Search(%q): %v", tc.query, err)
			}
			var got []string
			for _, r := range sum.Results {
				got = append(got, r.Slots[0].Word)
			}
			if !slices.Equal(got, tc.wantAll) {
				t.Fatalf("Search(%q) = %v, want %v (plan=%s)", tc.query, got, tc.wantAll, sum.PlanExplain)
			}
			if len(got) > 0 && got[0] != tc.wantTop {
				t.Fatalf("top hit = %q, want %q", got[0], tc.wantTop)
			}
		})
	}
}

func TestAStarPhraseSplicing(t *testing.T) {
	d := buildSearchFixture(t)
	eng := NewEngine()
	dicts := []DictBinding{{Alias: "core", Name: "core", Dict: d}}

	tests := []struct {
		name  string
		query string
		want  string
	}{
		{"MSPH Dice letter bank", "$phrase($bank(aehimnprsw))", "new hampshire"},
		{"MSPH Murder By Depth", "$phrase(<waterhegm> & $superseq(water))", "wheat germ"},
		{"MSPH Walk of Fame", "$phrase($drop(charm,1)$drop(elton,1)$drop(chest,1)$drop(one,1))", "charlton heston"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sum, err := eng.Search(context.Background(), Request{
				Query:        tc.query,
				Dictionaries: dicts,
				Limit:        5,
			})
			if err != nil {
				t.Fatalf("Search(%q): %v", tc.query, err)
			}
			found := false
			for _, r := range sum.Results {
				if r.Slots[0].Word == tc.want {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("Search(%q) did not find %q; got %+v (plan=%s)", tc.query, tc.want, sum.Results, sum.PlanExplain)
			}
		})
	}
}
