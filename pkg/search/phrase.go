package search

import (
	"container/heap"
	"context"
	"fmt"
	"strings"

	"wordlawn/pkg/alphabet"
	"wordlawn/pkg/match"
	"wordlawn/pkg/syntax"
)

const phraseWordRestartPenalty int64 = 12000

type phrasePruning struct {
	minLen      int
	maxLen      int
	allowMask   uint32
	hasMaxCount bool
	maxCounts   [alphabet.NumLetters]uint8
	dropSegs    []dropSegSpec // Non-empty for concatenations of $drop(lit, k)
}

type dropSegSpec struct {
	source []byte
	outLen int
}

func buildPhrasePruning(inner syntax.Expr, lenIV syntax.Interval) phrasePruning {
	pp := phrasePruning{
		minLen:    max(1, lenIV.Min),
		maxLen:    lenIV.Max,
		allowMask: allAlpha26,
	}
	_, allow := extractAlphaBounds(inner, nil)
	if allow != 0 {
		pp.allowMask = allow
	}
	if mc, ok := extractPhraseMaxCounts(inner); ok {
		pp.hasMaxCount = true
		pp.maxCounts = mc
		var mask uint32
		for c, cnt := range mc {
			if cnt > 0 {
				mask |= 1 << uint(c)
			}
		}
		pp.allowMask &= mask
	}
	if segs, ok := extractDropSegments(inner); ok {
		pp.dropSegs = segs
	}
	return pp
}

func extractPhraseMaxCounts(e syntax.Expr) ([alphabet.NumLetters]uint8, bool) {
	var zero [alphabet.NumLetters]uint8
	switch n := e.(type) {
	case *syntax.GroupExpr:
		return extractPhraseMaxCounts(n.Inner)
	case *syntax.PhraseGroupExpr:
		return extractPhraseMaxCounts(n.Inner)
	case *syntax.AndExpr:
		for _, t := range n.Terms {
			if mc, ok := extractPhraseMaxCounts(t); ok {
				return mc, true
			}
		}
	case *syntax.AnagramExpr:
		if len(n.Sub) == 0 && len(n.Add) == 1 {
			var buf [alphabet.MaxWordLength]byte
			if det, ok := match.EvalDeterministic(n.Add[0], nil, buf[:0]); ok {
				return alphabet.LetterCounts(det), true
			}
		}
	case *syntax.ConcatExpr:
		var total [alphabet.NumLetters]uint8
		for _, it := range n.Items {
			sub, ok := extractPhraseMaxCounts(it)
			if !ok {
				return zero, false
			}
			for c := 0; c < alphabet.NumLetters; c++ {
				sum := int(total[c]) + int(sub[c])
				if sum > 255 {
					sum = 255
				}
				total[c] = uint8(sum)
			}
		}
		return total, true
	case *syntax.LiteralExpr:
		if !n.IsPunct {
			zero[n.Canon] = 1
		}
		return zero, true
	case *syntax.TransformExpr:
		if n.Name == "drop" {
			var buf [alphabet.MaxWordLength]byte
			if det, ok := match.EvalDeterministic(n.Args[0].Expr, nil, buf[:0]); ok {
				return alphabet.LetterCounts(det), true
			}
		}
	}
	return zero, false
}

func extractDropSegments(e syntax.Expr) ([]dropSegSpec, bool) {
	concat, ok := e.(*syntax.ConcatExpr)
	if !ok {
		return nil, false
	}
	var segs []dropSegSpec
	for _, it := range concat.Items {
		tr, ok := it.(*syntax.TransformExpr)
		if !ok || tr.Name != "drop" {
			return nil, false
		}
		var buf [alphabet.MaxWordLength]byte
		det, ok := match.EvalDeterministic(tr.Args[0].Expr, nil, buf[:0])
		if !ok {
			return nil, false
		}
		outLen := len(det) - tr.Args[1].IntVal
		if outLen < 0 {
			return nil, false
		}
		cp := append([]byte(nil), det...)
		segs = append(segs, dropSegSpec{source: cp, outLen: outLen})
	}
	return segs, len(segs) > 0
}

func (pp *phrasePruning) prefixValidForDrops(canon []byte) bool {
	if len(pp.dropSegs) == 0 {
		return true
	}
	pos := 0
	for _, seg := range pp.dropSegs {
		rem := len(canon) - pos
		if rem <= 0 {
			return true
		}
		take := min(rem, seg.outLen)
		// Every prefix of length `take` of a dropped subsequence must itself be a subsequence of seg.source.
		sub := canon[pos : pos+take]
		si := 0
		for j := 0; j < len(seg.source) && si < len(sub); j++ {
			if seg.source[j] == sub[si] {
				si++
			}
		}
		if si < len(sub) {
			return false
		}
		// Additionally, the remaining letters in seg.source after the matched prefix must be enough
		// to supply the rest of seg.outLen if this segment isn't complete yet.
		if take < seg.outLen {
			si = 0
			lastIdx := -1
			for j := 0; j < len(seg.source) && si < len(sub); j++ {
				if seg.source[j] == sub[si] {
					si++
					lastIdx = j
				}
			}
			if len(seg.source)-1-lastIdx < seg.outLen-take {
				return false
			}
			return true
		}
		pos += seg.outLen
	}
	return pos == len(canon)
}

type astarState struct {
	priority   int64
	sumScore   int64
	nodeBound  uint16
	dafsaState uint32
	wordStart  int
	wordCount  int
	canon      []byte
	words      []string
	counts     [alphabet.NumLetters]uint8
}

type astarHeap []*astarState

func (h astarHeap) Len() int           { return len(h) }
func (h astarHeap) Less(i, j int) bool { return h[i].priority > h[j].priority }
func (h astarHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *astarHeap) Push(x any)        { *h = append(*h, x.(*astarState)) }
func (h *astarHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	old[n-1] = nil
	*h = old[:n-1]
	return item
}

func unwrapPhraseInner(e syntax.Expr) syntax.Expr {
	if tr, ok := e.(*syntax.TransformExpr); ok && tr.Name == "phrase" && len(tr.Args) == 1 && tr.Args[0].Expr != nil {
		return tr.Args[0].Expr
	}
	return e
}

func (e *Engine) execPhraseSlot(
	ctx context.Context,
	rq *syntax.ResolvedQuery,
	dicts []DictBinding,
	req Request,
	emit func(ResultTuple) bool,
	scanned *uint64,
) (string, error) {
	inner := unwrapPhraseInner(rq.Query.Slots[0].Expr)
	sInfo := rq.Slots[0]
	pp := buildPhrasePruning(inner, sInfo.Length)

	db := dicts[0]
	d := db.Dict
	fwd := d.ForwardDAFSA()
	if fwd == nil {
		return "", fmt.Errorf("search: dictionary %q has no ForwardDAFSA for $phrase splicing", db.Name)
	}

	bounds := make(map[byte]syntax.Interval, len(rq.Vars))
	for k, v := range rq.Vars {
		bounds[k] = v.Length
	}
	m := match.NewMatcher(match.Options{
		ExclusiveDigitVars: req.ExclusiveDigitVars,
		ComputeBalances:    req.ShowBalances,
	}, bounds)

	pq := &astarHeap{}
	heap.Init(pq)
	root := fwd.Root()
	rootBound := fwd.MaxLogFreq(root)
	wordLogProb := func(lf uint16) int64 {
		return int64(lf) - 65536
	}
	heap.Push(pq, &astarState{
		priority:   wordLogProb(rootBound),
		nodeBound:  rootBound,
		dafsaState: root,
	})

	seen := make(map[string]bool)
	env := match.NewEnv()
	expanded := 0

	for pq.Len() > 0 && expanded < req.MaxPhraseNodes {
		if expanded&0x3FF == 0 && ctx.Err() != nil {
			return "", ctx.Err()
		}
		cur := heap.Pop(pq).(*astarState)
		expanded++
		if scanned != nil {
			*scanned++
		}

		// If the current DAFSA state terminates a valid word, evaluate completion and word-restart.
		if len(cur.canon) > cur.wordStart && fwd.IsFinal(cur.dafsaState) {
			curWordCanon := cur.canon[cur.wordStart:]
			wid, ok := d.LookupWord(curWordCanon)
			if ok {
				wordDisp := d.DisplayString(wid)
				nextSum := cur.sumScore + wordLogProb(d.LogFreq(wid))
				if cur.wordCount > 0 {
					nextSum -= phraseWordRestartPenalty
				}
				nextWords := append(append([]string(nil), cur.words...), wordDisp)

				if len(cur.canon) >= pp.minLen && len(cur.canon) <= pp.maxLen {
					phraseStr := strings.Join(nextWords, " ")
					if !seen[phraseStr] {
						env.Reset()
						if m.Match(inner, cur.canon, phraseStr, env) {
							seen[phraseStr] = true
							// Map negative log-prob score monotonically onto positive JointScore for display/sorting.
							displayScore := uint32(max(1, 1_000_000+nextSum))
							bal, balCnt := env.FormatBalance()
							rt := ResultTuple{
								Slots: []MatchedWord{{
									Word:          phraseStr,
									DictName:      db.Name,
									DictIndex:     0,
									WordID:        wid,
									LogFreq:       uint16(min(65535, int(d.LogFreq(wid)))),
									CanonLen:      len(cur.canon),
									HasDefinition: false,
								}},
								Bindings:       env.ExtractBindings(rq.Extractions),
								Balance:        bal,
								BalanceLetters: balCnt,
								JointScore:     displayScore,
							}
							if !emit(rt) {
								return fmt.Sprintf("AStarPhrase(%s, expanded=%d)", db.Name, expanded), nil
							}
						}
					}
				}

				// Enqueue word-boundary restart back to DAFSA root if more letters can fit.
				if len(cur.canon) < pp.maxLen {
					restartScore := nextSum - phraseWordRestartPenalty
					heap.Push(pq, &astarState{
						priority:   restartScore + wordLogProb(rootBound),
						sumScore:   nextSum,
						nodeBound:  rootBound,
						dafsaState: root,
						wordStart:  len(cur.canon),
						wordCount:  cur.wordCount + 1,
						canon:      cur.canon,
						words:      nextWords,
						counts:     cur.counts,
					})
				}
			}
		}

		// Expand letter children within allowMask, maxCounts, and maxLen.
		if len(cur.canon) >= pp.maxLen {
			continue
		}
		fwd.ForEachChild(cur.dafsaState, func(c byte, next uint32) bool {
			if (pp.allowMask & (uint32(1) << c)) == 0 {
				return true
			}
			if pp.hasMaxCount && cur.counts[c]+1 > pp.maxCounts[c] {
				return true
			}
			nextCanon := make([]byte, len(cur.canon)+1)
			copy(nextCanon, cur.canon)
			nextCanon[len(cur.canon)] = c
			if len(pp.dropSegs) > 0 && !pp.prefixValidForDrops(nextCanon) {
				return true
			}
			nextCounts := cur.counts
			nextCounts[c]++
			nb := min(cur.nodeBound, fwd.MaxLogFreq(next))
			pen := int64(0)
			if cur.wordCount > 0 {
				pen = phraseWordRestartPenalty
			}
			heap.Push(pq, &astarState{
				priority:   cur.sumScore - pen + wordLogProb(nb),
				sumScore:   cur.sumScore,
				nodeBound:  nb,
				dafsaState: next,
				wordStart:  cur.wordStart,
				wordCount:  cur.wordCount,
				canon:      nextCanon,
				words:      cur.words,
				counts:     nextCounts,
			})
			return true
		})
	}

	return fmt.Sprintf("AStarPhrase(%s, expanded=%d)", db.Name, expanded), nil
}
