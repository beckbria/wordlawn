// Package syntax implements the Wordlawn relational wordplay query lexer, macro expander,
// recursive-descent parser, variable unifier, and static length-interval analyzer.
package syntax

import "fmt"

// Span identifies a half-open byte range [Start, End) in the raw user query string.
type Span struct {
	Start int
	End   int
}

// SyntaxError describes a parse or static-analysis error anchored to a source Span.
type SyntaxError struct {
	Span    Span
	Message string
	Hint    string
}

func (e *SyntaxError) Error() string {
	if e.Hint != "" {
		return fmt.Sprintf("syntax error at %d..%d: %s (%s)", e.Span.Start, e.Span.End, e.Message, e.Hint)
	}
	return fmt.Sprintf("syntax error at %d..%d: %s", e.Span.Start, e.Span.End, e.Message)
}

// ParseOptions configures macro definitions for query parsing.
type ParseOptions struct {
	AtMacro              string // Replacement for unescaped '@' (default "[aeiou]")
	HashMacro            string // Replacement for unescaped '#' (default "[^aeiou]")
	DisableDefaultMacros bool   // When true, empty AtMacro/HashMacro leaves '@'/'#' unexpanded
}

const (
	DefaultAtMacro   = "[aeiou]"
	DefaultHashMacro = "[^aeiou]"
)

// expandedQuery stores the macro-expanded string alongside a mapping from each expanded byte
// index back to its originating byte Span in the raw query string.
type expandedQuery struct {
	raw      string
	text     string
	srcStart []int
	srcEnd   []int
}

func expandMacros(raw string, opts ParseOptions) expandedQuery {
	atRep := opts.AtMacro
	hashRep := opts.HashMacro
	if !opts.DisableDefaultMacros {
		if atRep == "" {
			atRep = DefaultAtMacro
		}
		if hashRep == "" {
			hashRep = DefaultHashMacro
		}
	}

	out := make([]byte, 0, len(raw)+16)
	starts := make([]int, 0, len(raw)+16)
	ends := make([]int, 0, len(raw)+16)

	appendMapped := func(s string, rStart, rEnd int) {
		for i := 0; i < len(s); i++ {
			out = append(out, s[i])
			starts = append(starts, rStart)
			ends = append(ends, rEnd)
		}
	}

	inClass := false
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if ch == '\\' && i+1 < len(raw) {
			appendMapped(raw[i:i+2], i, i+2)
			i++
			continue
		}
		if ch == '[' && !inClass {
			inClass = true
			appendMapped("[", i, i+1)
			continue
		}
		if ch == ']' && inClass {
			inClass = false
			appendMapped("]", i, i+1)
			continue
		}
		if !inClass && ch == '@' && atRep != "" {
			appendMapped(atRep, i, i+1)
			continue
		}
		if !inClass && ch == '#' && hashRep != "" {
			appendMapped(hashRep, i, i+1)
			continue
		}
		appendMapped(raw[i:i+1], i, i+1)
	}

	return expandedQuery{
		raw:      raw,
		text:     string(out),
		srcStart: starts,
		srcEnd:   ends,
	}
}

func (eq *expandedQuery) span(expStart, expEnd int) Span {
	if len(eq.srcStart) == 0 {
		return Span{Start: 0, End: len(eq.raw)}
	}
	if expStart < 0 {
		expStart = 0
	}
	if expStart >= len(eq.srcStart) {
		return Span{Start: len(eq.raw), End: len(eq.raw)}
	}
	if expEnd <= expStart {
		return Span{Start: eq.srcStart[expStart], End: eq.srcEnd[expStart]}
	}
	last := expEnd - 1
	if last >= len(eq.srcEnd) {
		last = len(eq.srcEnd) - 1
	}
	return Span{Start: eq.srcStart[expStart], End: eq.srcEnd[last]}
}
