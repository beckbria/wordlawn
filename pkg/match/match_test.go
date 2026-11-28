package match

import (
	"testing"

	"wordlawn/pkg/alphabet"
	"wordlawn/pkg/syntax"
)

func mustMatch(t *testing.T, query, word string, env *Env, opts Options) bool {
	t.Helper()
	rq, err := syntax.ParseAndAnalyze(query, syntax.ParseOptions{}, syntax.AnalyzeOptions{})
	if err != nil {
		t.Fatalf("ParseAndAnalyze(%q): %v", query, err)
	}
	bounds := make(map[byte]syntax.Interval, len(rq.Vars))
	for k, v := range rq.Vars {
		bounds[k] = v.Length
	}
	m := NewMatcher(opts, bounds)
	canon, _ := alphabet.FoldString(word, nil)
	return m.Match(rq.Query.Slots[0].Expr, canon, word, env)
}

func TestSingleWordPatterns(t *testing.T) {
	tests := []struct {
		name  string
		query string
		word  string
		want  bool
	}{
		{"crossword template", "c.o..w.rd", "crossword", true},
		{"macros alternating", "@#@#@#", "abacus", true},
		{"palindrome digits", "123321", "redder", true},
		{"palindrome digits reject", "123321", "reader", false},
		{"arbitrary palindrome odd", "X .? ~X", "rotator", true},
		{"arbitrary palindrome even", "X .? ~X", "redder", true},
		{"arbitrary palindrome reject", "X .? ~X", "pastry", false},
		{"backref prefix suffix", "(X:.{3,}).*X", "entertainment", true},
		{"exact anagram", "<listen>", "silent", true},
		{"exact anagram reject", "<listen>", "silents", false},
		{"transaddition blank", "<pear.>", "spare", true},
		{"transdeletion minus one", "<pastes - .>", "tapes", true},
		{"sub-anagram rack", "<aadmort - .*>", "aorta", true},
		{"contiguous slice in anagram", "<balderd(ash)>", "balderdash", true},
		{"contiguous slice reject", "<lste(in)>", "listen", false},
		{"contiguous slice accept", "<lste(in)>", "tinsel", true},
		{"contiguous slice accept 2", "<lste(in)>", "inlets", true},
		{"case exact escape accept", `\Man.*`, "Manchester", true},
		{"case exact escape reject", `\Man.*`, "manchester", false},
		{"quoted phrase space", `"new .*"`, "New York", true},
		{"quoted phrase reject single", `"new .*"`, "newt", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := mustMatch(t, tc.query, tc.word, NewEnv(), Options{})
			if got != tc.want {
				t.Fatalf("Match(%q, %q) = %v, want %v", tc.query, tc.word, got, tc.want)
			}
		})
	}
}

func TestAnagramBalancesAndUnboundDigit(t *testing.T) {
	env := NewEnv()
	if !mustMatch(t, "<ehiktt. - .?>", "hitter", env, Options{ComputeBalances: true}) {
		t.Fatal("expected hitter to match <ehiktt. - .?>")
	}
	bal, cnt := env.FormatBalance()
	if bal != "-K+R" || cnt != 2 {
		t.Fatalf("FormatBalance() = (%q, %d), want (-K+R, 2)", bal, cnt)
	}

	// Unbound digit inside <1X> when X="idaho" binds 1="r" on "hairdo".
	env2 := NewEnv()
	idaho, _ := alphabet.ASCIIToCanon("idaho")
	env2.Set('X', idaho)
	if !mustMatch(t, "<1X>", "hairdo", env2, Options{}) {
		t.Fatal("expected hairdo to match <1X> for X=idaho")
	}
	v1, ok := env2.Get('1')
	if !ok || alphabet.CanonToASCII(v1) != "r" {
		t.Fatalf("bound 1 = (%q, %v), want r", alphabet.CanonToASCII(v1), ok)
	}
}

func TestWordplayTransforms(t *testing.T) {
	t.Run("$bank and $subbank", func(t *testing.T) {
		env := NewEnv()
		desert, _ := alphabet.ASCIIToCanon("desert")
		env.Set('X', desert)
		if !mustMatch(t, "$bank(X) & !<X>", "stressed", env, Options{}) {
			t.Fatal("expected stressed to match $bank(desert) & !<desert>")
		}
		if mustMatch(t, "$bank(X) & !<X>", "desert", env, Options{}) {
			t.Fatal("expected desert to be rejected by !<desert>")
		}
	})

	t.Run("$rot records shift", func(t *testing.T) {
		env := NewEnv()
		cheer, _ := alphabet.ASCIIToCanon("cheer")
		env.Set('X', cheer)
		if !mustMatch(t, "$rot(X)", "jolly", env, Options{}) {
			t.Fatal("expected jolly to match $rot(cheer)")
		}
		if env.RotShift != 7 {
			t.Fatalf("RotShift = %d, want 7", env.RotShift)
		}
	})

	t.Run("$iso cryptogram isomorphs", func(t *testing.T) {
		if !mustMatch(t, "$iso(people)", "proper", NewEnv(), Options{}) {
			t.Fatal("expected proper to match $iso(people)")
		}
		if !mustMatch(t, "$iso(banana)", "rococo", NewEnv(), Options{}) {
			t.Fatal("expected rococo to match $iso(banana)")
		}
		if mustMatch(t, "$iso(banana)", "papaya", NewEnv(), Options{}) {
			t.Fatal("expected papaya NOT to match $iso(banana)")
		}
	})

	t.Run("$alt, $odd, $even", func(t *testing.T) {
		env := NewEnv()
		shoe, _ := alphabet.ASCIIToCanon("shoe")
		cold, _ := alphabet.ASCIIToCanon("cold")
		env.Set('X', shoe)
		env.Set('Y', cold)
		if !mustMatch(t, "$alt(X, Y)", "schooled", env, Options{}) {
			t.Fatal("expected schooled to match $alt(shoe, cold)")
		}

		env2 := NewEnv()
		schooled, _ := alphabet.ASCIIToCanon("schooled")
		env2.Set('W', schooled)
		if !mustMatch(t, "$odd(W)", "shoe", env2, Options{}) {
			t.Fatal("expected shoe to match $odd(schooled)")
		}
		if !mustMatch(t, "$even(W)", "cold", env2, Options{}) {
			t.Fatal("expected cold to match $even(schooled)")
		}
	})

	t.Run("$drop and $superseq (MSPH Walk of Fame & Murder By Depth)", func(t *testing.T) {
		qWalk := "$drop(charm,1)$drop(elton,1)$drop(chest,1)$drop(one,1)"
		if !mustMatch(t, qWalk, "charlton heston", NewEnv(), Options{}) {
			t.Fatal("expected charlton heston to match Walk of Fame $drop query")
		}
		if !mustMatch(t, "<waterhegm> & $superseq(water)", "wheat germ", NewEnv(), Options{}) {
			t.Fatal("expected wheat germ to match Murder By Depth query")
		}
	})

	t.Run("MatchAll enumerates multiple splits of AB", func(t *testing.T) {
		rq, err := syntax.ParseAndAnalyze("AB", syntax.ParseOptions{}, syntax.AnalyzeOptions{})
		if err != nil {
			t.Fatalf("ParseAndAnalyze: %v", err)
		}
		m := NewMatcher(Options{}, nil)
		cat, _ := alphabet.ASCIIToCanon("cat")
		var splits []string
		m.MatchAll(rq.Query.Slots[0].Expr, cat, "cat", NewEnv(), func(e *Env) bool {
			a, _ := e.Get('A')
			b, _ := e.Get('B')
			splits = append(splits, alphabet.CanonToASCII(a)+"+"+alphabet.CanonToASCII(b))
			return true
		})
		if len(splits) != 2 {
			t.Fatalf("expected 2 splits of cat (c+at, ca+t), got %v", splits)
		}
	})
}
