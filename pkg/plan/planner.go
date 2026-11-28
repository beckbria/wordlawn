// Package plan builds cost-based relational join plans over Wordlawn queries and .wld statistics.
package plan

import (
	"fmt"
	"strings"

	"wordlawn/pkg/alphabet"
	"wordlawn/pkg/syntax"
)

// PlanKind identifies the high-level physical execution strategy chosen for a query.
type PlanKind uint8

const (
	PlanGeneralJoin PlanKind = iota
	PlanFodderExactCover
	PlanSpoonerismHashJoin
)

// StepOp identifies the physical operator used to evaluate one slot within PlanGeneralJoin.
type StepOp uint8

const (
	OpDriveScan       StepOp = iota // Scan/walk the driving slot using .wld indexes
	OpExactProbe                    // Synthesize deterministic canonical bytes and LookupRange
	OpAnagramCSR                    // Probe AnagCSR (including 26-letter loop for <1X>)
	OpPrefixAnagProbe               // Drive prefix subtrie (e.g. p<X>) and probe AnagCSR for X
	OpBankCSR                       // Probe BankCSR for $bank(X)
	OpCaesarCSR                     // Probe DiffCSR for $rot(X)
	OpIndexedNested                 // Push down bound vars into ScanSlotCandidates
)

func (op StepOp) String() string {
	switch op {
	case OpDriveScan:
		return "DriveScan"
	case OpExactProbe:
		return "ExactProbe"
	case OpAnagramCSR:
		return "AnagramCSR"
	case OpPrefixAnagProbe:
		return "PrefixAnagProbe"
	case OpBankCSR:
		return "BankCSR"
	case OpCaesarCSR:
		return "CaesarCSR"
	case OpIndexedNested:
		return "IndexedNested"
	default:
		return "Unknown"
	}
}

// Step describes one ordered physical operation in a multi-slot join plan.
type Step struct {
	SlotIdx      int
	Op           StepOp
	EstCost      float64
	PrefixBytes  []byte // Set for OpPrefixAnagProbe (e.g. "p" in p<X>)
	TargetVar    byte   // Set for OpPrefixAnagProbe ('X' in p<X>) or OpAnagramCSR/OpBankCSR/OpCaesarCSR
	ExtraDigit   byte   // Set for OpAnagramCSR when expression is <1X>
	ExtraLit     []byte // Set for OpAnagramCSR when expression is <pX>
	Note         string
}

// SpoonerismSpec describes the detected 4-slot onset/rime swap pattern:
// (A:p1)(X:p2), (B:p1)(Y:p2), BX, AY.
type SpoonerismSpec struct {
	SlotAX, SlotBY, SlotBX, SlotAY int
	VarA, VarX, VarB, VarY         byte
	OnsetExpr                      syntax.Expr
	RimeExpr                       syntax.Expr
}

// FodderCoverSpec describes a multi-word fodder anagram constraint `<V1 V2 ... Vk> = literal`.
type FodderCoverSpec struct {
	FodderCanon []byte
	SlotVars    []byte // Variable bound to each slot (in slot order)
	Constraint  int    // Index in Query.Constraints satisfied by this solver
}

// SlotStats supplies dictionary cardinality estimates for one slot.
type SlotStats struct {
	DictName    string
	TotalWords  uint32
	BucketCount func(length int) uint32
	PrefixCount func(prefix []byte) uint32
	SuffixCount func(revSuffix []byte) uint32
}

// Plan is the compiled physical execution plan for a ResolvedQuery.
type Plan struct {
	Kind        PlanKind
	Steps       []Step
	Spoonerism  *SpoonerismSpec
	FodderCover *FodderCoverSpec
	Summary     string
}

// Explain returns a concise human-readable description of the execution plan.
func (p *Plan) Explain() string {
	if p == nil {
		return ""
	}
	if p.Summary != "" {
		return p.Summary
	}
	var b strings.Builder
	switch p.Kind {
	case PlanFodderExactCover:
		fmt.Fprintf(&b, "FodderExactCover(%q, %d slots)", alphabet.CanonToASCII(p.FodderCover.FodderCanon), len(p.FodderCover.SlotVars))
	case PlanSpoonerismHashJoin:
		fmt.Fprintf(&b, "SpoonerismHashJoin(slots [%d,%d]->[%d,%d])",
			p.Spoonerism.SlotAX+1, p.Spoonerism.SlotBY+1, p.Spoonerism.SlotBX+1, p.Spoonerism.SlotAY+1)
	default:
		b.WriteString("JoinPlan[")
		for i, st := range p.Steps {
			if i > 0 {
				b.WriteString(" -> ")
			}
			fmt.Fprintf(&b, "S%d:%s", st.SlotIdx+1, st.Op)
			if st.Note != "" {
				fmt.Fprintf(&b, "(%s)", st.Note)
			}
		}
		b.WriteByte(']')
	}
	return b.String()
}

// BuildPlan chooses the lowest-cost physical execution plan for rq given per-slot dictionary statistics.
func BuildPlan(rq *syntax.ResolvedQuery, stats []SlotStats) *Plan {
	if fc := detectFodderExactCover(rq); fc != nil {
		p := &Plan{Kind: PlanFodderExactCover, FodderCover: fc}
		p.Summary = p.Explain()
		return p
	}
	if sp := detectSpoonerism(rq); sp != nil {
		p := &Plan{Kind: PlanSpoonerismHashJoin, Spoonerism: sp}
		p.Summary = p.Explain()
		return p
	}

	n := len(rq.Slots)
	scheduled := make([]bool, n)
	boundVars := make(map[byte]bool, len(rq.Vars))
	steps := make([]Step, 0, n)

	// Step 1: Pick the best driving slot (lowest estimated scan cost, preferring slots that bind
	// multiple variables at once—such as $alt(X, Y) or AYB—or narrow via prefix/suffix subtries).
	bestDrive := -1
	bestDriveScore := 1e18
	var bestStep Step

	for i := 0; i < n; i++ {
		st, score := scoreDrivingSlot(rq, i, stats[i])
		if score < bestDriveScore {
			bestDriveScore = score
			bestDrive = i
			bestStep = st
		}
	}

	scheduled[bestDrive] = true
	steps = append(steps, bestStep)
	markSlotVarsBound(rq, bestDrive, boundVars)

	// Step 2: Greedily pick the cheapest remaining slot given currently bound variables.
	for len(steps) < n {
		pick := -1
		pickScore := 1e18
		var pickStep Step
		for i := 0; i < n; i++ {
			if scheduled[i] {
				continue
			}
			st, score := scoreNextSlot(rq, i, stats[i], boundVars)
			if score < pickScore {
				pickScore = score
				pick = i
				pickStep = st
			}
		}
		scheduled[pick] = true
		steps = append(steps, pickStep)
		markSlotVarsBound(rq, pick, boundVars)
	}

	p := &Plan{Kind: PlanGeneralJoin, Steps: steps}
	p.Summary = p.Explain()
	return p
}

func estimateBucketCard(iv syntax.Interval, st SlotStats) float64 {
	if st.BucketCount == nil {
		return float64(max(1, int(st.TotalWords)))
	}
	var total uint64
	for L := max(1, iv.Min); L <= iv.Max; L++ {
		total += uint64(st.BucketCount(L))
	}
	if total == 0 {
		return 1
	}
	return float64(total)
}

func scoreDrivingSlot(rq *syntax.ResolvedQuery, idx int, st SlotStats) (Step, float64) {
	slot := rq.Query.Slots[idx]
	sInfo := rq.Slots[idx]
	baseCard := estimateBucketCard(sInfo.Length, st)

	// Check for `p<X>` (constant prefix followed by anagram of a single span variable X)
	// paired with another slot referencing X.
	if pref, targetVar, ok := matchPrefixAnagramSlot(slot.Expr); ok && len(pref) > 0 {
		subCard := baseCard
		if st.PrefixCount != nil {
			subCard = float64(st.PrefixCount(pref))
		}
		// Driving from the prefix subtrie (e.g. "p") and probing AnagCSR for X is O(|subtrie("p")|).
		return Step{
			SlotIdx:     idx,
			Op:          OpPrefixAnagProbe,
			EstCost:     subCard,
			PrefixBytes: pref,
			TargetVar:   targetVar,
			Note:        fmt.Sprintf("prefix=%q->%c", alphabet.CanonToASCII(pref), targetVar),
		}, subCard * 0.5
	}

	// Check for constant prefix or suffix subtrie narrowing (e.g. `upX` vs `X`).
	bestCard := baseCard
	note := ""
	if pref := leadingLiteralPrefix(slot.Expr); len(pref) > 0 && st.PrefixCount != nil {
		if pc := float64(st.PrefixCount(pref)); pc < bestCard {
			bestCard = pc
			note = fmt.Sprintf("prefix=%q", alphabet.CanonToASCII(pref))
		}
	}
	if revSuf := trailingLiteralSuffixRev(slot.Expr); len(revSuf) > 0 && st.SuffixCount != nil {
		if sc := float64(st.SuffixCount(revSuf)); sc < bestCard {
			bestCard = sc
			note = "suffix"
		}
	}

	// Strongly prefer driving from a slot that binds ALL variables of other slots in one scan:
	// e.g. `$alt(X, Y)` binds both X and Y deterministically (O(N) vs O(N^2)),
	// and `AYB` covers both `AB` and `Y` in O(N * L^2) vs O(N^2)!
	score := bestCard
	if tr, ok := unwrapExpr(slot.Expr).(*syntax.TransformExpr); ok && tr.Name == "alt" {
		score = bestCard * 0.1
		note = "decompose $alt"
	} else if coversAllQueryVars(rq, idx) && len(sInfo.Vars) >= 2 {
		// Driving a composite slot (like `AYB` or `XY` or `1X2`) avoids Cartesian joins across its pieces.
		if isPureConcatOfVarsAndLits(slot.Expr) {
			score = bestCard * 0.25
			if note == "" {
				note = "decompose"
			}
		}
	} else if len(sInfo.Vars) >= 2 && isPureConcatOfVarsAndLits(slot.Expr) {
		// Prefer a 2-var concat slot like `AX` (in `AX, Y, A, XY`) over standalone `Y` or `A` when same dict size.
		score = bestCard * 0.6
	}

	// Prefer driving a smaller dictionary strongly (e.g. states::X = 50 vs core::<1X> = 67000).
	return Step{
		SlotIdx: idx,
		Op:      OpDriveScan,
		EstCost: bestCard,
		Note:    note,
	}, score
}

func scoreNextSlot(rq *syntax.ResolvedQuery, idx int, st SlotStats, boundVars map[byte]bool) (Step, float64) {
	slot := rq.Query.Slots[idx]
	sInfo := rq.Slots[idx]

	// 1. Deterministic synthesis probe (all variables in slot.Expr are already bound!).
	if isDeterministicUnder(slot.Expr, boundVars) {
		return Step{
			SlotIdx: idx,
			Op:      OpExactProbe,
			EstCost: 1,
			Note:    "O(L) lookup",
		}, 1
	}

	// 2. CSR probes when referenced variables are already bound: <pX>, <1X>, <X>, $bank(X), $rot(X).
	if v, extraLit, extraDigit, ok := matchCSRAnagramSlot(slot.Expr, boundVars); ok {
		cost := 2.0
		note := fmt.Sprintf("<%c>", v)
		if len(extraLit) > 0 {
			note = fmt.Sprintf("<%s%c>", alphabet.CanonToASCII(extraLit), v)
		} else if extraDigit != 0 {
			cost = 26.0
			note = fmt.Sprintf("<%c%c>", extraDigit, v)
		}
		return Step{
			SlotIdx:    idx,
			Op:         OpAnagramCSR,
			EstCost:    cost,
			TargetVar:  v,
			ExtraLit:   extraLit,
			ExtraDigit: extraDigit,
			Note:       note,
		}, cost
	}

	if v, ok := matchTransformVarSlot(slot.Expr, "bank", boundVars); ok {
		return Step{SlotIdx: idx, Op: OpBankCSR, EstCost: 3, TargetVar: v, Note: fmt.Sprintf("$bank(%c)", v)}, 3
	}
	if v, ok := matchTransformVarSlot(slot.Expr, "rot", boundVars); ok {
		return Step{SlotIdx: idx, Op: OpCaesarCSR, EstCost: 3, TargetVar: v, Note: fmt.Sprintf("$rot(%c)", v)}, 3
	}

	// 3. Indexed nested scan (prefer slots sharing at least one bound variable over Cartesian products!).
	shared := 0
	for _, v := range sInfo.Vars {
		if boundVars[v] {
			shared++
		}
	}
	card := estimateBucketCard(sInfo.Length, st)
	if shared > 0 {
		return Step{
			SlotIdx: idx,
			Op:      OpIndexedNested,
			EstCost: card / float64(shared*10),
			Note:    fmt.Sprintf("shared=%d", shared),
		}, card / float64(shared*10)
	}
	return Step{
		SlotIdx: idx,
		Op:      OpIndexedNested,
		EstCost: card * 100,
		Note:    "cartesian",
	}, card * 100
}

func markSlotVarsBound(rq *syntax.ResolvedQuery, idx int, bound map[byte]bool) {
	if bv := rq.Slots[idx].BindVar; bv != 0 {
		bound[bv] = true
	}
	for _, v := range rq.Slots[idx].Vars {
		bound[v] = true
	}
}

func coversAllQueryVars(rq *syntax.ResolvedQuery, idx int) bool {
	has := make(map[byte]bool, len(rq.Slots[idx].Vars)+1)
	if bv := rq.Slots[idx].BindVar; bv != 0 {
		has[bv] = true
	}
	for _, v := range rq.Slots[idx].Vars {
		has[v] = true
	}
	for _, v := range rq.VarOrder {
		if !has[v] {
			return false
		}
	}
	return true
}

func unwrapExpr(e syntax.Expr) syntax.Expr {
	for {
		switch n := e.(type) {
		case *syntax.GroupExpr:
			e = n.Inner
		case *syntax.PhraseGroupExpr:
			e = n.Inner
		default:
			return e
		}
	}
}

func isDeterministicUnder(e syntax.Expr, bound map[byte]bool) bool {
	switch n := e.(type) {
	case *syntax.LiteralExpr:
		return true
	case *syntax.VarRefExpr:
		return bound[n.Name]
	case *syntax.GroupExpr:
		return isDeterministicUnder(n.Inner, bound)
	case *syntax.PhraseGroupExpr:
		return isDeterministicUnder(n.Inner, bound)
	case *syntax.ConcatExpr:
		for _, it := range n.Items {
			if !isDeterministicUnder(it, bound) {
				return false
			}
		}
		return true
	case *syntax.ReverseExpr:
		return isDeterministicUnder(n.Inner, bound)
	case *syntax.TransformExpr:
		switch n.Name {
		case "rev", "odd", "even":
			return isDeterministicUnder(n.Args[0].Expr, bound)
		case "rot":
			return len(n.Args) == 2 && n.Args[1].IsInt && isDeterministicUnder(n.Args[0].Expr, bound)
		case "alt":
			return isDeterministicUnder(n.Args[0].Expr, bound) && isDeterministicUnder(n.Args[1].Expr, bound)
		}
	}
	return false
}

func isPureConcatOfVarsAndLits(e syntax.Expr) bool {
	e = unwrapExpr(e)
	c, ok := e.(*syntax.ConcatExpr)
	if !ok {
		return false
	}
	for _, it := range c.Items {
		switch unwrapExpr(it).(type) {
		case *syntax.LiteralExpr, *syntax.VarRefExpr:
		default:
			return false
		}
	}
	return true
}

func leadingLiteralPrefix(e syntax.Expr) []byte {
	e = unwrapExpr(e)
	switch n := e.(type) {
	case *syntax.LiteralExpr:
		if !n.IsPunct {
			return []byte{n.Canon}
		}
	case *syntax.ConcatExpr:
		var out []byte
		for _, it := range n.Items {
			if lit, ok := unwrapExpr(it).(*syntax.LiteralExpr); ok && !lit.IsPunct {
				out = append(out, lit.Canon)
			} else {
				break
			}
		}
		return out
	case *syntax.AndExpr:
		var best []byte
		for _, t := range n.Terms {
			if p := leadingLiteralPrefix(t); len(p) > len(best) {
				best = p
			}
		}
		return best
	}
	return nil
}

func trailingLiteralSuffixRev(e syntax.Expr) []byte {
	e = unwrapExpr(e)
	switch n := e.(type) {
	case *syntax.LiteralExpr:
		if !n.IsPunct {
			return []byte{n.Canon}
		}
	case *syntax.ConcatExpr:
		var out []byte
		for i := len(n.Items) - 1; i >= 0; i-- {
			if lit, ok := unwrapExpr(n.Items[i]).(*syntax.LiteralExpr); ok && !lit.IsPunct {
				out = append(out, lit.Canon)
			} else {
				break
			}
		}
		return out
	case *syntax.AndExpr:
		var best []byte
		for _, t := range n.Terms {
			if s := trailingLiteralSuffixRev(t); len(s) > len(best) {
				best = s
			}
		}
		return best
	}
	return nil
}

// matchPrefixAnagramSlot matches `p<X>` or `p<X> & !pX` (literal prefix + exact anagram of one span var).
func matchPrefixAnagramSlot(e syntax.Expr) ([]byte, byte, bool) {
	e = unwrapExpr(e)
	if and, ok := e.(*syntax.AndExpr); ok {
		for _, t := range and.Terms {
			if pref, v, ok2 := matchPrefixAnagramSlot(t); ok2 {
				return pref, v, true
			}
		}
		return nil, 0, false
	}
	c, ok := e.(*syntax.ConcatExpr)
	if !ok || len(c.Items) < 2 {
		return nil, 0, false
	}
	var pref []byte
	for i := 0; i < len(c.Items)-1; i++ {
		lit, ok := unwrapExpr(c.Items[i]).(*syntax.LiteralExpr)
		if !ok || lit.IsPunct {
			return nil, 0, false
		}
		pref = append(pref, lit.Canon)
	}
	anag, ok := unwrapExpr(c.Items[len(c.Items)-1]).(*syntax.AnagramExpr)
	if !ok || len(anag.Sub) != 0 || len(anag.Add) != 1 {
		return nil, 0, false
	}
	vr, ok := unwrapExpr(anag.Add[0]).(*syntax.VarRefExpr)
	if !ok || vr.IsDigit {
		return nil, 0, false
	}
	return pref, vr.Name, true
}

// matchCSRAnagramSlot detects `<X>`, `<pX>`, or `<1X>` where X is bound and optional digit 1 is unbound.
func matchCSRAnagramSlot(e syntax.Expr, bound map[byte]bool) (targetVar byte, extraLit []byte, extraDigit byte, ok bool) {
	e = unwrapExpr(e)
	if and, isAnd := e.(*syntax.AndExpr); isAnd {
		for _, t := range and.Terms {
			if tv, el, ed, hit := matchCSRAnagramSlot(t, bound); hit {
				return tv, el, ed, true
			}
		}
		return 0, nil, 0, false
	}
	anag, isAnag := e.(*syntax.AnagramExpr)
	if !isAnag || len(anag.Sub) != 0 || len(anag.Add) != 1 {
		return 0, nil, 0, false
	}
	var items []syntax.Expr
	if concat, isCat := unwrapExpr(anag.Add[0]).(*syntax.ConcatExpr); isCat {
		items = concat.Items
	} else {
		items = []syntax.Expr{anag.Add[0]}
	}
	var boundVar byte
	var lits []byte
	var digit byte
	for _, it := range items {
		switch n := unwrapExpr(it).(type) {
		case *syntax.LiteralExpr:
			if !n.IsPunct {
				lits = append(lits, n.Canon)
			}
		case *syntax.VarRefExpr:
			if bound[n.Name] {
				if boundVar != 0 {
					return 0, nil, 0, false
				}
				boundVar = n.Name
			} else if n.IsDigit && digit == 0 {
				digit = n.Name
			} else {
				return 0, nil, 0, false
			}
		default:
			return 0, nil, 0, false
		}
	}
	if boundVar == 0 {
		return 0, nil, 0, false
	}
	return boundVar, lits, digit, true
}

func matchTransformVarSlot(e syntax.Expr, fnName string, bound map[byte]bool) (byte, bool) {
	e = unwrapExpr(e)
	if and, ok := e.(*syntax.AndExpr); ok {
		for _, t := range and.Terms {
			if v, hit := matchTransformVarSlot(t, fnName, bound); hit {
				return v, true
			}
		}
		return 0, false
	}
	tr, ok := e.(*syntax.TransformExpr)
	if !ok || tr.Name != fnName || len(tr.Args) == 0 || tr.Args[0].Expr == nil {
		return 0, false
	}
	vr, ok := unwrapExpr(tr.Args[0].Expr).(*syntax.VarRefExpr)
	if !ok || !bound[vr.Name] {
		return 0, false
	}
	return vr.Name, true
}

// detectFodderExactCover detects `X, Y, Z; <XYZ> = literal` where each slot is a standalone variable.
func detectFodderExactCover(rq *syntax.ResolvedQuery) *FodderCoverSpec {
	if len(rq.Slots) < 2 || len(rq.Query.Constraints) == 0 {
		return nil
	}
	slotVars := make([]byte, len(rq.Slots))
	varToSlot := make(map[byte]int, len(rq.Slots))
	for i, s := range rq.Query.Slots {
		var v byte
		if s.BindVar != 0 {
			v = s.BindVar
		} else if vr, ok := unwrapExpr(s.Expr).(*syntax.VarRefExpr); ok && !vr.IsDigit {
			v = vr.Name
		} else {
			return nil
		}
		slotVars[i] = v
		varToSlot[v] = i
	}

	for ci, c := range rq.Query.Constraints {
		cmp, ok := c.(*syntax.CompareConstraint)
		if !ok || (cmp.Op != syntax.CmpEq && cmp.Op != syntax.CmpMatch) {
			continue
		}
		lt, lok := cmp.Left.(*syntax.PatternTerm)
		rt, rok := cmp.Right.(*syntax.PatternTerm)
		if !lok || !rok {
			continue
		}
		if fodder, vars, hit := matchAnagEqLit(lt.Expr, rt.Expr); hit {
			if coversExactSlots(vars, varToSlot, len(slotVars)) {
				return &FodderCoverSpec{FodderCanon: fodder, SlotVars: slotVars, Constraint: ci}
			}
		}
		if fodder, vars, hit := matchAnagEqLit(rt.Expr, lt.Expr); hit {
			if coversExactSlots(vars, varToSlot, len(slotVars)) {
				return &FodderCoverSpec{FodderCanon: fodder, SlotVars: slotVars, Constraint: ci}
			}
		}
	}
	return nil
}

func matchAnagEqLit(anagSide, litSide syntax.Expr) ([]byte, []byte, bool) {
	anag, ok := unwrapExpr(anagSide).(*syntax.AnagramExpr)
	if !ok || len(anag.Sub) != 0 || len(anag.Add) != 1 {
		return nil, nil, false
	}
	var vars []byte
	var items []syntax.Expr
	if c, isCat := unwrapExpr(anag.Add[0]).(*syntax.ConcatExpr); isCat {
		items = c.Items
	} else {
		items = []syntax.Expr{anag.Add[0]}
	}
	for _, it := range items {
		vr, ok := unwrapExpr(it).(*syntax.VarRefExpr)
		if !ok || vr.IsDigit {
			return nil, nil, false
		}
		vars = append(vars, vr.Name)
	}
	var fodder []byte
	if c, isCat := unwrapExpr(litSide).(*syntax.ConcatExpr); isCat {
		for _, it := range c.Items {
			lit, ok := unwrapExpr(it).(*syntax.LiteralExpr)
			if !ok || lit.IsPunct {
				return nil, nil, false
			}
			fodder = append(fodder, lit.Canon)
		}
	} else if lit, ok := unwrapExpr(litSide).(*syntax.LiteralExpr); ok && !lit.IsPunct {
		fodder = []byte{lit.Canon}
	} else {
		return nil, nil, false
	}
	if len(fodder) == 0 || len(vars) < 2 {
		return nil, nil, false
	}
	return fodder, vars, true
}

func coversExactSlots(vars []byte, varToSlot map[byte]int, numSlots int) bool {
	if len(vars) != numSlots {
		return false
	}
	seen := make(map[byte]bool, numSlots)
	for _, v := range vars {
		if _, ok := varToSlot[v]; !ok || seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}

// detectSpoonerism detects the 4-slot onset/rime swap pattern: (A:p1)(X:p2), (B:p1)(Y:p2), BX, AY.
func detectSpoonerism(rq *syntax.ResolvedQuery) *SpoonerismSpec {
	if len(rq.Slots) != 4 {
		return nil
	}
	// Require all 4 slots to target the same dictionary alias.
	alias := rq.Slots[0].DictAlias
	for i := 1; i < 4; i++ {
		if rq.Slots[i].DictAlias != alias {
			return nil
		}
	}
	c0, ok0 := unwrapExpr(rq.Query.Slots[0].Expr).(*syntax.ConcatExpr)
	c1, ok1 := unwrapExpr(rq.Query.Slots[1].Expr).(*syntax.ConcatExpr)
	c2, ok2 := unwrapExpr(rq.Query.Slots[2].Expr).(*syntax.ConcatExpr)
	c3, ok3 := unwrapExpr(rq.Query.Slots[3].Expr).(*syntax.ConcatExpr)
	if !ok0 || !ok1 || !ok2 || !ok3 || len(c0.Items) != 2 || len(c1.Items) != 2 || len(c2.Items) != 2 || len(c3.Items) != 2 {
		return nil
	}
	capA, okA := c0.Items[0].(*syntax.CaptureExpr)
	capX, okX := c0.Items[1].(*syntax.CaptureExpr)
	capB, okB := c1.Items[0].(*syntax.CaptureExpr)
	capY, okY := c1.Items[1].(*syntax.CaptureExpr)
	if !okA || !okX || !okB || !okY {
		return nil
	}
	v2a, ok2a := c2.Items[0].(*syntax.VarRefExpr)
	v2b, ok2b := c2.Items[1].(*syntax.VarRefExpr)
	v3a, ok3a := c3.Items[0].(*syntax.VarRefExpr)
	v3b, ok3b := c3.Items[1].(*syntax.VarRefExpr)
	if !ok2a || !ok2b || !ok3a || !ok3b {
		return nil
	}
	if v2a.Name != capB.Name || v2b.Name != capX.Name || v3a.Name != capA.Name || v3b.Name != capY.Name {
		return nil
	}
	return &SpoonerismSpec{
		SlotAX: 0, SlotBY: 1, SlotBX: 2, SlotAY: 3,
		VarA: capA.Name, VarX: capX.Name, VarB: capB.Name, VarY: capY.Name,
		OnsetExpr: capA.Inner,
		RimeExpr:  capX.Inner,
	}
}
