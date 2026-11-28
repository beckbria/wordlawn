package search

import (
	"context"
	"fmt"

	"wordlawn/pkg/alphabet"
	"wordlawn/pkg/match"
	"wordlawn/pkg/syntax"
	"wordlawn/pkg/wld"
)

const allAlpha26 uint32 = (1 << alphabet.NumLetters) - 1

// slotFilterHints captures static index-pruning properties derived from a slot expression.
type slotFilterHints struct {
	prefix       []byte
	suffixRev    []byte
	fixedMasks   []uint32 // Non-nil when expression has a single fixed length L and positional letter masks
	reqAlphaMask uint32   // Every candidate must contain all bits in reqAlphaMask
	allowMask    uint32   // Every candidate's letters must be a subset of allowMask
}

func extractHints(expr syntax.Expr, lenIV syntax.Interval, env *match.Env) slotFilterHints {
	h := slotFilterHints{allowMask: allAlpha26}
	h.prefix = extractConstPrefix(expr, env, nil)
	h.suffixRev = extractConstSuffixRev(expr, env, nil)

	if lenIV.Min == lenIV.Max && lenIV.Min >= 1 && lenIV.Min <= wld.MaxBitSliceLength {
		if masks, ok := extractFixedPosMasks(expr, env); ok && len(masks) == lenIV.Min {
			hasConstraint := false
			for _, m := range masks {
				if m != allAlpha26 {
					hasConstraint = true
					break
				}
			}
			if hasConstraint {
				h.fixedMasks = masks
			}
		}
	}

	req, allow := extractAlphaBounds(expr, env)
	h.reqAlphaMask = req
	h.allowMask = allow
	return h
}

func extractConstPrefix(e syntax.Expr, env *match.Env, dst []byte) []byte {
	switch n := e.(type) {
	case *syntax.LiteralExpr:
		if !n.IsPunct {
			return append(dst, n.Canon)
		}
		return dst
	case *syntax.VarRefExpr:
		if env != nil {
			if val, ok := env.Get(n.Name); ok {
				return append(dst, val...)
			}
		}
	case *syntax.GroupExpr:
		return extractConstPrefix(n.Inner, env, dst)
	case *syntax.PhraseGroupExpr:
		return extractConstPrefix(n.Inner, env, dst)
	case *syntax.ConcatExpr:
		for _, it := range n.Items {
			before := len(dst)
			var detBuf [alphabet.MaxWordLength]byte
			if det, ok := match.EvalDeterministic(it, env, detBuf[:0]); ok {
				dst = append(dst, det...)
				continue
			}
			dst = extractConstPrefix(it, env, dst)
			if len(dst) == before || !isFixedDeterministic(it, env) {
				break
			}
		}
		return dst
	case *syntax.AndExpr:
		best := dst
		for _, t := range n.Terms {
			cand := extractConstPrefix(t, env, nil)
			if len(cand) > len(best) {
				best = cand
			}
		}
		return best
	}
	return dst
}

func extractConstSuffixRev(e syntax.Expr, env *match.Env, dst []byte) []byte {
	switch n := e.(type) {
	case *syntax.LiteralExpr:
		if !n.IsPunct {
			return append(dst, n.Canon)
		}
		return dst
	case *syntax.VarRefExpr:
		if env != nil {
			if val, ok := env.Get(n.Name); ok {
				for i := len(val) - 1; i >= 0; i-- {
					dst = append(dst, val[i])
				}
				return dst
			}
		}
	case *syntax.GroupExpr:
		return extractConstSuffixRev(n.Inner, env, dst)
	case *syntax.PhraseGroupExpr:
		return extractConstSuffixRev(n.Inner, env, dst)
	case *syntax.ConcatExpr:
		for i := len(n.Items) - 1; i >= 0; i-- {
			it := n.Items[i]
			var detBuf [alphabet.MaxWordLength]byte
			if det, ok := match.EvalDeterministic(it, env, detBuf[:0]); ok {
				for j := len(det) - 1; j >= 0; j-- {
					dst = append(dst, det[j])
				}
				continue
			}
			dst = extractConstSuffixRev(it, env, dst)
			break
		}
		return dst
	case *syntax.AndExpr:
		best := dst
		for _, t := range n.Terms {
			cand := extractConstSuffixRev(t, env, nil)
			if len(cand) > len(best) {
				best = cand
			}
		}
		return best
	}
	return dst
}

func isFixedDeterministic(e syntax.Expr, env *match.Env) bool {
	var buf [alphabet.MaxWordLength]byte
	_, ok := match.EvalDeterministic(e, env, buf[:0])
	return ok
}

func extractFixedPosMasks(e syntax.Expr, env *match.Env) ([]uint32, bool) {
	switch n := e.(type) {
	case *syntax.LiteralExpr:
		if n.IsPunct {
			return nil, true
		}
		return []uint32{uint32(1) << n.Canon}, true
	case *syntax.AnyLetterExpr:
		return []uint32{allAlpha26}, true
	case *syntax.CharClassExpr:
		return []uint32{n.Mask}, true
	case *syntax.VarRefExpr:
		if env != nil {
			if val, ok := env.Get(n.Name); ok {
				out := make([]uint32, len(val))
				for i, c := range val {
					out[i] = uint32(1) << c
				}
				return out, true
			}
		}
		if n.IsDigit {
			return []uint32{allAlpha26}, true
		}
		return nil, false
	case *syntax.GroupExpr:
		return extractFixedPosMasks(n.Inner, env)
	case *syntax.PhraseGroupExpr:
		return extractFixedPosMasks(n.Inner, env)
	case *syntax.RepeatExpr:
		if n.Min == n.Max && n.Min >= 0 {
			sub, ok := extractFixedPosMasks(n.Inner, env)
			if !ok {
				return nil, false
			}
			out := make([]uint32, 0, len(sub)*n.Min)
			for i := 0; i < n.Min; i++ {
				out = append(out, sub...)
			}
			return out, true
		}
		return nil, false
	case *syntax.ConcatExpr:
		var out []uint32
		for _, it := range n.Items {
			sub, ok := extractFixedPosMasks(it, env)
			if !ok {
				return nil, false
			}
			out = append(out, sub...)
		}
		return out, true
	case *syntax.AndExpr:
		var combined []uint32
		for _, t := range n.Terms {
			sub, ok := extractFixedPosMasks(t, env)
			if !ok {
				continue
			}
			if combined == nil {
				combined = sub
			} else if len(combined) == len(sub) {
				for i := range combined {
					combined[i] &= sub[i]
				}
			}
		}
		if combined != nil {
			return combined, true
		}
	}
	return nil, false
}

func extractAlphaBounds(e syntax.Expr, env *match.Env) (req uint32, allow uint32) {
	allow = allAlpha26
	switch n := e.(type) {
	case *syntax.LiteralExpr:
		if !n.IsPunct {
			m := uint32(1) << n.Canon
			return m, m
		}
		return 0, 0
	case *syntax.CharClassExpr:
		return 0, n.Mask
	case *syntax.RepeatExpr:
		r, a := extractAlphaBounds(n.Inner, env)
		if n.Min == 0 {
			return 0, a
		}
		return r, a
	case *syntax.GroupExpr:
		return extractAlphaBounds(n.Inner, env)
	case *syntax.PhraseGroupExpr:
		return extractAlphaBounds(n.Inner, env)
	case *syntax.ReverseExpr:
		return extractAlphaBounds(n.Inner, env)
	case *syntax.ConcatExpr:
		var cr, ca uint32
		for _, it := range n.Items {
			r, a := extractAlphaBounds(it, env)
			cr |= r
			ca |= a
		}
		return cr, ca
	case *syntax.AndExpr:
		var cr uint32
		ca := allAlpha26
		for _, t := range n.Terms {
			r, a := extractAlphaBounds(t, env)
			cr |= r
			ca &= a
		}
		return cr, ca
	case *syntax.AnagramExpr:
		if len(n.Sub) == 0 {
			var cr, ca uint32
			for _, a := range n.Add {
				r, al := extractAlphaBounds(a, env)
				cr |= r
				ca |= al
			}
			return cr, ca
		}
		// With omissions (`-`), required letters may be omitted, but allowed letters remain bounded by Add.
		var ca uint32
		for _, a := range n.Add {
			_, al := extractAlphaBounds(a, env)
			ca |= al
		}
		return 0, ca
	case *syntax.TransformExpr:
		var buf [alphabet.MaxWordLength]byte
		switch n.Name {
		case "bank":
			if det, ok := match.EvalDeterministic(n.Args[0].Expr, env, buf[:0]); ok {
				m := alphabet.AlphaMask(det)
				return m, m
			}
		case "subbank", "subseq", "drop":
			if det, ok := match.EvalDeterministic(n.Args[0].Expr, env, buf[:0]); ok {
				return 0, alphabet.AlphaMask(det)
			}
		case "superseq":
			if det, ok := match.EvalDeterministic(n.Args[0].Expr, env, buf[:0]); ok {
				return alphabet.AlphaMask(det), allAlpha26
			}
		case "rev", "phrase":
			return extractAlphaBounds(n.Args[0].Expr, env)
		}
	}
	return 0, allAlpha26
}

// ScanSlotCandidates enumerates candidate WordIDs in d matching slotExpr under env using the fastest
// available .wld index (Exact Lookup, Anagram/Bank/Caesar CSR, Forward/Reverse DAFSA, PosBits, or AlphaMask scan).
func ScanSlotCandidates(
	ctx context.Context,
	d *wld.Dictionary,
	slotExpr syntax.Expr,
	lenIV syntax.Interval,
	env *match.Env,
	entryFilter alphabet.EntryFlags,
	yield func(id wld.WordID) bool,
	scanned *uint64,
) (planName string, err error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}

	catMask := entryFilter & alphabet.EntryCategoryMask
	emitID := func(id wld.WordID) bool {
		if scanned != nil {
			*scanned++
		}
		L := d.CanonLen(id)
		if L < lenIV.Min || L > lenIV.Max {
			return true
		}
		if catMask != 0 && (d.EntryFlags(id)&catMask) == 0 {
			return true
		}
		return yield(id)
	}

	// Fast path 1: Fully deterministic canonical target -> O(L log N_L) binary lookup.
	var detBuf [alphabet.MaxWordLength]byte
	if det, ok := match.EvalDeterministic(slotExpr, env, detBuf[:0]); ok {
		start, end := d.LookupRange(det)
		for id := start; id < end; id++ {
			if !emitID(id) {
				break
			}
		}
		return fmt.Sprintf("ExactLookup(%q)", alphabet.CanonToASCII(det)), nil
	}

	// Fast path 2: Direct algebraic CSR probe (<exact>, $bank, $rot).
	if ids, label, ok := tryDirectCSRProbe(d, slotExpr, env); ok {
		for _, id := range ids {
			if !emitID(id) {
				break
			}
		}
		return label, nil
	}

	hints := extractHints(slotExpr, lenIV, env)

	// Fast path 3: Length-bucketed PosBits SIMD intersection for fixed-length patterns.
	if len(hints.fixedMasks) > 0 && d.HasPosBits(lenIV.Min) {
		bs, _ := d.EvalPosMasks(lenIV.Min, hints.fixedMasks, nil)
		d.ForEachBitSetID(lenIV.Min, bs, func(id wld.WordID) bool {
			if ctx.Err() != nil {
				return false
			}
			m := d.AlphaMask(id)
			if (m&hints.reqAlphaMask) != hints.reqAlphaMask || (m&^hints.allowMask) != 0 {
				return true
			}
			return emitID(id)
		})
		return fmt.Sprintf("PosBits(L=%d)", lenIV.Min), nil
	}

	// Estimate candidate bucket total to decide whether Forward/Reverse DAFSA subtrie walk beats bucket scan.
	bucketTotal := uint64(0)
	maxL := min(lenIV.Max, d.MaxWordLength())
	for L := max(1, lenIV.Min); L <= maxL; L++ {
		bucketTotal += uint64(d.BucketCount(L))
	}

	var bestPrefixCount uint64 = ^uint64(0)
	if len(hints.prefix) > 0 && d.ForwardDAFSA() != nil {
		if st, ok := d.ForwardDAFSA().WalkPrefix(hints.prefix); ok {
			bestPrefixCount = uint64(d.ForwardDAFSA().PathCount(st))
		} else {
			return fmt.Sprintf("ForwardDAFSA(%q, empty)", alphabet.CanonToASCII(hints.prefix)), nil
		}
	}

	var bestSuffixCount uint64 = ^uint64(0)
	if len(hints.suffixRev) > 0 && d.ReverseDAFSA() != nil {
		if st, ok := d.ReverseDAFSA().WalkPrefix(hints.suffixRev); ok {
			bestSuffixCount = uint64(d.ReverseDAFSA().PathCount(st))
		} else {
			return "ReverseDAFSA(empty)", nil
		}
	}

	if bestPrefixCount <= bestSuffixCount && bestPrefixCount < bucketTotal {
		fwd := d.ForwardDAFSA()
		fwd.WalkSubtrie(hints.prefix, func(canon []byte) bool {
			if ctx.Err() != nil {
				return false
			}
			if len(canon) < lenIV.Min || len(canon) > lenIV.Max {
				return true
			}
			start, end := d.LookupRange(canon)
			for id := start; id < end; id++ {
				if !emitID(id) {
					return false
				}
			}
			return true
		})
		return fmt.Sprintf("ForwardDAFSA(%q, %d paths)", alphabet.CanonToASCII(hints.prefix), bestPrefixCount), nil
	}

	if bestSuffixCount < bucketTotal {
		rev := d.ReverseDAFSA()
		var fwdBuf [alphabet.MaxWordLength]byte
		rev.WalkSubtrie(hints.suffixRev, func(revCanon []byte) bool {
			if ctx.Err() != nil {
				return false
			}
			L := len(revCanon)
			if L < lenIV.Min || L > lenIV.Max {
				return true
			}
			for i := 0; i < L; i++ {
				fwdBuf[i] = revCanon[L-1-i]
			}
			start, end := d.LookupRange(fwdBuf[:L])
			for id := start; id < end; id++ {
				if !emitID(id) {
					return false
				}
			}
			return true
		})
		return fmt.Sprintf("ReverseDAFSA(%d paths)", bestSuffixCount), nil
	}

	// General path: scan feasible length buckets with O(1) AlphaMask pre-filtering.
	step := 0
	for L := max(1, lenIV.Min); L <= maxL; L++ {
		start, end := d.BucketRange(L)
		for id := start; id < end; id++ {
			step++
			if step&0xFFF == 0 && ctx.Err() != nil {
				return "", ctx.Err()
			}
			m := d.AlphaMask(id)
			if (m&hints.reqAlphaMask) != hints.reqAlphaMask || (m&^hints.allowMask) != 0 {
				continue
			}
			if !emitID(id) {
				return fmt.Sprintf("BucketScan(L=%d..%d)", lenIV.Min, maxL), nil
			}
		}
	}
	return fmt.Sprintf("BucketScan(L=%d..%d)", lenIV.Min, maxL), nil
}

func tryDirectCSRProbe(d *wld.Dictionary, expr syntax.Expr, env *match.Env) ([]wld.WordID, string, bool) {
	switch n := expr.(type) {
	case *syntax.GroupExpr:
		return tryDirectCSRProbe(d, n.Inner, env)
	case *syntax.AndExpr:
		for _, t := range n.Terms {
			if ids, label, ok := tryDirectCSRProbe(d, t, env); ok {
				return ids, label, true
			}
		}
	case *syntax.AnagramExpr:
		if len(n.Sub) == 0 && len(n.Add) == 1 {
			var buf [alphabet.MaxWordLength]byte
			if det, ok := match.EvalDeterministic(n.Add[0], env, buf[:0]); ok {
				return d.LookupAnagramCanon(det, nil), fmt.Sprintf("AnagCSR(%q)", alphabet.CanonToASCII(det)), true
			}
		}
	case *syntax.TransformExpr:
		var buf [alphabet.MaxWordLength]byte
		switch n.Name {
		case "bank":
			if det, ok := match.EvalDeterministic(n.Args[0].Expr, env, buf[:0]); ok {
				mask := alphabet.AlphaMask(det)
				return d.LookupBank(mask, nil), fmt.Sprintf("BankCSR(0x%07x)", mask), true
			}
		case "rot":
			if det, ok := match.EvalDeterministic(n.Args[0].Expr, env, buf[:0]); ok {
				return d.LookupCaesarDiff(det, nil), fmt.Sprintf("DiffCSR(%q)", alphabet.CanonToASCII(det)), true
			}
		}
	}
	return nil, "", false
}

func (e *Engine) execSingleSlot(
	ctx context.Context,
	rq *syntax.ResolvedQuery,
	req Request,
	emit func(ResultTuple) bool,
	scanned *uint64,
) (string, error) {
	slot := rq.Query.Slots[0]
	sInfo := rq.Slots[0]

	dicts, err := resolveSlotDicts(slot.DictAlias, req.Dictionaries)
	if err != nil {
		return "", err
	}

	if sInfo.HasPhraseTransform {
		return e.execPhraseSlot(ctx, rq, dicts, req, emit, scanned)
	}

	entryFilter := req.EntryFilter
	if sInfo.HasExplicitSpace {
		entryFilter |= alphabet.FlagPhrase
	}

	bounds := make(map[byte]syntax.Interval, len(rq.Vars))
	for k, v := range rq.Vars {
		bounds[k] = v.Length
	}
	m := match.NewMatcher(match.Options{
		ExclusiveDigitVars: req.ExclusiveDigitVars,
		ComputeBalances:    req.ShowBalances || req.Sort == SortSmartBalance,
	}, bounds)

	var planParts []string
	env := match.NewEnv()

	for dictIdx, db := range dicts {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		planName, err := ScanSlotCandidates(ctx, db.Dict, slot.Expr, sInfo.Length, nil, entryFilter, func(id wld.WordID) bool {
			env.Reset()
			canon := db.Dict.CanonBytes(id)
			disp := db.Dict.DisplayString(id)
			if !m.Match(slot.Expr, canon, disp, env) {
				return true
			}
			bal, balCnt := env.FormatBalance()
			rt := ResultTuple{
				Slots: []MatchedWord{{
					Word:          disp,
					Annotation:    db.Dict.Annotation(id),
					DictName:      db.Name,
					DictIndex:     dictIdx,
					WordID:        id,
					LogFreq:       db.Dict.LogFreq(id),
					CanonLen:      len(canon),
					HasDefinition: db.Dict.EntryFlags(id)&alphabet.FlagHasDef != 0,
				}},
				Bindings:       env.ExtractBindings(rq.Extractions),
				Balance:        bal,
				BalanceLetters: balCnt,
				JointScore:     uint32(db.Dict.LogFreq(id)),
			}
			return emit(rt)
		}, scanned)
		if err != nil {
			return "", err
		}
		planParts = append(planParts, fmt.Sprintf("%s:%s", db.Name, planName))
	}

	return fmt.Sprintf("SingleSlot[%s]", joinComma(planParts)), nil
}

func joinComma(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	out := parts[0]
	for _, p := range parts[1:] {
		out += ", " + p
	}
	return out
}
