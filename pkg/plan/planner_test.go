package plan

import (
	"testing"

	"wordlawn/pkg/syntax"
)

func TestPlannerStrategies(t *testing.T) {
	mockStats := func(nSlots int, total uint32, prefMap map[string]uint32) []SlotStats {
		out := make([]SlotStats, nSlots)
		for i := range out {
			out[i] = SlotStats{
				DictName:   "core",
				TotalWords: total,
				PrefixCount: func(p []byte) uint32 {
					s := make([]byte, len(p))
					for j, c := range p {
						s[j] = 'a' + c
					}
					if v, ok := prefMap[string(s)]; ok {
						return v
					}
					return total / 20
				},
			}
		}
		return out
	}

	t.Run("X, upX drives from upX subtrie then ExactProbe X", func(t *testing.T) {
		rq, err := syntax.ParseAndAnalyze("X, upX", syntax.ParseOptions{}, syntax.AnalyzeOptions{})
		if err != nil {
			t.Fatalf("ParseAndAnalyze: %v", err)
		}
		p := BuildPlan(rq, mockStats(2, 67000, map[string]uint32{"up": 1200}))
		if p.Kind != PlanGeneralJoin || len(p.Steps) != 2 {
			t.Fatalf("unexpected plan: %s", p.Explain())
		}
		if p.Steps[0].SlotIdx != 1 || p.Steps[1].Op != OpExactProbe {
			t.Fatalf("expected Slot 2 drive -> Slot 1 ExactProbe, got %s", p.Explain())
		}
	})

	t.Run("X, p<X> uses PrefixAnagProbe", func(t *testing.T) {
		rq, err := syntax.ParseAndAnalyze("X, p<X> & !pX", syntax.ParseOptions{}, syntax.AnalyzeOptions{})
		if err != nil {
			t.Fatalf("ParseAndAnalyze: %v", err)
		}
		p := BuildPlan(rq, mockStats(2, 67000, map[string]uint32{"p": 4500}))
		if p.Steps[0].Op != OpPrefixAnagProbe || p.Steps[0].SlotIdx != 1 {
			t.Fatalf("expected OpPrefixAnagProbe on Slot 2, got %s", p.Explain())
		}
	})

	t.Run("states::X, core::<1X> drives small dict then AnagramCSR", func(t *testing.T) {
		rq, err := syntax.ParseAndAnalyze("states::X, core::<1X>", syntax.ParseOptions{}, syntax.AnalyzeOptions{})
		if err != nil {
			t.Fatalf("ParseAndAnalyze: %v", err)
		}
		st := []SlotStats{
			{DictName: "states", TotalWords: 50},
			{DictName: "core", TotalWords: 67000},
		}
		p := BuildPlan(rq, st)
		if p.Steps[0].SlotIdx != 0 || p.Steps[1].Op != OpAnagramCSR || p.Steps[1].ExtraDigit != '1' {
			t.Fatalf("unexpected cross-dict plan: %s", p.Explain())
		}
	})

	t.Run("Spoonerism uses SpoonerismHashJoin", func(t *testing.T) {
		rq, err := syntax.ParseAndAnalyze("(A:#+)(X:@.*), (B:#+)(Y:@.*), BX, AY; A < B", syntax.ParseOptions{}, syntax.AnalyzeOptions{})
		if err != nil {
			t.Fatalf("ParseAndAnalyze: %v", err)
		}
		p := BuildPlan(rq, mockStats(4, 67000, nil))
		if p.Kind != PlanSpoonerismHashJoin {
			t.Fatalf("expected PlanSpoonerismHashJoin, got %s", p.Explain())
		}
	})

	t.Run("Fodder anagram uses FodderExactCover", func(t *testing.T) {
		rq, err := syntax.ParseAndAnalyze("X, Y, Z; <XYZ> = clinteastwood, X <= Y, Y <= Z", syntax.ParseOptions{}, syntax.AnalyzeOptions{})
		if err != nil {
			t.Fatalf("ParseAndAnalyze: %v", err)
		}
		p := BuildPlan(rq, mockStats(3, 67000, nil))
		if p.Kind != PlanFodderExactCover {
			t.Fatalf("expected PlanFodderExactCover, got %s", p.Explain())
		}
	})
}
