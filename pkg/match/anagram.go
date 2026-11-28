package match

import (
	"math/bits"

	"wordlawn/pkg/alphabet"
	"wordlawn/pkg/syntax"
)

type anagPool struct {
	reqCounts    [alphabet.NumLetters]int
	optCounts    [alphabet.NumLetters]int // From optional letters like `a?` inside <...>
	choiceMasks  []uint32                 // Required single-letter choice lists
	unboundDigits []byte                  // Unbound digit variables ('0'..'9')
	unboundSpans  []byte                  // Unbound span variables ('A'..'Z')
	slices       []syntax.Expr            // Contiguous (subpattern) slices inside <...>
	blankMin     int
	blankMax     int // -1 for unbounded (.*)
	omitMin      int
	omitMax      int // -1 for unbounded (- .*)
	subCounts    [alphabet.NumLetters]int
	invalid      bool
}

func (m *Matcher) buildAnagPool(anag *syntax.AnagramExpr, env *Env) anagPool {
	var p anagPool
	for _, addExpr := range anag.Add {
		collectAnagAdd(addExpr, env, &p)
	}
	for _, subExpr := range anag.Sub {
		collectAnagSub(subExpr, env, &p)
	}
	// Apply explicit letter removals (e.g. `<pastes - s>`) directly to reqCounts.
	for c := 0; c < alphabet.NumLetters; c++ {
		if p.subCounts[c] > 0 {
			if p.reqCounts[c] < p.subCounts[c] {
				p.invalid = true
				return p
			}
			p.reqCounts[c] -= p.subCounts[c]
		}
	}
	return p
}

func addBlankRange(curMin, curMax *int, addMin, addMax int) {
	*curMin += addMin
	if *curMax < 0 || addMax < 0 {
		*curMax = -1
	} else {
		*curMax += addMax
	}
}

func collectAnagAdd(e syntax.Expr, env *Env, p *anagPool) {
	switch n := e.(type) {
	case *syntax.LiteralExpr:
		if !n.IsPunct && n.Canon < alphabet.NumLetters {
			p.reqCounts[n.Canon]++
		}
	case *syntax.AnyLetterExpr:
		addBlankRange(&p.blankMin, &p.blankMax, 1, 1)
	case *syntax.CharClassExpr:
		p.choiceMasks = append(p.choiceMasks, n.Mask)
	case *syntax.VarRefExpr:
		if val, ok := env.Get(n.Name); ok {
			for _, c := range val {
				p.reqCounts[c]++
			}
		} else if n.IsDigit {
			p.unboundDigits = append(p.unboundDigits, n.Name)
		} else {
			p.unboundSpans = append(p.unboundSpans, n.Name)
		}
	case *syntax.GroupExpr:
		// Parenthesized sub-pattern inside <...> matches a contiguous slice (e.g. <balderd(ash)>).
		p.slices = append(p.slices, n.Inner)
	case *syntax.ConcatExpr:
		for _, it := range n.Items {
			collectAnagAdd(it, env, p)
		}
	case *syntax.RepeatExpr:
		switch inner := n.Inner.(type) {
		case *syntax.AnyLetterExpr:
			addBlankRange(&p.blankMin, &p.blankMax, n.Min, n.Max)
		case *syntax.LiteralExpr:
			if !inner.IsPunct {
				p.reqCounts[inner.Canon] += n.Min
				if n.Max < 0 {
					addBlankRange(&p.blankMin, &p.blankMax, 0, -1)
				} else if n.Max > n.Min {
					p.optCounts[inner.Canon] += n.Max - n.Min
				}
			}
		case *syntax.CharClassExpr:
			for i := 0; i < n.Min; i++ {
				p.choiceMasks = append(p.choiceMasks, inner.Mask)
			}
			if n.Max < 0 {
				addBlankRange(&p.blankMin, &p.blankMax, 0, -1)
			} else if n.Max > n.Min {
				addBlankRange(&p.blankMin, &p.blankMax, 0, n.Max-n.Min)
			}
		default:
			p.slices = append(p.slices, n)
		}
	default:
		// Arbitrary sub-expressions (e.g. $rev(X), ~X) evaluate deterministically if bound, else as a slice.
		var buf [alphabet.MaxWordLength]byte
		if det, ok := EvalDeterministic(e, env, buf[:0]); ok {
			for _, c := range det {
				p.reqCounts[c]++
			}
		} else {
			p.slices = append(p.slices, e)
		}
	}
}

func collectAnagSub(e syntax.Expr, env *Env, p *anagPool) {
	switch n := e.(type) {
	case *syntax.LiteralExpr:
		if !n.IsPunct && n.Canon < alphabet.NumLetters {
			p.subCounts[n.Canon]++
		}
	case *syntax.AnyLetterExpr:
		addBlankRange(&p.omitMin, &p.omitMax, 1, 1)
	case *syntax.VarRefExpr:
		if val, ok := env.Get(n.Name); ok {
			for _, c := range val {
				p.subCounts[c]++
			}
		} else if n.IsDigit {
			addBlankRange(&p.omitMin, &p.omitMax, 1, 1)
		} else {
			addBlankRange(&p.omitMin, &p.omitMax, 1, -1)
		}
	case *syntax.ConcatExpr:
		for _, it := range n.Items {
			collectAnagSub(it, env, p)
		}
	case *syntax.RepeatExpr:
		if _, ok := n.Inner.(*syntax.AnyLetterExpr); ok {
			addBlankRange(&p.omitMin, &p.omitMax, n.Min, n.Max)
			return
		}
		if lit, ok := n.Inner.(*syntax.LiteralExpr); ok && !lit.IsPunct {
			p.subCounts[lit.Canon] += n.Min
			if n.Max < 0 {
				addBlankRange(&p.omitMin, &p.omitMax, 0, -1)
			} else if n.Max > n.Min {
				addBlankRange(&p.omitMin, &p.omitMax, 0, n.Max-n.Min)
			}
		}
	}
}

// matchAnagram matches AnagramExpr against a prefix canon[pos:split] (trying full remaining span first,
// or exact expected length when deterministic).
func (m *Matcher) matchAnagram(
	anag *syntax.AnagramExpr,
	canon []byte,
	pos, end int,
	env *Env,
	cont func(*Env, int) bool,
) bool {
	pool := m.buildAnagPool(anag, env)
	if pool.invalid {
		return true
	}

	// Compute fixed expected length when no wildcards, omissions, optional letters, slices, or unbound spans exist.
	reqTotal := 0
	optTotal := 0
	for c := 0; c < alphabet.NumLetters; c++ {
		reqTotal += pool.reqCounts[c]
		optTotal += pool.optCounts[c]
	}
	fixedItems := reqTotal + len(pool.choiceMasks) + len(pool.unboundDigits)
	if len(pool.slices) == 0 && len(pool.unboundSpans) == 0 && optTotal == 0 &&
		pool.blankMin == pool.blankMax && pool.omitMin == pool.omitMax {
		targetLen := fixedItems + pool.blankMin - pool.omitMin
		if targetLen < 0 || pos+targetLen > end {
			return true
		}
		return m.matchAnagramExactSpan(&pool, canon[pos:pos+targetLen], env, func(e *Env) bool {
			return cont(e, pos+targetLen)
		})
	}

	// General variable-length anagram span (e.g. super-anagram, sub-anagram, or embedded in ConcatExpr).
	for split := end; split >= pos; split-- {
		seg := canon[pos:split]
		if !m.matchAnagramExactSpan(&pool, seg, env, func(e *Env) bool {
			return cont(e, split)
		}) {
			return false
		}
	}
	return true
}

func (m *Matcher) matchAnagramExactSpan(
	pool *anagPool,
	seg []byte,
	env *Env,
	yield func(*Env) bool,
) bool {
	// Step 1: Claim disjoint contiguous slices for any embedded `(subpattern)` items.
	if len(pool.slices) > 0 {
		claimed := make([]bool, len(seg))
		return m.claimAnagSlices(pool, 0, seg, claimed, env, yield)
	}
	var avail [alphabet.NumLetters]int
	for _, c := range seg {
		avail[c]++
	}
	return m.solveAnagMultiset(pool, &avail, len(seg), env, yield)
}

func (m *Matcher) claimAnagSlices(
	pool *anagPool,
	sliceIdx int,
	seg []byte,
	claimed []bool,
	env *Env,
	yield func(*Env) bool,
) bool {
	if sliceIdx == len(pool.slices) {
		var avail [alphabet.NumLetters]int
		rem := 0
		for i, c := range seg {
			if !claimed[i] {
				avail[c]++
				rem++
			}
		}
		return m.solveAnagMultiset(pool, &avail, rem, env, yield)
	}

	sub := pool.slices[sliceIdx]
	for start := 0; start < len(seg); start++ {
		if claimed[start] {
			continue
		}
		// Find longest unclaimed contiguous run starting at start.
		runEnd := start
		for runEnd < len(seg) && !claimed[runEnd] {
			runEnd++
		}
		snap := env.Clone()
		stopped := false
		m.matchPrefix(sub, seg, start, runEnd, env, func(e *Env, nextPos int) bool {
			if nextPos <= start {
				return true
			}
			for i := start; i < nextPos; i++ {
				claimed[i] = true
			}
			kg := m.claimAnagSlices(pool, sliceIdx+1, seg, claimed, e, yield)
			for i := start; i < nextPos; i++ {
				claimed[i] = false
			}
			if !kg {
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

func (m *Matcher) solveAnagMultiset(
	pool *anagPool,
	avail *[alphabet.NumLetters]int,
	remTotal int,
	env *Env,
	yield func(*Env) bool,
) bool {
	// Step 2: Check reqCounts against avail under omission budget [omitMin, omitMax].
	var excess [alphabet.NumLetters]int
	var missing [alphabet.NumLetters]int
	totalMissing := 0
	totalExcess := 0
	for c := 0; c < alphabet.NumLetters; c++ {
		diff := avail[c] - pool.reqCounts[c]
		if diff < 0 {
			missing[c] = -diff
			totalMissing += -diff
		} else if diff > 0 {
			excess[c] = diff
			totalExcess += diff
		}
	}

	if pool.omitMax >= 0 && totalMissing > pool.omitMax {
		return true
	}

	// Consume optional letters (e.g. `a?` inside <...>) from excess before counting blanks.
	for c := 0; c < alphabet.NumLetters; c++ {
		if pool.optCounts[c] > 0 && excess[c] > 0 {
			use := min(pool.optCounts[c], excess[c])
			excess[c] -= use
			totalExcess -= use
		}
	}

	// Fast path: no choice masks, no unbound vars.
	if len(pool.choiceMasks) == 0 && len(pool.unboundDigits) == 0 && len(pool.unboundSpans) == 0 {
		// Determine whether extra omissions can balance against blanks when omitMin > totalMissing.
		extraOmit := max(0, pool.omitMin-totalMissing)
		neededBlanks := totalExcess + extraOmit
		if neededBlanks < pool.blankMin {
			// Can we omit more required letters and cover with extra blanks?
			gap := pool.blankMin - neededBlanks
			reqSum := 0
			for c := 0; c < alphabet.NumLetters; c++ {
				reqSum += pool.reqCounts[c]
			}
			maxAddOmit := reqSum - totalMissing - extraOmit
			if pool.omitMax >= 0 {
				maxAddOmit = min(maxAddOmit, pool.omitMax-totalMissing-extraOmit)
			}
			if gap > maxAddOmit {
				return true
			}
			neededBlanks += gap
		}
		if pool.blankMax >= 0 && neededBlanks > pool.blankMax {
			return true
		}
		if m.opts.ComputeBalances {
			env.HasBalance = true
			env.Balance = [alphabet.NumLetters]int8{}
			for c := 0; c < alphabet.NumLetters; c++ {
				env.Balance[c] = int8(excess[c] - missing[c])
			}
		}
		return yield(env)
	}

	// General path: assign choice masks and unbound digit variables from excess letters.
	var assignChoices func(ci int) bool
	var assignDigits func(di int) bool

	assignDigits = func(di int) bool {
		if di == len(pool.unboundDigits) {
			if len(pool.unboundSpans) > 0 {
				// Bind a single unbound span variable to the remaining sorted excess letters (canonical representative).
				if len(pool.unboundSpans) == 1 && totalExcess >= 1 {
					vname := pool.unboundSpans[0]
					spanVal := make([]byte, 0, totalExcess)
					for c := 0; c < alphabet.NumLetters; c++ {
						for k := 0; k < excess[c]; k++ {
							spanVal = append(spanVal, byte(c))
						}
					}
					env.Set(vname, spanVal)
					kg := yield(env)
					if !kg {
						return false
					}
					env.Unset(vname)
				}
				return true
			}
			extraOmit := max(0, pool.omitMin-totalMissing)
			blanks := totalExcess + extraOmit
			if blanks < pool.blankMin || (pool.blankMax >= 0 && blanks > pool.blankMax) {
				return true
			}
			if m.opts.ComputeBalances {
				env.HasBalance = true
				env.Balance = [alphabet.NumLetters]int8{}
				for c := 0; c < alphabet.NumLetters; c++ {
					env.Balance[c] = int8(excess[c] - missing[c])
				}
			}
			return yield(env)
		}

		vname := pool.unboundDigits[di]
		if existing, ok := env.Get(vname); ok {
			c := existing[0]
			if excess[c] == 0 {
				return true
			}
			excess[c]--
			totalExcess--
			kg := assignDigits(di + 1)
			excess[c]++
			totalExcess++
			return kg
		}

		for c := 0; c < alphabet.NumLetters; c++ {
			if excess[c] == 0 {
				continue
			}
			if m.opts.ExclusiveDigitVars && digitValueTaken(env, vname, byte(c)) {
				continue
			}
			excess[c]--
			totalExcess--
			env.Set(vname, []byte{byte(c)})
			kg := assignDigits(di + 1)
			excess[c]++
			totalExcess++
			if !kg {
				return false
			}
			env.Unset(vname)
		}
		return true
	}

	assignChoices = func(ci int) bool {
		if ci == len(pool.choiceMasks) {
			return assignDigits(0)
		}
		mask := pool.choiceMasks[ci]
		for mask != 0 {
			c := bits.TrailingZeros32(mask)
			mask &= mask - 1
			if excess[c] == 0 {
				continue
			}
			excess[c]--
			totalExcess--
			kg := assignChoices(ci + 1)
			excess[c]++
			totalExcess++
			if !kg {
				return false
			}
		}
		// Allow omitting this choice list if within omission budget.
		if pool.omitMax < 0 || totalMissing < pool.omitMax {
			totalMissing++
			kg := assignChoices(ci + 1)
			totalMissing--
			return kg
		}
		return true
	}

	return assignChoices(0)
}
