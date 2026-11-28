package match

import (
	"bytes"
	"unicode/utf8"

	"wordlawn/pkg/alphabet"
	"wordlawn/pkg/syntax"
)

const defaultMaxSteps = 200_000

// Options configures pattern matching behavior.
type Options struct {
	ExclusiveDigitVars bool // When true, distinct bound digits 0..9 must hold distinct letters
	ComputeBalances    bool // When true, record anagram +ADDED/-OMITTED balance on Env
	MaxSteps           int  // Backtracking step cap per candidate word (default 200,000)
}

// Matcher executes syntax.Expr patterns against candidate words with variable unification.
// A single Matcher is not concurrency-safe; instantiate one per worker goroutine.
type Matcher struct {
	opts     Options
	varBounds map[byte]syntax.Interval
	steps    int
	maxSteps int
}

// NewMatcher allocates a reusable Matcher configured with opts and optional static variable bounds.
func NewMatcher(opts Options, varBounds map[byte]syntax.Interval) *Matcher {
	ms := opts.MaxSteps
	if ms <= 0 {
		ms = defaultMaxSteps
	}
	return &Matcher{
		opts:      opts,
		varBounds: varBounds,
		maxSteps:  ms,
	}
}

func (m *Matcher) varLenBounds(name byte, isDigit bool, maxAvail int) (int, int) {
	if isDigit {
		return 1, min(1, maxAvail)
	}
	lo, hi := 1, maxAvail
	if m.varBounds != nil {
		if iv, ok := m.varBounds[name]; ok {
			if iv.Min >= 0 {
				lo = iv.Min
			}
			if iv.Max < hi {
				hi = iv.Max
			}
		}
	}
	if lo > hi {
		return 1, 0
	}
	return lo, hi
}

// Match tests whether expr matches the entire candidate word (canon, display) under env.
// On success, env is updated with any newly bound variables and returns true.
func (m *Matcher) Match(expr syntax.Expr, canon []byte, display string, env *Env) bool {
	if env == nil {
		env = NewEnv()
	}
	m.steps = 0
	snap := env.Clone()
	matched := false
	m.matchFull(expr, canon, display, env, func(e *Env) bool {
		matched = true
		return false // stop at first match
	})
	if !matched {
		env.CopyFrom(snap)
	}
	return matched
}

// MatchAll invokes yield for every valid variable binding assignment matching expr on (canon, display).
func (m *Matcher) MatchAll(expr syntax.Expr, canon []byte, display string, env *Env, yield func(*Env) bool) {
	if env == nil {
		env = NewEnv()
	}
	m.steps = 0
	snap := env.Clone()
	var seen []*Env
	m.matchFull(expr, canon, display, env, func(e *Env) bool {
		for _, prev := range seen {
			if EqualBindings(prev, e) {
				return true
			}
		}
		cp := e.Clone()
		seen = append(seen, cp)
		return yield(cp)
	})
	env.CopyFrom(snap)
}

func (m *Matcher) tick() bool {
	m.steps++
	return m.steps <= m.maxSteps
}

// matchFull matches expr against the full slice canon[0:len(canon)].
func (m *Matcher) matchFull(expr syntax.Expr, canon []byte, display string, env *Env, yield func(*Env) bool) bool {
	if !m.tick() {
		return false
	}
	// If the expression contains raw exact-case or punctuation constraints, verify them cleanly on full match.
	if hasExactOrPunct(expr) {
		return m.matchExactDisplay(expr, canon, display, env, yield)
	}
	return m.matchPrefix(expr, canon, 0, len(canon), env, func(e *Env, nextPos int) bool {
		if nextPos != len(canon) {
			return true
		}
		return yield(e)
	})
}

// matchPrefix matches expr starting at canon[pos] within canon[pos:end], invoking cont(env, nextPos)
// for each match end offset. Returning false from cont halts search immediately.
func (m *Matcher) matchPrefix(
	expr syntax.Expr,
	canon []byte,
	pos, end int,
	env *Env,
	cont func(*Env, int) bool,
) bool {
	if !m.tick() {
		return false
	}

	switch n := expr.(type) {
	case *syntax.LiteralExpr:
		if n.IsPunct {
			return cont(env, pos)
		}
		if pos < end && canon[pos] == n.Canon {
			return cont(env, pos+1)
		}
		return true

	case *syntax.AnyLetterExpr:
		if pos < end {
			return cont(env, pos+1)
		}
		return true

	case *syntax.CharClassExpr:
		if pos < end && (n.Mask&(uint32(1)<<canon[pos])) != 0 {
			return cont(env, pos+1)
		}
		return true

	case *syntax.GroupExpr:
		return m.matchPrefix(n.Inner, canon, pos, end, env, cont)

	case *syntax.PhraseGroupExpr:
		return m.matchPrefix(n.Inner, canon, pos, end, env, cont)

	case *syntax.VarRefExpr:
		if val, ok := env.Get(n.Name); ok {
			if pos+len(val) <= end && bytes.Equal(canon[pos:pos+len(val)], val) {
				return cont(env, pos+len(val))
			}
			return true
		}
		lo, hi := m.varLenBounds(n.Name, n.IsDigit, end-pos)
		if lo > hi {
			return true
		}
		for l := lo; l <= hi; l++ {
			cand := canon[pos : pos+l]
			if n.IsDigit && m.opts.ExclusiveDigitVars && digitValueTaken(env, n.Name, cand[0]) {
				continue
			}
			env.Set(n.Name, cand)
			keepGoing := cont(env, pos+l)
			if !keepGoing {
				return false
			}
			env.Unset(n.Name)
		}
		return true

	case *syntax.CaptureExpr:
		if val, ok := env.Get(n.Name); ok {
			if pos+len(val) <= end && bytes.Equal(canon[pos:pos+len(val)], val) {
				// Also verify that val satisfies n.Inner.
				innerOK := false
				m.matchPrefix(n.Inner, canon, pos, pos+len(val), env, func(_ *Env, nextPos int) bool {
					if nextPos == pos+len(val) {
						innerOK = true
						return false
					}
					return true
				})
				if innerOK {
					return cont(env, pos+len(val))
				}
			}
			return true
		}
		return m.matchPrefix(n.Inner, canon, pos, end, env, func(e *Env, nextPos int) bool {
			e.Set(n.Name, canon[pos:nextPos])
			keepGoing := cont(e, nextPos)
			if !keepGoing {
				return false
			}
			e.Unset(n.Name)
			return true
		})

	case *syntax.ConcatExpr:
		return m.matchConcat(n.Items, 0, canon, pos, end, env, cont)

	case *syntax.RepeatExpr:
		// Special case: repeating an unbound/bound span variable with {m,n} constrains its length (X{4}).
		if vr, ok := n.Inner.(*syntax.VarRefExpr); ok && !vr.IsDigit {
			lo, hi := n.Min, n.Max
			if hi < 0 || hi > end-pos {
				hi = end - pos
			}
			if val, bound := env.Get(vr.Name); bound {
				if len(val) >= lo && len(val) <= hi && pos+len(val) <= end && bytes.Equal(canon[pos:pos+len(val)], val) {
					return cont(env, pos+len(val))
				}
				return true
			}
			for l := lo; l <= hi; l++ {
				env.Set(vr.Name, canon[pos:pos+l])
				keepGoing := cont(env, pos+l)
				if !keepGoing {
					return false
				}
				env.Unset(vr.Name)
			}
			return true
		}
		return m.matchRepeat(n, 0, canon, pos, end, env, cont)

	case *syntax.ReverseExpr:
		// Fast path if inner evaluates deterministically from bound variables/literals.
		var detBuf [alphabet.MaxWordLength]byte
		if det, ok := EvalDeterministic(n.Inner, env, detBuf[:0]); ok {
			reverseSlice(det)
			if pos+len(det) <= end && bytes.Equal(canon[pos:pos+len(det)], det) {
				return cont(env, pos+len(det))
			}
			return true
		}
		// General path: try candidate slice lengths (longest-first or full slice when at end).
		var revBuf [alphabet.MaxWordLength]byte
		for split := end; split >= pos; split-- {
			segLen := split - pos
			if segLen > len(revBuf) {
				continue
			}
			for i := 0; i < segLen; i++ {
				revBuf[i] = canon[split-1-i]
			}
			rev := revBuf[:segLen]
			snap := env.Clone()
			stopped := false
			m.matchPrefix(n.Inner, rev, 0, segLen, env, func(e *Env, np int) bool {
				if np != segLen {
					return true
				}
				if !cont(e, split) {
					stopped = true
					return false
				}
				return true
			})
			if stopped {
				return false
			}
			env.CopyFrom(snap)
		}
		return true

	case *syntax.OrExpr:
		for _, term := range n.Terms {
			snap := env.Clone()
			stopped := false
			m.matchPrefix(term, canon, pos, end, env, func(e *Env, nextPos int) bool {
				if !cont(e, nextPos) {
					stopped = true
					return false
				}
				return true
			})
			if stopped {
				return false
			}
			env.CopyFrom(snap)
		}
		return true

	case *syntax.AndExpr:
		// Match term[0] to obtain candidate slice [pos:nextPos], then require all remaining terms to match [pos:nextPos].
		return m.matchPrefix(n.Terms[0], canon, pos, end, env, func(e *Env, nextPos int) bool {
			return m.matchAndRest(n.Terms, 1, canon, pos, nextPos, e, cont)
		})

	case *syntax.NotExpr:
		// Negation applies to the full remaining span [pos:end] (or bounded span when nested inside AndExpr).
		snap := env.Clone()
		hit := false
		m.matchPrefix(n.Inner, canon, pos, end, snap, func(_ *Env, nextPos int) bool {
			if nextPos == end {
				hit = true
				return false
			}
			return true
		})
		if !hit {
			return cont(env, end)
		}
		return true

	case *syntax.AnagramExpr:
		return m.matchAnagram(n, canon, pos, end, env, cont)

	case *syntax.TransformExpr:
		return m.matchTransform(n, canon, pos, end, env, cont)
	}

	return true
}

func (m *Matcher) matchConcat(
	items []syntax.Expr,
	idx int,
	canon []byte,
	pos, end int,
	env *Env,
	cont func(*Env, int) bool,
) bool {
	if idx == len(items) {
		return cont(env, pos)
	}
	return m.matchPrefix(items[idx], canon, pos, end, env, func(e *Env, nextPos int) bool {
		return m.matchConcat(items, idx+1, canon, nextPos, end, e, cont)
	})
}

func (m *Matcher) matchAndRest(
	terms []syntax.Expr,
	idx int,
	canon []byte,
	start, targetEnd int,
	env *Env,
	cont func(*Env, int) bool,
) bool {
	if idx == len(terms) {
		return cont(env, targetEnd)
	}
	return m.matchPrefix(terms[idx], canon, start, targetEnd, env, func(e *Env, np int) bool {
		if np != targetEnd {
			return true
		}
		return m.matchAndRest(terms, idx+1, canon, start, targetEnd, e, cont)
	})
}

func (m *Matcher) matchRepeat(
	rep *syntax.RepeatExpr,
	count int,
	canon []byte,
	pos, end int,
	env *Env,
	cont func(*Env, int) bool,
) bool {
	if !m.tick() {
		return false
	}
	if rep.Max >= 0 && count == rep.Max {
		return cont(env, pos)
	}
	// Try matching one more repetition (greedy for .* / .+), avoiding infinite zero-width loops.
	keepGoing := m.matchPrefix(rep.Inner, canon, pos, end, env, func(e *Env, nextPos int) bool {
		if nextPos == pos && count >= rep.Min {
			return true
		}
		return m.matchRepeat(rep, count+1, canon, nextPos, end, e, cont)
	})
	if !keepGoing {
		return false
	}
	if count >= rep.Min {
		return cont(env, pos)
	}
	return true
}

func digitValueTaken(env *Env, selfName byte, letter byte) bool {
	selfIdx := VarIndex(selfName)
	for i := 0; i < 10; i++ {
		if i != selfIdx && env.bound[i] && len(env.vals[i]) == 1 && env.vals[i][0] == letter {
			return true
		}
	}
	return false
}

// --- Exact Case & Literal Punctuation Verification ---

func hasExactOrPunct(e syntax.Expr) bool {
	switch n := e.(type) {
	case *syntax.LiteralExpr:
		return n.Exact || n.IsPunct
	case *syntax.PhraseGroupExpr:
		return true
	case *syntax.OrExpr:
		for _, t := range n.Terms {
			if hasExactOrPunct(t) {
				return true
			}
		}
	case *syntax.AndExpr:
		for _, t := range n.Terms {
			if hasExactOrPunct(t) {
				return true
			}
		}
	case *syntax.NotExpr:
		return hasExactOrPunct(n.Inner)
	case *syntax.ConcatExpr:
		for _, it := range n.Items {
			if hasExactOrPunct(it) {
				return true
			}
		}
	case *syntax.RepeatExpr:
		return hasExactOrPunct(n.Inner)
	case *syntax.ReverseExpr:
		return hasExactOrPunct(n.Inner)
	case *syntax.CaptureExpr:
		return hasExactOrPunct(n.Inner)
	case *syntax.GroupExpr:
		return hasExactOrPunct(n.Inner)
	}
	return false
}

type rawToken struct {
	r       rune
	canon   byte
	isAlpha bool
}

func tokenizeDisplay(display string) []rawToken {
	toks := make([]rawToken, 0, len(display))
	for i := 0; i < len(display); {
		r, sz := utf8.DecodeRuneInString(display[i:])
		i += sz
		if c, ok := alphabet.FoldRune(r); ok {
			toks = append(toks, rawToken{r: r, canon: c, isAlpha: true})
		} else {
			toks = append(toks, rawToken{r: r, isAlpha: false})
		}
	}
	return toks
}

func collectActivePunct(e syntax.Expr, active map[rune]bool) {
	switch n := e.(type) {
	case *syntax.LiteralExpr:
		if n.IsPunct {
			active[n.Punct] = true
		}
	case *syntax.PhraseGroupExpr:
		active[' '] = true
		collectActivePunct(n.Inner, active)
	case *syntax.OrExpr:
		for _, t := range n.Terms {
			collectActivePunct(t, active)
		}
	case *syntax.AndExpr:
		for _, t := range n.Terms {
			collectActivePunct(t, active)
		}
	case *syntax.NotExpr:
		collectActivePunct(n.Inner, active)
	case *syntax.ConcatExpr:
		for _, it := range n.Items {
			collectActivePunct(it, active)
		}
	case *syntax.RepeatExpr:
		collectActivePunct(n.Inner, active)
	case *syntax.ReverseExpr:
		collectActivePunct(n.Inner, active)
	case *syntax.CaptureExpr:
		collectActivePunct(n.Inner, active)
	case *syntax.GroupExpr:
		collectActivePunct(n.Inner, active)
	}
}

func (m *Matcher) matchExactDisplay(expr syntax.Expr, canon []byte, display string, env *Env, yield func(*Env) bool) bool {
	if display == "" {
		display = alphabet.CanonToASCII(canon)
	}
	activePunct := make(map[rune]bool)
	collectActivePunct(expr, activePunct)

	allToks := tokenizeDisplay(display)
	filtered := make([]rawToken, 0, len(allToks))
	for _, tk := range allToks {
		if tk.isAlpha || activePunct[tk.r] {
			filtered = append(filtered, tk)
		}
	}

	return m.matchRawPrefix(expr, filtered, 0, len(filtered), env, func(e *Env, nextPos int) bool {
		if nextPos != len(filtered) {
			return true
		}
		return yield(e)
	})
}

func (m *Matcher) matchRawPrefix(
	expr syntax.Expr,
	toks []rawToken,
	pos, end int,
	env *Env,
	cont func(*Env, int) bool,
) bool {
	if !m.tick() {
		return false
	}
	switch n := expr.(type) {
	case *syntax.LiteralExpr:
		if pos >= end {
			return true
		}
		tk := toks[pos]
		if n.IsPunct {
			if !tk.isAlpha && tk.r == n.Punct {
				return cont(env, pos+1)
			}
			return true
		}
		if tk.isAlpha && tk.canon == n.Canon && (!n.Exact || tk.r == n.ExactRune) {
			return cont(env, pos+1)
		}
		return true

	case *syntax.AnyLetterExpr:
		if pos < end && toks[pos].isAlpha {
			return cont(env, pos+1)
		}
		return true

	case *syntax.CharClassExpr:
		if pos < end && toks[pos].isAlpha && (n.Mask&(uint32(1)<<toks[pos].canon)) != 0 {
			return cont(env, pos+1)
		}
		return true

	case *syntax.GroupExpr:
		return m.matchRawPrefix(n.Inner, toks, pos, end, env, cont)

	case *syntax.PhraseGroupExpr:
		return m.matchRawPrefix(n.Inner, toks, pos, end, env, cont)

	case *syntax.ConcatExpr:
		var rec func(idx, p int, e *Env) bool
		rec = func(idx, p int, e *Env) bool {
			if idx == len(n.Items) {
				return cont(e, p)
			}
			return m.matchRawPrefix(n.Items[idx], toks, p, end, e, func(e2 *Env, np int) bool {
				return rec(idx+1, np, e2)
			})
		}
		return rec(0, pos, env)

	case *syntax.RepeatExpr:
		var rec func(cnt, p int, e *Env) bool
		rec = func(cnt, p int, e *Env) bool {
			if !m.tick() {
				return false
			}
			if n.Max >= 0 && cnt == n.Max {
				return cont(e, p)
			}
			kg := m.matchRawPrefix(n.Inner, toks, p, end, e, func(e2 *Env, np int) bool {
				if np == p && cnt >= n.Min {
					return true
				}
				return rec(cnt+1, np, e2)
			})
			if !kg {
				return false
			}
			if cnt >= n.Min {
				return cont(e, p)
			}
			return true
		}
		return rec(0, pos, env)

	case *syntax.OrExpr:
		for _, t := range n.Terms {
			snap := env.Clone()
			stopped := false
			m.matchRawPrefix(t, toks, pos, end, env, func(e *Env, np int) bool {
				if !cont(e, np) {
					stopped = true
					return false
				}
				return true
			})
			if stopped {
				return false
			}
			env.CopyFrom(snap)
		}
		return true

	case *syntax.AndExpr:
		return m.matchRawPrefix(n.Terms[0], toks, pos, end, env, func(e *Env, np int) bool {
			var rest func(idx int, cur *Env) bool
			rest = func(idx int, cur *Env) bool {
				if idx == len(n.Terms) {
					return cont(cur, np)
				}
				return m.matchRawPrefix(n.Terms[idx], toks, pos, np, cur, func(e2 *Env, np2 int) bool {
					if np2 != np {
						return true
					}
					return rest(idx+1, e2)
				})
			}
			return rest(1, e)
		})

	case *syntax.NotExpr:
		snap := env.Clone()
		hit := false
		m.matchRawPrefix(n.Inner, toks, pos, end, snap, func(_ *Env, np int) bool {
			if np == end {
				hit = true
				return false
			}
			return true
		})
		if !hit {
			return cont(env, end)
		}
		return true

	default:
		// Delegate pure canonical sub-nodes (variables, anagrams, transforms) over alpha-only spans.
		var alphaBuf [alphabet.MaxWordLength]byte
		for split := end; split >= pos; split-- {
			aLen := 0
			hasNonAlpha := false
			for i := pos; i < split; i++ {
				if !toks[i].isAlpha {
					hasNonAlpha = true
					break
				}
				if aLen < len(alphaBuf) {
					alphaBuf[aLen] = toks[i].canon
					aLen++
				}
			}
			if hasNonAlpha {
				continue
			}
			snap := env.Clone()
			stopped := false
			m.matchPrefix(expr, alphaBuf[:aLen], 0, aLen, env, func(e *Env, np int) bool {
				if np != aLen {
					return true
				}
				if !cont(e, split) {
					stopped = true
					return false
				}
				return true
			})
			if stopped {
				return false
			}
			env.CopyFrom(snap)
		}
		return true
	}
}
