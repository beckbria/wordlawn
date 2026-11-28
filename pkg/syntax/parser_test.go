package syntax

import (
	"errors"
	"strings"
	"testing"
)

func TestParseCookbookQueries(t *testing.T) {
	queries := []struct {
		name        string
		q           string
		wantSlots   int
		wantConstrs int
	}{
		{"single crossword", `c.o..w.rd`, 1, 0},
		{"macros and quantifiers", `@#@#@#`, 1, 0},
		{"single anagram", `<listen>`, 1, 0},
		{"sub-anagram rack", `<ehiktt. - .?>`, 1, 0},
		{"contiguous slice anagram", `<balderd(ash)>`, 1, 0},
		{"arbitrary palindrome", `X .? ~X`, 1, 0},
		{"prefix addition", `X, upX`, 2, 0},
		{"anagram plus prefix", `X, p<X> & !pX`, 2, 0},
		{"cross-dict transaddition", `states::X, core::<1X>`, 2, 0},
		{"multi-step chain", `A, B: <pA>, ~B`, 3, 0},
		{"behead and curtail", `1X2, X`, 2, 0},
		{"cyclic shift", `1X, X1; 1X != X1`, 2, 1},
		{"cryptic container", `AB, Y, AYB`, 3, 0},
		{"four-word resegmentation", `AX, Y, A, XY`, 4, 0},
		{"spoonerisms", `(A:#+)(X:@.*), (B:#+)(Y:@.*), BX, AY; A < B`, 4, 1},
		{"caesar shift pairs", `X: .{5,}, Y: $rot(X); X < Y`, 2, 1},
		{"alternating split", `X: .{3,}, Y: .{3,}, $alt(X, Y)`, 3, 0},
		{"letter bank pairs", `X: .{5,}, Y: $bank(X); len(X) < len(Y)`, 2, 1},
		{"phrase letter bank", `$phrase($bank(aehimnprsw))`, 1, 0},
		{"phrase walk of fame", `$phrase($drop(charm,1)$drop(elton,1)$drop(chest,1)$drop(one,1))`, 1, 0},
		{"phrase murder by depth", `$phrase(<waterhegm> & $superseq(water))`, 1, 0},
		{"fodder anagram", `X, Y, Z; <XYZ> = clinteastwood, X <= Y, Y <= Z`, 3, 3},
		{"distinct and len math", `12321, X; distinct(1, 2, 3), len(X) = 5`, 2, 2},
		{"quoted phrase with spaces", `"new .*"`, 1, 0},
		{"escaped case exact", `\Man.*`, 1, 0},
	}

	for _, tc := range queries {
		t.Run(tc.name, func(t *testing.T) {
			q, err := Parse(tc.q, ParseOptions{})
			if err != nil {
				t.Fatalf("Parse(%q) unexpected error: %v", tc.q, err)
			}
			if len(q.Slots) != tc.wantSlots {
				t.Fatalf("len(Slots) = %d, want %d", len(q.Slots), tc.wantSlots)
			}
			if len(q.Constraints) != tc.wantConstrs {
				t.Fatalf("len(Constraints) = %d, want %d", len(q.Constraints), tc.wantConstrs)
			}
		})
	}
}

func TestParsePrecedenceAndDetails(t *testing.T) {
	t.Run("and binds tighter than or", func(t *testing.T) {
		q, err := Parse("a.* | b.* & .*s", ParseOptions{})
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		or, ok := q.Slots[0].Expr.(*OrExpr)
		if !ok || len(or.Terms) != 2 {
			t.Fatalf("expected top-level OrExpr with 2 terms, got %T", q.Slots[0].Expr)
		}
		if _, ok := or.Terms[1].(*AndExpr); !ok {
			t.Fatalf("expected right term to be AndExpr, got %T", or.Terms[1])
		}
	})

	t.Run("dict alias and slot capture", func(t *testing.T) {
		q, err := Parse("states::X, core::Y: <1X>", ParseOptions{})
		if err != nil {
			t.Fatalf("Parse: %v", err)
		}
		if q.Slots[0].DictAlias != "states" || q.Slots[1].DictAlias != "core" || q.Slots[1].BindVar != 'Y' {
			t.Fatalf("unexpected slot metadata: %+v", q.Slots)
		}
	})

	t.Run("helpful migration errors", func(t *testing.T) {
		cases := []struct {
			q        string
			wantHint string
		}{
			{"*ing", ".*"},
			{";listen", "<listen>"},
			{"[a-z", "]"},
			{"<abc", ">"},
		}
		for _, tc := range cases {
			_, err := Parse(tc.q, ParseOptions{})
			if err == nil {
				t.Fatalf("Parse(%q): expected error", tc.q)
			}
			var se *SyntaxError
			if !errors.As(err, &se) {
				t.Fatalf("Parse(%q): expected *SyntaxError, got %T", tc.q, err)
			}
			if !strings.Contains(se.Error(), tc.wantHint) {
				t.Fatalf("Parse(%q): err %q missing hint %q", tc.q, se.Error(), tc.wantHint)
			}
		}
	})
}
