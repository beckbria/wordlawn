package search

import (
	"bytes"
	"context"
	"fmt"
	"slices"

	"wordlawn/pkg/alphabet"
	"wordlawn/pkg/match"
	"wordlawn/pkg/plan"
	"wordlawn/pkg/syntax"
	"wordlawn/pkg/wld"
)

func init() {
	defaultMultiSlotExec = execMultiSlot
}

// Explain parses, analyzes, and plans req without executing the search, returning the physical plan summary.
func (e *Engine) Explain(req Request) (string, error) {
	req = normalizeRequest(req)
	rq, err := e.parseRequest(req)
	if err != nil {
		return "", err
	}
	if len(rq.Slots) == 1 && len(rq.Query.Constraints) == 0 {
		if rq.Slots[0].HasPhraseTransform {
			return "AStarPhrase", nil
		}
		return fmt.Sprintf("SingleSlot(L=%d..%d)", rq.Slots[0].Length.Min, rq.Slots[0].Length.Max), nil
	}
	slotDicts, stats, err := buildSlotPlanStats(rq, req)
	if err != nil {
		return "", err
	}
	_ = slotDicts
	p := plan.BuildPlan(rq, stats)
	return p.Explain(), nil
}

func buildSlotPlanStats(rq *syntax.ResolvedQuery, req Request) ([][]DictBinding, []plan.SlotStats, error) {
	n := len(rq.Slots)
	slotDicts := make([][]DictBinding, n)
	stats := make([]plan.SlotStats, n)

	for i, s := range rq.Slots {
		dbs, err := resolveSlotDicts(s.DictAlias, req.Dictionaries)
		if err != nil {
			return nil, nil, err
		}
		slotDicts[i] = dbs
		var total uint32
		for _, db := range dbs {
			total += db.Dict.WordCount()
		}
		dbsCopy := dbs
		stats[i] = plan.SlotStats{
			DictName:   dbs[0].Name,
			TotalWords: total,
			BucketCount: func(L int) uint32 {
				var c uint32
				for _, db := range dbsCopy {
					c += db.Dict.BucketCount(L)
				}
				return c
			},
			PrefixCount: func(pref []byte) uint32 {
				var c uint32
				for _, db := range dbsCopy {
					if fwd := db.Dict.ForwardDAFSA(); fwd != nil {
						if st, ok := fwd.WalkPrefix(pref); ok {
							c += fwd.PathCount(st)
						}
					} else {
						c += db.Dict.WordCount()
					}
				}
				return c
			},
			SuffixCount: func(revSuf []byte) uint32 {
				var c uint32
				for _, db := range dbsCopy {
					if rev := db.Dict.ReverseDAFSA(); rev != nil {
						if st, ok := rev.WalkPrefix(revSuf); ok {
							c += rev.PathCount(st)
						}
					} else {
						c += db.Dict.WordCount()
					}
				}
				return c
			},
		}
	}
	return slotDicts, stats, nil
}

func execMultiSlot(
	ctx context.Context,
	rq *syntax.ResolvedQuery,
	req Request,
	emit func(ResultTuple) bool,
	scanned *uint64,
) (string, error) {
	slotDicts, stats, err := buildSlotPlanStats(rq, req)
	if err != nil {
		return "", err
	}
	p := plan.BuildPlan(rq, stats)

	bounds := make(map[byte]syntax.Interval, len(rq.Vars))
	for k, v := range rq.Vars {
		bounds[k] = v.Length
	}
	m := match.NewMatcher(match.Options{
		ExclusiveDigitVars: req.ExclusiveDigitVars,
		ComputeBalances:    req.ShowBalances || req.Sort == SortSmartBalance,
	}, bounds)

	switch p.Kind {
	case plan.PlanFodderExactCover:
		err = execFodderExactCover(ctx, rq, p.FodderCover, slotDicts, req, m, emit, scanned)
	case plan.PlanSpoonerismHashJoin:
		err = execSpoonerismJoin(ctx, rq, p.Spoonerism, slotDicts[0], req, m, emit, scanned)
	default:
		err = execGeneralJoin(ctx, rq, p, slotDicts, req, m, emit, scanned)
	}
	if err != nil && ctx.Err() == nil {
		return p.Explain(), err
	}
	return p.Explain(), nil
}

func makeMatchedWord(db DictBinding, dictIdx int, id wld.WordID) MatchedWord {
	return MatchedWord{
		Word:          db.Dict.DisplayString(id),
		Annotation:    db.Dict.Annotation(id),
		DictName:      db.Name,
		DictIndex:     dictIdx,
		WordID:        id,
		LogFreq:       db.Dict.LogFreq(id),
		CanonLen:      db.Dict.CanonLen(id),
		HasDefinition: db.Dict.EntryFlags(id)&alphabet.FlagHasDef != 0,
	}
}

func slotEntryFilter(req Request, sInfo syntax.SlotInfo) alphabet.EntryFlags {
	f := req.EntryFilter
	if sInfo.HasExplicitSpace {
		f |= alphabet.FlagPhrase
	}
	return f
}

// --- General Cost-Based Join Executor ---

func execGeneralJoin(
	ctx context.Context,
	rq *syntax.ResolvedQuery,
	p *plan.Plan,
	slotDicts [][]DictBinding,
	req Request,
	m *match.Matcher,
	emit func(ResultTuple) bool,
	scanned *uint64,
) error {
	nSlots := len(rq.Slots)
	chosen := make([]MatchedWord, nSlots)
	seenTuples := make(map[string]bool)
	stopped := false

	emitTuple := func(env *match.Env) bool {
		if !evalConstraints(rq.Query.Constraints, m, env) {
			return true
		}
		// Deduplicate identical display tuples (e.g. from multiple binding splits of the same word).
		var keyBuf bytes.Buffer
		var score uint32
		for i := 0; i < nSlots; i++ {
			if i > 0 {
				keyBuf.WriteByte('\x00')
			}
			keyBuf.WriteString(chosen[i].Word)
			score += uint32(chosen[i].LogFreq)
		}
		if env.RotShift >= 0 {
			keyBuf.WriteByte('\x01')
			keyBuf.WriteByte(byte(env.RotShift))
		}
		key := keyBuf.String()
		if seenTuples[key] {
			return true
		}
		seenTuples[key] = true

		bal, balCnt := env.FormatBalance()
		rt := ResultTuple{
			Slots:          slices.Clone(chosen),
			Bindings:       env.ExtractBindings(rq.Extractions),
			Balance:        bal,
			BalanceLetters: balCnt,
			JointScore:     score,
		}
		if !emit(rt) {
			stopped = true
			return false
		}
		return true
	}

	var runStep func(stepIdx int, env *match.Env) bool
	runStep = func(stepIdx int, env *match.Env) bool {
		if stopped || ctx.Err() != nil {
			return false
		}
		if stepIdx == len(p.Steps) {
			return emitTuple(env)
		}

		st := p.Steps[stepIdx]
		slotIdx := st.SlotIdx
		slot := rq.Query.Slots[slotIdx]
		sInfo := rq.Slots[slotIdx]
		eFilter := slotEntryFilter(req, sInfo)
		catMask := eFilter & alphabet.EntryCategoryMask
		dbs := slotDicts[slotIdx]

		onCandidate := func(db DictBinding, dictIdx int, id wld.WordID) bool {
			if stopped || ctx.Err() != nil {
				return false
			}
			if catMask != 0 && (db.Dict.EntryFlags(id)&catMask) == 0 {
				return true
			}
			canon := db.Dict.CanonBytes(id)
			if len(canon) < sInfo.Length.Min || len(canon) > sInfo.Length.Max {
				return true
			}
			disp := db.Dict.DisplayString(id)
			chosen[slotIdx] = makeMatchedWord(db, dictIdx, id)

			m.MatchAll(slot.Expr, canon, disp, env, func(nextEnv *match.Env) bool {
				if slot.BindVar != 0 {
					if existing, ok := nextEnv.Get(slot.BindVar); ok && !bytes.Equal(existing, canon) {
						return true
					}
					nextEnv.Set(slot.BindVar, canon)
				}
				return runStep(stepIdx+1, nextEnv)
			})
			return !stopped && ctx.Err() == nil
		}

		switch st.Op {
		case plan.OpPrefixAnagProbe:
			// Walk the prefix subtrie (e.g. "p" for `p<X>`) and probe AnagCSR in the partner slot's dictionary.
			for dictIdx, db := range dbs {
				fwd := db.Dict.ForwardDAFSA()
				if fwd == nil {
					_, _ = ScanSlotCandidates(ctx, db.Dict, slot.Expr, sInfo.Length, env, eFilter, func(id wld.WordID) bool {
						return onCandidate(db, dictIdx, id)
					}, scanned)
					continue
				}
				// Find partner slot that references st.TargetVar directly so we can probe its AnagCSR immediately.
				partnerDicts := dbs
				for psi, ps := range rq.Slots {
					if psi != slotIdx && slices.Contains(ps.Vars, st.TargetVar) {
						partnerDicts = slotDicts[psi]
						break
					}
				}
				fwd.WalkSubtrie(st.PrefixBytes, func(canon []byte) bool {
					if stopped || ctx.Err() != nil {
						return false
					}
					if len(canon) < sInfo.Length.Min || len(canon) > sInfo.Length.Max || len(canon) <= len(st.PrefixBytes) {
						return true
					}
					suffix := canon[len(st.PrefixBytes):]
					// Probe partner dictionary's AnagCSR to get all candidate values for TargetVar in O(1).
					var seenX [][]byte
					for _, pdb := range partnerDicts {
						for _, pid := range pdb.Dict.LookupAnagramCanon(suffix, nil) {
							xCanon := pdb.Dict.CanonBytes(pid)
							dup := false
							for _, prev := range seenX {
								if bytes.Equal(prev, xCanon) {
									dup = true
									break
								}
							}
							if dup {
								continue
							}
							seenX = append(seenX, xCanon)

							start, end := db.Dict.LookupRange(canon)
							for id := start; id < end; id++ {
								if scanned != nil {
									*scanned++
								}
								if catMask != 0 && (db.Dict.EntryFlags(id)&catMask) == 0 {
									continue
								}
								disp := db.Dict.DisplayString(id)
								nextEnv := env.Clone()
								nextEnv.Set(st.TargetVar, xCanon)
								if !m.Match(slot.Expr, canon, disp, nextEnv) {
									continue
								}
								if slot.BindVar != 0 {
									nextEnv.Set(slot.BindVar, canon)
								}
								chosen[slotIdx] = makeMatchedWord(db, dictIdx, id)
								if !runStep(stepIdx+1, nextEnv) {
									return false
								}
							}
						}
					}
					return !stopped && ctx.Err() == nil
				})
			}
			return !stopped

		case plan.OpExactProbe:
			var detBuf [alphabet.MaxWordLength]byte
			det, ok := match.EvalDeterministic(slot.Expr, env, detBuf[:0])
			if !ok {
				return true
			}
			for dictIdx, db := range dbs {
				start, end := db.Dict.LookupRange(det)
				for id := start; id < end; id++ {
					if scanned != nil {
						*scanned++
					}
					if !onCandidate(db, dictIdx, id) {
						return false
					}
				}
			}
			return !stopped

		case plan.OpAnagramCSR:
			base, ok := env.Get(st.TargetVar)
			if !ok {
				return true
			}
			baseCounts := alphabet.LetterCounts(base)
			for _, c := range st.ExtraLit {
				baseCounts[c]++
			}
			var idScratch []wld.WordID
			if st.ExtraDigit != 0 {
				// Transaddition `<1X>`: 26 O(1) CSR lookups!
				for c := byte(0); c < alphabet.NumLetters; c++ {
					if stopped || ctx.Err() != nil {
						return false
					}
					if req.ExclusiveDigitVars {
						if prev, bound := env.Get(st.ExtraDigit); bound && (len(prev) != 1 || prev[0] != c) {
							continue
						}
					}
					baseCounts[c]++
					for dictIdx, db := range dbs {
						hits := db.Dict.LookupAnagramCounts(&baseCounts, idScratch[:0])
						for _, id := range hits {
							if scanned != nil {
								*scanned++
							}
							if !onCandidate(db, dictIdx, id) {
								baseCounts[c]--
								return false
							}
						}
					}
					baseCounts[c]--
				}
			} else {
				for dictIdx, db := range dbs {
					hits := db.Dict.LookupAnagramCounts(&baseCounts, idScratch[:0])
					for _, id := range hits {
						if scanned != nil {
							*scanned++
						}
						if !onCandidate(db, dictIdx, id) {
							return false
						}
					}
				}
			}
			return !stopped

		case plan.OpBankCSR:
			base, ok := env.Get(st.TargetVar)
			if !ok {
				return true
			}
			mask := alphabet.AlphaMask(base)
			var idScratch []wld.WordID
			for dictIdx, db := range dbs {
				hits := db.Dict.LookupBank(mask, idScratch[:0])
				for _, id := range hits {
					if scanned != nil {
						*scanned++
					}
					if !onCandidate(db, dictIdx, id) {
						return false
					}
				}
			}
			return !stopped

		case plan.OpCaesarCSR:
			base, ok := env.Get(st.TargetVar)
			if !ok {
				return true
			}
			var idScratch []wld.WordID
			for dictIdx, db := range dbs {
				hits := db.Dict.LookupCaesarDiff(base, idScratch[:0])
				for _, id := range hits {
					if scanned != nil {
						*scanned++
					}
					if !onCandidate(db, dictIdx, id) {
						return false
					}
				}
			}
			return !stopped

		default:
			// OpDriveScan / OpIndexedNested: leverage ScanSlotCandidates with currently bound env.
			for dictIdx, db := range dbs {
				_, _ = ScanSlotCandidates(ctx, db.Dict, slot.Expr, sInfo.Length, env, eFilter, func(id wld.WordID) bool {
					return onCandidate(db, dictIdx, id)
				}, scanned)
				if stopped || ctx.Err() != nil {
					return false
				}
			}
			return !stopped
		}
	}

	runStep(0, match.NewEnv())
	return nil
}

// --- Specialized Partitioned Hash Join for 4-Slot Spoonerisms ---

func execSpoonerismJoin(
	ctx context.Context,
	rq *syntax.ResolvedQuery,
	sp *plan.SpoonerismSpec,
	dbs []DictBinding,
	req Request,
	m *match.Matcher,
	emit func(ResultTuple) bool,
	scanned *uint64,
) error {
	db := dbs[0]
	d := db.Dict
	catMask := slotEntryFilter(req, rq.Slots[0]) & alphabet.EntryCategoryMask

	type onsetWord struct {
		onset string
		id    wld.WordID
	}
	rimeToOnsets := make(map[string][]onsetWord)
	onsetToRimes := make(map[string]map[string]wld.WordID)

	slot0Expr := rq.Query.Slots[0].Expr
	env := match.NewEnv()

	for id := wld.WordID(0); id < wld.WordID(d.WordCount()); id++ {
		if uint32(id)&0xFFF == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		if scanned != nil {
			*scanned++
		}
		if catMask != 0 && (d.EntryFlags(id)&catMask) == 0 {
			continue
		}
		canon := d.CanonBytes(id)
		disp := d.DisplayString(id)
		env.Reset()
		if !m.Match(slot0Expr, canon, disp, env) {
			continue
		}
		aBytes, okA := env.Get(sp.VarA)
		xBytes, okX := env.Get(sp.VarX)
		if !okA || !okX {
			continue
		}
		onset := alphabet.CanonToASCII(aBytes)
		rime := alphabet.CanonToASCII(xBytes)
		if onsetToRimes[onset] == nil {
			onsetToRimes[onset] = make(map[string]wld.WordID)
		}
		if _, exists := onsetToRimes[onset][rime]; exists {
			continue
		}
		onsetToRimes[onset][rime] = id
		rimeToOnsets[rime] = append(rimeToOnsets[rime], onsetWord{onset: onset, id: id})
	}

	// For every rime X having >= 2 valid onsets, pair (A, B) and find partner rimes Y present under both A and B.
	seen := make(map[string]bool)
	for rimeX, onsets := range rimeToOnsets {
		if len(onsets) < 2 {
			continue
		}
		slices.SortFunc(onsets, func(a, b onsetWord) int {
			if a.onset < b.onset {
				return -1
			}
			if a.onset > b.onset {
				return 1
			}
			return 0
		})
		for i := 0; i < len(onsets); i++ {
			for j := i + 1; j < len(onsets); j++ {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				aOnset := onsets[i]
				bOnset := onsets[j]
				rimesA := onsetToRimes[aOnset.onset]
				rimesB := onsetToRimes[bOnset.onset]
				// Iterate the smaller rime map for O(min(|rimesA|, |rimesB|)) intersection.
				iterMap, probeMap := rimesA, rimesB
				swapped := false
				if len(rimesB) < len(rimesA) {
					iterMap, probeMap = rimesB, rimesA
					swapped = true
				}
				for rimeY, id1 := range iterMap {
					if rimeY == rimeX {
						continue
					}
					id2, ok := probeMap[rimeY]
					if !ok {
						continue
					}
					var idAY, idBY wld.WordID
					if swapped {
						idBY, idAY = id1, id2
					} else {
						idAY, idBY = id1, id2
					}
					idAX := aOnset.id
					idBX := bOnset.id

					evalEnv := match.NewEnv()
					aC, _ := alphabet.ASCIIToCanon(aOnset.onset)
					bC, _ := alphabet.ASCIIToCanon(bOnset.onset)
					xC, _ := alphabet.ASCIIToCanon(rimeX)
					yC, _ := alphabet.ASCIIToCanon(rimeY)
					evalEnv.Set(sp.VarA, aC)
					evalEnv.Set(sp.VarB, bC)
					evalEnv.Set(sp.VarX, xC)
					evalEnv.Set(sp.VarY, yC)

					if !evalConstraints(rq.Query.Constraints, m, evalEnv) {
						continue
					}
					key := d.DisplayString(idAX) + "\x00" + d.DisplayString(idBY)
					if seen[key] {
						continue
					}
					seen[key] = true

					slots := []MatchedWord{
						makeMatchedWord(db, 0, idAX),
						makeMatchedWord(db, 0, idBY),
						makeMatchedWord(db, 0, idBX),
						makeMatchedWord(db, 0, idAY),
					}
					score := uint32(slots[0].LogFreq) + uint32(slots[1].LogFreq) + uint32(slots[2].LogFreq) + uint32(slots[3].LogFreq)
					if !emit(ResultTuple{
						Slots:      slots,
						Bindings:   evalEnv.ExtractBindings(rq.Extractions),
						JointScore: score,
					}) {
						return nil
					}
				}
			}
		}
	}
	return nil
}

// --- Specialized Pruned Sub-Anagram Exact-Cover Solver ---

func execFodderExactCover(
	ctx context.Context,
	rq *syntax.ResolvedQuery,
	fc *plan.FodderCoverSpec,
	slotDicts [][]DictBinding,
	req Request,
	m *match.Matcher,
	emit func(ResultTuple) bool,
	scanned *uint64,
) error {
	targetCounts := alphabet.LetterCounts(fc.FodderCanon)
	targetMask := alphabet.AlphaMask(fc.FodderCanon)
	totalLen := len(fc.FodderCanon)
	nSlots := len(fc.SlotVars)

	type candWord struct {
		db      DictBinding
		dictIdx int
		id      wld.WordID
		canon   []byte
		counts  [alphabet.NumLetters]uint8
		freq    uint16
	}

	// Step 1: Extract all sub-anagram words per slot by walking FDAWG bounded by targetCounts.
	perSlot := make([][]candWord, nSlots)
	for sIdx := 0; sIdx < nSlots; sIdx++ {
		sInfo := rq.Slots[sIdx]
		catMask := slotEntryFilter(req, sInfo) & alphabet.EntryCategoryMask
		var list []candWord
		for dictIdx, db := range slotDicts[sIdx] {
			d := db.Dict
			fwd := d.ForwardDAFSA()
			if fwd == nil {
				continue
			}
			var rem [alphabet.NumLetters]uint8 = targetCounts
			buf := make([]byte, 0, totalLen)
			var dfs func(state uint32)
			dfs = func(state uint32) {
				if ctx.Err() != nil {
					return
				}
				if len(buf) >= sInfo.Length.Min && len(buf) <= sInfo.Length.Max && fwd.IsFinal(state) {
					start, end := d.LookupRange(buf)
					for id := start; id < end; id++ {
						if scanned != nil {
							*scanned++
						}
						if catMask != 0 && (d.EntryFlags(id)&catMask) == 0 {
							continue
						}
						cSlice := d.CanonBytes(id)
						list = append(list, candWord{
							db:      db,
							dictIdx: dictIdx,
							id:      id,
							canon:   cSlice,
							counts:  alphabet.LetterCounts(cSlice),
							freq:    d.LogFreq(id),
						})
					}
				}
				if len(buf) >= sInfo.Length.Max || len(buf) >= totalLen {
					return
				}
				fwd.ForEachChild(state, func(c byte, next uint32) bool {
					if rem[c] == 0 {
						return true
					}
					rem[c]--
					buf = append(buf, c)
					dfs(next)
					buf = buf[:len(buf)-1]
					rem[c]++
					return ctx.Err() == nil
				})
			}
			dfs(fwd.Root())
		}
		// Order candidates by descending frequency so common multi-word anagrams surface first.
		slices.SortFunc(list, func(a, b candWord) int {
			if a.freq != b.freq {
				if a.freq > b.freq {
					return -1
				}
				return 1
			}
			return bytes.Compare(a.canon, b.canon)
		})
		perSlot[sIdx] = list
	}
	_ = targetMask

	// Step 2: Backtracking exact cover over the small extracted candidate lists.
	remCounts := targetCounts
	chosen := make([]MatchedWord, nSlots)
	env := match.NewEnv()
	stopped := false

	// Build fast exact-lookup map for the final slot (turning the last slot into O(1) AnagCSR lookup!).
	lastSlotIdx := nSlots - 1
	lastSlotDicts := slotDicts[lastSlotIdx]
	lastSlotCatMask := slotEntryFilter(req, rq.Slots[lastSlotIdx]) & alphabet.EntryCategoryMask

	var solve func(slotIdx, remLen int)
	solve = func(slotIdx, remLen int) {
		if stopped || ctx.Err() != nil {
			return
		}
		if slotIdx == lastSlotIdx {
			// Last slot is uniquely determined as exact anagrams of remCounts!
			if remLen < rq.Slots[lastSlotIdx].Length.Min || remLen > rq.Slots[lastSlotIdx].Length.Max {
				return
			}
			var idScratch []wld.WordID
			for dictIdx, db := range lastSlotDicts {
				hits := db.Dict.LookupAnagramCounts(&remCounts, idScratch[:0])
				for _, id := range hits {
					if lastSlotCatMask != 0 && (db.Dict.EntryFlags(id)&lastSlotCatMask) == 0 {
						continue
					}
					canon := db.Dict.CanonBytes(id)
					env.Set(fc.SlotVars[lastSlotIdx], canon)
					if !evalConstraints(rq.Query.Constraints, m, env) {
						continue
					}
					chosen[lastSlotIdx] = makeMatchedWord(db, dictIdx, id)
					var score uint32
					for _, cw := range chosen {
						score += uint32(cw.LogFreq)
					}
					if !emit(ResultTuple{
						Slots:      slices.Clone(chosen),
						Bindings:   env.ExtractBindings(rq.Extractions),
						JointScore: score,
					}) {
						stopped = true
						return
					}
				}
			}
			env.Unset(fc.SlotVars[lastSlotIdx])
			return
		}

		// Compute minimum/maximum length needed by remaining slots after slotIdx.
		minRest, maxRest := 0, 0
		for j := slotIdx + 1; j < nSlots; j++ {
			minRest += rq.Slots[j].Length.Min
			maxRest += rq.Slots[j].Length.Max
		}

		for _, cand := range perSlot[slotIdx] {
			if stopped || ctx.Err() != nil {
				return
			}
			cl := len(cand.canon)
			if remLen-cl < minRest || remLen-cl > maxRest {
				continue
			}
			fits := true
			for c := 0; c < alphabet.NumLetters; c++ {
				if cand.counts[c] > remCounts[c] {
					fits = false
					break
				}
			}
			if !fits {
				continue
			}
			for c := 0; c < alphabet.NumLetters; c++ {
				remCounts[c] -= cand.counts[c]
			}
			env.Set(fc.SlotVars[slotIdx], cand.canon)
			chosen[slotIdx] = makeMatchedWord(cand.db, cand.dictIdx, cand.id)
			solve(slotIdx+1, remLen-cl)
			for c := 0; c < alphabet.NumLetters; c++ {
				remCounts[c] += cand.counts[c]
			}
		}
		env.Unset(fc.SlotVars[slotIdx])
	}

	solve(0, totalLen)
	return nil
}
