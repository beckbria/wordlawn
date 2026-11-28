package syntax

import (
	"slices"
	"testing"
)

func TestAnalyzeLengthPropagationAndExtractions(t *testing.T) {
	t.Run("prefix addition tightens X upper bound", func(t *testing.T) {
		rq, err := ParseAndAnalyze("X, upX", ParseOptions{}, AnalyzeOptions{MaxLength: 20})
		if err != nil {
			t.Fatalf("ParseAndAnalyze: %v", err)
		}
		if got := rq.Vars['X'].Length; got != (Interval{Min: 1, Max: 18}) {
			t.Fatalf("X length = %+v, want [1, 18]", got)
		}
		if got := rq.Slots[1].Length; got != (Interval{Min: 3, Max: 20}) {
			t.Fatalf("slot 1 length = %+v, want [3, 20]", got)
		}
		if len(rq.Extractions) != 0 {
			t.Fatalf("expected no extraction vars for X, upX; got %q", rq.Extractions)
		}
	})

	t.Run("cross-dict transaddition identifies extraction var 1", func(t *testing.T) {
		rq, err := ParseAndAnalyze("states::X, core::<1X>", ParseOptions{}, AnalyzeOptions{MaxLength: 20})
		if err != nil {
			t.Fatalf("ParseAndAnalyze: %v", err)
		}
		if !slices.Equal(rq.Extractions, []byte{'1'}) {
			t.Fatalf("Extractions = %q, want ['1']", rq.Extractions)
		}
		if got := rq.Vars['1'].Length; got != (Interval{Min: 1, Max: 1}) {
			t.Fatalf("var 1 length = %+v, want [1, 1]", got)
		}
		if got := rq.Vars['X'].Length; got != (Interval{Min: 1, Max: 19}) {
			t.Fatalf("var X length = %+v, want [1, 19]", got)
		}
	})

	t.Run("fodder anagram propagates sum of lengths", func(t *testing.T) {
		rq, err := ParseAndAnalyze("X, Y, Z; <XYZ> = clinteastwood", ParseOptions{}, AnalyzeOptions{MaxLength: 30})
		if err != nil {
			t.Fatalf("ParseAndAnalyze: %v", err)
		}
		// len("clinteastwood") == 13, each of X, Y, Z >= 1 => max for any single var is 11.
		for _, v := range []byte{'X', 'Y', 'Z'} {
			if got := rq.Vars[v].Length; got != (Interval{Min: 1, Max: 11}) {
				t.Fatalf("var %c length = %+v, want [1, 11]", v, got)
			}
		}
	})

	t.Run("len constraint narrows variable bounds", func(t *testing.T) {
		rq, err := ParseAndAnalyze("X: .{5,}, Y: $bank(X); len(X) < len(Y)", ParseOptions{}, AnalyzeOptions{MaxLength: 10})
		if err != nil {
			t.Fatalf("ParseAndAnalyze: %v", err)
		}
		if got := rq.Vars['X'].Length; got != (Interval{Min: 5, Max: 9}) {
			t.Fatalf("X length = %+v, want [5, 9]", got)
		}
		if got := rq.Vars['Y'].Length; got != (Interval{Min: 6, Max: 10}) {
			t.Fatalf("Y length = %+v, want [6, 10]", got)
		}
	})

	t.Run("rejects unsatisfiable lengths, unbound constraint vars, and unknown transforms", func(t *testing.T) {
		bad := []string{
			".{3} & .{4}",
			"X: .{6}, Y; len(X) = 4",
			"X, upX; len(Z) = 3",
			"$bogus(X)",
			"$rot(X, 99)",
			"$drop(charm, abc)",
		}
		for _, q := range bad {
			if _, err := ParseAndAnalyze(q, ParseOptions{}, AnalyzeOptions{}); err == nil {
				t.Fatalf("ParseAndAnalyze(%q): expected error", q)
			}
		}
	})
}
