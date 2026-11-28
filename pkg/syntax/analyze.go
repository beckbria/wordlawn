package syntax

import (
	"fmt"
	"slices"

	"wordlawn/pkg/alphabet"
)

// Interval represents an inclusive canonical letter length interval [Min, Max].
type Interval struct {
	Min int
	Max int
}

// IsEmpty reports whether the interval has no valid integer lengths.
func (iv Interval) IsEmpty() bool { return iv.Min > iv.Max }

func intersectInterval(a, b Interval) Interval {
	lo := a.Min
	if b.Min > lo {
		lo = b.Min
	}
	hi := a.Max
	if b.Max < hi {
		hi = b.Max
	}
	return Interval{Min: lo, Max: hi}
}

func unionInterval(a, b Interval) Interval {
	lo := a.Min
	if b.Min < lo {
		lo = b.Min
	}
	hi := a.Max
	if b.Max > hi {
		hi = b.Max
	}
	return Interval{Min: lo, Max: hi}
}

func addInterval(a, b Interval, capMax int) Interval {
	lo := a.Min + b.Min
	hi := a.Max + b.Max
	if hi > capMax {
		hi = capMax
	}
	return Interval{Min: lo, Max: hi}
}

// VarInfo describes a unified variable ('0'..'9' or 'A'..'Z') across a resolved query.
type VarInfo struct {
	Name           byte
	IsDigit        bool
	Length         Interval
	SlotMask       uint64
	StandaloneSlot bool // True when this variable IS an entire top-level slot (bare X or X: expr)
	IsExtraction   bool // True when bound inside a slot and not already shown as a standalone slot
	AllowEmpty     bool // True when an inline capture (X: .*) permits zero-length bindings
}

// SlotInfo stores static analysis metadata for one word slot.
type SlotInfo struct {
	Index              int
	DictAlias          string
	BindVar            byte
	Length             Interval
	HasExplicitSpace   bool
	HasPhraseTransform bool
	Vars               []byte
}

// AnalyzeOptions configures length limits for static analysis.
type AnalyzeOptions struct {
	MinLength int // Default 1
	MaxLength int // Default alphabet.MaxWordLength (64)
}

// ResolvedQuery pairs a parsed Query AST with validated variable and length metadata.
type ResolvedQuery struct {
	Query       *Query
	Vars        map[byte]*VarInfo
	VarOrder    []byte // Deterministic sorted order of all referenced variables
	Extractions []byte // Variables to emit as [var=val] metadata
	Slots       []SlotInfo
	MaxLength   int
}

// ParseAndAnalyze parses raw and runs full static validation and length-interval propagation.
func ParseAndAnalyze(raw string, pOpts ParseOptions, aOpts AnalyzeOptions) (*ResolvedQuery, error) {
	q, err := Parse(raw, pOpts)
	if err != nil {
		return nil, err
	}
	return Analyze(q, aOpts)
}

// Analyze validates transforms, variable bindings, and length intervals for q.
func Analyze(q *Query, opts AnalyzeOptions) (*ResolvedQuery, error) {
	if q == nil || len(q.Slots) == 0 {
		return nil, &SyntaxError{Message: "query has no slots"}
	}
	minL := opts.MinLength
	if minL <= 0 {
		minL = 1
	}
	maxL := opts.MaxLength
	if maxL <= 0 || maxL > alphabet.MaxWordLength {
		maxL = alphabet.MaxWordLength
	}
	if minL > maxL {
		return nil, &SyntaxError{Message: fmt.Sprintf("invalid length bounds [%d, %d]", minL, maxL)}
	}

	rq := &ResolvedQuery{
		Query:     q,
		Vars:      make(map[byte]*VarInfo),
		Slots:     make([]SlotInfo, len(q.Slots)),
		MaxLength: maxL,
	}

	ensureVar := func(name byte, slotIdx int) *VarInfo {
		v, ok := rq.Vars[name]
		if !ok {
			isDigit := name >= '0' && name <= '9'
			iv := Interval{Min: 1, Max: maxL}
			if isDigit {
				iv = Interval{Min: 1, Max: 1}
			}
			v = &VarInfo{
				Name:    name,
				IsDigit: isDigit,
				Length:  iv,
			}
			rq.Vars[name] = v
		}
		if slotIdx >= 0 && slotIdx < 64 {
			v.SlotMask |= 1 << uint(slotIdx)
		}
		return v
	}

	// Pass 1: Validate AST nodes, collect variable references, and identify captures/standalone slots.
	for i, slot := range q.Slots {
		si := SlotInfo{
			Index:            i,
			DictAlias:        slot.DictAlias,
			BindVar:          slot.BindVar,
			Length:           Interval{Min: minL, Max: maxL},
			HasExplicitSpace: slot.HasExplicitSpace,
		}
		slotVars := make(map[byte]bool)
		if slot.BindVar != 0 {
			v := ensureVar(slot.BindVar, i)
			v.StandaloneSlot = true
			slotVars[slot.BindVar] = true
		}
		if vr, ok := slot.Expr.(*VarRefExpr); ok && !vr.IsDigit {
			v := ensureVar(vr.Name, i)
			v.StandaloneSlot = true
		}
		if err := walkAndValidateExpr(slot.Expr, i, maxL, ensureVar, slotVars, &si.HasPhraseTransform); err != nil {
			return nil, err
		}
		for name := range slotVars {
			si.Vars = append(si.Vars, name)
		}
		slices.Sort(si.Vars)
		rq.Slots[i] = si
	}

	for _, c := range q.Constraints {
		if err := validateConstraint(c, rq.Vars); err != nil {
			return nil, err
		}
	}

	// Pass 2: Fixed-point length interval propagation across slots, captures, and constraints.
	for iter := 0; iter < 16; iter++ {
		changed := false
		for i, slot := range q.Slots {
			iv := evalExprInterval(slot.Expr, rq.Vars, maxL)
			newSlot := intersectInterval(rq.Slots[i].Length, iv)
			if newSlot.IsEmpty() {
				return nil, &SyntaxError{
					Span:    slot.Span,
					Message: fmt.Sprintf("slot %d has incompatible length constraints", i+1),
				}
			}
			if newSlot != rq.Slots[i].Length {
				rq.Slots[i].Length = newSlot
				changed = true
			}
			if slot.BindVar != 0 {
				v := rq.Vars[slot.BindVar]
				nv := intersectInterval(v.Length, newSlot)
				if nv.IsEmpty() {
					return nil, &SyntaxError{
						Span:    slot.Span,
						Message: fmt.Sprintf("variable %c has unsatisfiable length bounds", slot.BindVar),
					}
				}
				if nv != v.Length {
					v.Length = nv
					changed = true
				}
			}
			if ch, err := tightenExpr(slot.Expr, newSlot, rq.Vars, maxL); err != nil {
				return nil, err
			} else if ch {
				changed = true
			}
		}

		for _, c := range q.Constraints {
			if ch, err := propagateConstraintLengths(c, rq.Vars, maxL); err != nil {
				return nil, err
			} else if ch {
				changed = true
			}
		}

		if !changed {
			break
		}
	}

	for name, v := range rq.Vars {
		if v.Length.IsEmpty() {
			return nil, &SyntaxError{
				Message: fmt.Sprintf("variable %c has unsatisfiable length bounds", name),
			}
		}
		rq.VarOrder = append(rq.VarOrder, name)
		if !v.StandaloneSlot && v.SlotMask != 0 {
			v.IsExtraction = true
			rq.Extractions = append(rq.Extractions, name)
		}
	}
	slices.Sort(rq.VarOrder)
	slices.Sort(rq.Extractions)

	return rq, nil
}

func walkAndValidateExpr(
	e Expr,
	slotIdx int,
	maxL int,
	ensureVar func(byte, int) *VarInfo,
	slotVars map[byte]bool,
	hasPhrase *bool,
) error {
	switch n := e.(type) {
	case *OrExpr:
		for _, t := range n.Terms {
			if err := walkAndValidateExpr(t, slotIdx, maxL, ensureVar, slotVars, hasPhrase); err != nil {
				return err
			}
		}
	case *AndExpr:
		for _, t := range n.Terms {
			if err := walkAndValidateExpr(t, slotIdx, maxL, ensureVar, slotVars, hasPhrase); err != nil {
				return err
			}
		}
	case *NotExpr:
		return walkAndValidateExpr(n.Inner, slotIdx, maxL, ensureVar, slotVars, hasPhrase)
	case *ConcatExpr:
		for _, it := range n.Items {
			if err := walkAndValidateExpr(it, slotIdx, maxL, ensureVar, slotVars, hasPhrase); err != nil {
				return err
			}
		}
	case *RepeatExpr:
		if err := walkAndValidateExpr(n.Inner, slotIdx, maxL, ensureVar, slotVars, hasPhrase); err != nil {
			return err
		}
		// Quantifying a span variable directly (e.g. X{4}, X{3,6}) constrains its canonical length.
		if vr, ok := n.Inner.(*VarRefExpr); ok && !vr.IsDigit {
			v := ensureVar(vr.Name, slotIdx)
			if n.Min == 0 {
				v.AllowEmpty = true
				v.Length.Min = 0
			}
		}
	case *ReverseExpr:
		return walkAndValidateExpr(n.Inner, slotIdx, maxL, ensureVar, slotVars, hasPhrase)
	case *GroupExpr:
		return walkAndValidateExpr(n.Inner, slotIdx, maxL, ensureVar, slotVars, hasPhrase)
	case *PhraseGroupExpr:
		return walkAndValidateExpr(n.Inner, slotIdx, maxL, ensureVar, slotVars, hasPhrase)
	case *VarRefExpr:
		ensureVar(n.Name, slotIdx)
		slotVars[n.Name] = true
	case *CaptureExpr:
		v := ensureVar(n.Name, slotIdx)
		slotVars[n.Name] = true
		if err := walkAndValidateExpr(n.Inner, slotIdx, maxL, ensureVar, slotVars, hasPhrase); err != nil {
			return err
		}
		// If the capture body allows empty (e.g. (X:.*)), relax X's minimum length to 0.
		if exprAllowsEmpty(n.Inner) {
			v.AllowEmpty = true
			v.Length.Min = 0
		}
	case *AnagramExpr:
		for _, a := range n.Add {
			if err := walkAndValidateExpr(a, slotIdx, maxL, ensureVar, slotVars, hasPhrase); err != nil {
				return err
			}
		}
		for _, s := range n.Sub {
			if err := walkAndValidateExpr(s, slotIdx, maxL, ensureVar, slotVars, hasPhrase); err != nil {
				return err
			}
		}
	case *TransformExpr:
		if err := validateTransform(n); err != nil {
			return err
		}
		if n.Name == "phrase" {
			*hasPhrase = true
		}
		for _, arg := range n.Args {
			if arg.Expr != nil {
				if err := walkAndValidateExpr(arg.Expr, slotIdx, maxL, ensureVar, slotVars, hasPhrase); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func exprAllowsEmpty(e Expr) bool {
	switch n := e.(type) {
	case *RepeatExpr:
		return n.Min == 0 || exprAllowsEmpty(n.Inner)
	case *ConcatExpr:
		for _, it := range n.Items {
			if !exprAllowsEmpty(it) {
				return false
			}
		}
		return true
	case *OrExpr:
		for _, t := range n.Terms {
			if exprAllowsEmpty(t) {
				return true
			}
		}
	case *GroupExpr:
		return exprAllowsEmpty(n.Inner)
	}
	return false
}

func validateTransform(t *TransformExpr) error {
	reqExpr := func(idx int) error {
		if idx >= len(t.Args) || t.Args[idx].Expr == nil {
			return &SyntaxError{Span: t.Span, Message: fmt.Sprintf("$%s expects a pattern expression for argument %d", t.Name, idx+1)}
		}
		return nil
	}
	switch t.Name {
	case "rev", "bank", "subbank", "iso", "odd", "even", "subseq", "superseq", "phrase":
		if len(t.Args) != 1 {
			return &SyntaxError{Span: t.Span, Message: fmt.Sprintf("$%s expects exactly 1 argument, got %d", t.Name, len(t.Args))}
		}
		return reqExpr(0)
	case "alt":
		if len(t.Args) != 2 {
			return &SyntaxError{Span: t.Span, Message: fmt.Sprintf("$alt expects 2 arguments, got %d", len(t.Args))}
		}
		if err := reqExpr(0); err != nil {
			return err
		}
		return reqExpr(1)
	case "rot":
		if len(t.Args) < 1 || len(t.Args) > 2 {
			return &SyntaxError{Span: t.Span, Message: fmt.Sprintf("$rot expects 1 or 2 arguments, got %d", len(t.Args))}
		}
		if err := reqExpr(0); err != nil {
			return err
		}
		if len(t.Args) == 2 {
			a := t.Args[1]
			if a.IsInt {
				if a.IntVal < 0 || a.IntVal > 25 {
					return &SyntaxError{Span: a.Span, Message: fmt.Sprintf("$rot shift %d out of range [0, 25]", a.IntVal)}
				}
			} else if a.IsRange {
				if a.RangeMin < 0 || a.RangeMax > 25 || a.RangeMin > a.RangeMax {
					return &SyntaxError{Span: a.Span, Message: fmt.Sprintf("$rot shift range %d..%d invalid", a.RangeMin, a.RangeMax)}
				}
			} else {
				return &SyntaxError{Span: a.Span, Message: "$rot second argument must be an integer (0..25) or range (e.g. 1..25)"}
			}
		}
		return nil
	case "drop":
		if len(t.Args) != 2 {
			return &SyntaxError{Span: t.Span, Message: fmt.Sprintf("$drop expects 2 arguments (expr, count), got %d", len(t.Args))}
		}
		if err := reqExpr(0); err != nil {
			return err
		}
		if !t.Args[1].IsInt || t.Args[1].IntVal < 0 {
			return &SyntaxError{Span: t.Args[1].Span, Message: "$drop second argument must be a non-negative integer"}
		}
		return nil
	default:
		return &SyntaxError{
			Span:    t.Span,
			Message: fmt.Sprintf("unknown transform $%s", t.Name),
			Hint:    "supported transforms: $rev, $bank, $subbank, $rot, $iso, $alt, $odd, $even, $subseq, $superseq, $drop, $phrase",
		}
	}
}

func validateConstraint(c Constraint, vars map[byte]*VarInfo) error {
	switch n := c.(type) {
	case *NotConstraint:
		return validateConstraint(n.Inner, vars)
	case *DistinctConstraint:
		if len(n.Vars) < 2 {
			return &SyntaxError{Span: n.Span, Message: "distinct(...) requires at least 2 variables"}
		}
		for _, v := range n.Vars {
			if _, ok := vars[v]; !ok {
				return &SyntaxError{Span: n.Span, Message: fmt.Sprintf("unbound variable %c in distinct(...)", v)}
			}
		}
	case *CompareConstraint:
		if err := validateConstraintTerm(n.Left, vars); err != nil {
			return err
		}
		return validateConstraintTerm(n.Right, vars)
	}
	return nil
}

func validateConstraintTerm(t ConstraintTerm, vars map[byte]*VarInfo) error {
	switch n := t.(type) {
	case *LenTerm:
		if n.Var != 0 {
			if _, ok := vars[n.Var]; !ok {
				return &SyntaxError{Span: n.Span, Message: fmt.Sprintf("unbound variable %c in len(%c)", n.Var, n.Var)}
			}
		}
	case *PatternTerm:
		return checkConstraintExprVars(n.Expr, vars)
	}
	return nil
}

func checkConstraintExprVars(e Expr, vars map[byte]*VarInfo) error {
	switch n := e.(type) {
	case *VarRefExpr:
		if _, ok := vars[n.Name]; !ok {
			return &SyntaxError{Span: n.Span, Message: fmt.Sprintf("unbound variable %c in constraint", n.Name)}
		}
	case *ConcatExpr:
		for _, it := range n.Items {
			if err := checkConstraintExprVars(it, vars); err != nil {
				return err
			}
		}
	case *AnagramExpr:
		for _, a := range n.Add {
			if err := checkConstraintExprVars(a, vars); err != nil {
				return err
			}
		}
		for _, s := range n.Sub {
			if err := checkConstraintExprVars(s, vars); err != nil {
				return err
			}
		}
	case *RepeatExpr:
		return checkConstraintExprVars(n.Inner, vars)
	case *ReverseExpr:
		return checkConstraintExprVars(n.Inner, vars)
	case *GroupExpr:
		return checkConstraintExprVars(n.Inner, vars)
	case *PhraseGroupExpr:
		return checkConstraintExprVars(n.Inner, vars)
	case *TransformExpr:
		if err := validateTransform(n); err != nil {
			return err
		}
		for _, arg := range n.Args {
			if arg.Expr != nil {
				if err := checkConstraintExprVars(arg.Expr, vars); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func evalExprInterval(e Expr, vars map[byte]*VarInfo, maxL int) Interval {
	switch n := e.(type) {
	case *LiteralExpr:
		if n.IsPunct {
			return Interval{Min: 0, Max: 0}
		}
		return Interval{Min: 1, Max: 1}
	case *AnyLetterExpr, *CharClassExpr:
		return Interval{Min: 1, Max: 1}
	case *VarRefExpr:
		if v, ok := vars[n.Name]; ok {
			return v.Length
		}
		if n.IsDigit {
			return Interval{Min: 1, Max: 1}
		}
		return Interval{Min: 1, Max: maxL}
	case *CaptureExpr:
		iv := evalExprInterval(n.Inner, vars, maxL)
		if v, ok := vars[n.Name]; ok {
			return intersectInterval(iv, v.Length)
		}
		return iv
	case *GroupExpr:
		return evalExprInterval(n.Inner, vars, maxL)
	case *PhraseGroupExpr:
		return evalExprInterval(n.Inner, vars, maxL)
	case *ReverseExpr:
		return evalExprInterval(n.Inner, vars, maxL)
	case *NotExpr:
		// Negated sub-expressions can match any length unless proven universal.
		return Interval{Min: 0, Max: maxL}
	case *OrExpr:
		iv := evalExprInterval(n.Terms[0], vars, maxL)
		for _, t := range n.Terms[1:] {
			iv = unionInterval(iv, evalExprInterval(t, vars, maxL))
		}
		return iv
	case *AndExpr:
		iv := evalExprInterval(n.Terms[0], vars, maxL)
		for _, t := range n.Terms[1:] {
			iv = intersectInterval(iv, evalExprInterval(t, vars, maxL))
		}
		return iv
	case *ConcatExpr:
		iv := Interval{Min: 0, Max: 0}
		for _, it := range n.Items {
			iv = addInterval(iv, evalExprInterval(it, vars, maxL), maxL)
		}
		return iv
	case *RepeatExpr:
		// Repeating an unbound/bound span variable with {m,n} acts as a length bound on that variable (X{4} => |X|=4).
		if vr, ok := n.Inner.(*VarRefExpr); ok && !vr.IsDigit {
			hi := n.Max
			if hi < 0 || hi > maxL {
				hi = maxL
			}
			return Interval{Min: n.Min, Max: hi}
		}
		inner := evalExprInterval(n.Inner, vars, maxL)
		lo := inner.Min * n.Min
		if lo > maxL+1 {
			lo = maxL + 1
		}
		hi := maxL
		if n.Max >= 0 {
			hi = inner.Max * n.Max
			if hi > maxL {
				hi = maxL
			}
		}
		return Interval{Min: lo, Max: hi}
	case *AnagramExpr:
		addIV := Interval{Min: 0, Max: 0}
		for _, a := range n.Add {
			addIV = addInterval(addIV, evalExprInterval(a, vars, maxL), maxL)
		}
		subIV := Interval{Min: 0, Max: 0}
		for _, s := range n.Sub {
			subIV = addInterval(subIV, evalExprInterval(s, vars, maxL), maxL)
		}
		lo := addIV.Min - subIV.Max
		if lo < 0 {
			lo = 0
		}
		hi := addIV.Max - subIV.Min
		if hi > maxL {
			hi = maxL
		}
		return Interval{Min: lo, Max: hi}
	case *TransformExpr:
		switch n.Name {
		case "rev", "rot", "iso":
			return evalExprInterval(n.Args[0].Expr, vars, maxL)
		case "bank":
			// At least as many letters as distinct letters (lower bound 1 when non-empty), unbounded up to maxL.
			inner := evalExprInterval(n.Args[0].Expr, vars, maxL)
			lo := 1
			if inner.Min == 0 {
				lo = 0
			}
			return Interval{Min: lo, Max: maxL}
		case "subbank":
			return Interval{Min: 1, Max: maxL}
		case "alt":
			a := evalExprInterval(n.Args[0].Expr, vars, maxL)
			b := evalExprInterval(n.Args[1].Expr, vars, maxL)
			return addInterval(a, b, maxL)
		case "odd":
			a := evalExprInterval(n.Args[0].Expr, vars, maxL)
			return Interval{Min: (a.Min + 1) / 2, Max: (a.Max + 1) / 2}
		case "even":
			a := evalExprInterval(n.Args[0].Expr, vars, maxL)
			return Interval{Min: a.Min / 2, Max: a.Max / 2}
		case "subseq":
			a := evalExprInterval(n.Args[0].Expr, vars, maxL)
			return Interval{Min: 0, Max: a.Max}
		case "superseq":
			a := evalExprInterval(n.Args[0].Expr, vars, maxL)
			return Interval{Min: a.Min, Max: maxL}
		case "drop":
			a := evalExprInterval(n.Args[0].Expr, vars, maxL)
			k := n.Args[1].IntVal
			lo := a.Min - k
			if lo < 0 {
				lo = 0
			}
			hi := a.Max - k
			return Interval{Min: lo, Max: hi}
		case "phrase":
			return evalExprInterval(n.Args[0].Expr, vars, maxL)
		}
	}
	return Interval{Min: 0, Max: maxL}
}

func tightenExpr(e Expr, target Interval, vars map[byte]*VarInfo, maxL int) (bool, error) {
	changed := false
	tightenVar := func(name byte, iv Interval, sp Span) error {
		v, ok := vars[name]
		if !ok {
			return nil
		}
		nv := intersectInterval(v.Length, iv)
		if nv.IsEmpty() {
			return &SyntaxError{Span: sp, Message: fmt.Sprintf("variable %c has incompatible length constraints", name)}
		}
		if nv != v.Length {
			v.Length = nv
			changed = true
		}
		return nil
	}

	switch n := e.(type) {
	case *VarRefExpr:
		if err := tightenVar(n.Name, target, n.Span); err != nil {
			return false, err
		}
	case *CaptureExpr:
		innerIV := evalExprInterval(n.Inner, vars, maxL)
		comb := intersectInterval(target, innerIV)
		if err := tightenVar(n.Name, comb, n.Span); err != nil {
			return false, err
		}
		ch, err := tightenExpr(n.Inner, comb, vars, maxL)
		return changed || ch, err
	case *RepeatExpr:
		if vr, ok := n.Inner.(*VarRefExpr); ok && !vr.IsDigit {
			hi := n.Max
			if hi < 0 || hi > maxL {
				hi = maxL
			}
			if err := tightenVar(vr.Name, intersectInterval(target, Interval{Min: n.Min, Max: hi}), n.Span); err != nil {
				return false, err
			}
		}
	case *GroupExpr:
		return tightenExpr(n.Inner, target, vars, maxL)
	case *PhraseGroupExpr:
		return tightenExpr(n.Inner, target, vars, maxL)
	case *ReverseExpr:
		return tightenExpr(n.Inner, target, vars, maxL)
	case *AndExpr:
		for _, t := range n.Terms {
			ch, err := tightenExpr(t, target, vars, maxL)
			if err != nil {
				return false, err
			}
			if ch {
				changed = true
			}
		}
	case *ConcatExpr:
		itemIVs := make([]Interval, len(n.Items))
		totalMin := 0
		totalMax := 0
		for i, it := range n.Items {
			itemIVs[i] = evalExprInterval(it, vars, maxL)
			totalMin += itemIVs[i].Min
			totalMax += itemIVs[i].Max
		}
		for i, it := range n.Items {
			otherMin := totalMin - itemIVs[i].Min
			otherMax := totalMax - itemIVs[i].Max
			lo := target.Min - otherMax
			if lo < 0 {
				lo = 0
			}
			hi := target.Max - otherMin
			if hi > maxL {
				hi = maxL
			}
			ch, err := tightenExpr(it, Interval{Min: lo, Max: hi}, vars, maxL)
			if err != nil {
				return false, err
			}
			if ch {
				changed = true
			}
		}
	case *AnagramExpr:
		if len(n.Sub) == 0 {
			addIVs := make([]Interval, len(n.Add))
			totalMin := 0
			totalMax := 0
			for i, a := range n.Add {
				addIVs[i] = evalExprInterval(a, vars, maxL)
				totalMin += addIVs[i].Min
				totalMax += addIVs[i].Max
			}
			for i, a := range n.Add {
				otherMin := totalMin - addIVs[i].Min
				otherMax := totalMax - addIVs[i].Max
				lo := target.Min - otherMax
				if lo < 0 {
					lo = 0
				}
				hi := target.Max - otherMin
				if hi > maxL {
					hi = maxL
				}
				ch, err := tightenExpr(a, Interval{Min: lo, Max: hi}, vars, maxL)
				if err != nil {
					return false, err
				}
				if ch {
					changed = true
				}
			}
		}
	case *TransformExpr:
		switch n.Name {
		case "rev", "rot", "iso", "phrase":
			return tightenExpr(n.Args[0].Expr, target, vars, maxL)
		case "drop":
			k := n.Args[1].IntVal
			return tightenExpr(n.Args[0].Expr, Interval{Min: target.Min + k, Max: min(maxL, target.Max+k)}, vars, maxL)
		case "alt":
			aIV := evalExprInterval(n.Args[0].Expr, vars, maxL)
			bIV := evalExprInterval(n.Args[1].Expr, vars, maxL)
			// $alt(X, Y) requires |X| == |Y| or |X| == |Y|+1.
			ch1, err := tightenExpr(n.Args[0].Expr, Interval{Min: max(0, target.Min-bIV.Max), Max: min(maxL, target.Max-bIV.Min)}, vars, maxL)
			if err != nil {
				return false, err
			}
			ch2, err := tightenExpr(n.Args[1].Expr, Interval{Min: max(0, target.Min-aIV.Max), Max: min(maxL, target.Max-aIV.Min)}, vars, maxL)
			return ch1 || ch2, err
		}
	}
	return changed, nil
}

func propagateConstraintLengths(c Constraint, vars map[byte]*VarInfo, maxL int) (bool, error) {
	cmp, ok := c.(*CompareConstraint)
	if !ok {
		return false, nil
	}
	changed := false

	// Pattern equality/match constraints propagate lengths between LHS and RHS (e.g. `<XYZ> = clinteastwood`).
	if cmp.Op == CmpEq || cmp.Op == CmpMatch {
		lt, lok := cmp.Left.(*PatternTerm)
		rt, rok := cmp.Right.(*PatternTerm)
		if lok && rok {
			lIV := evalExprInterval(lt.Expr, vars, maxL)
			rIV := evalExprInterval(rt.Expr, vars, maxL)
			both := intersectInterval(lIV, rIV)
			if both.IsEmpty() {
				return false, &SyntaxError{Span: cmp.Span, Message: "constraint sides have incompatible lengths"}
			}
			if ch, err := tightenExpr(lt.Expr, both, vars, maxL); err != nil {
				return false, err
			} else if ch {
				changed = true
			}
			if ch, err := tightenExpr(rt.Expr, both, vars, maxL); err != nil {
				return false, err
			} else if ch {
				changed = true
			}
			return changed, nil
		}
	}

	// Length comparisons: len(X) + off1 <op> len(Y) + off2.
	lt, lok := cmp.Left.(*LenTerm)
	rt, rok := cmp.Right.(*LenTerm)
	if !lok || !rok {
		return false, nil
	}
	termInterval := func(t *LenTerm) Interval {
		if t.Var == 0 {
			return Interval{Min: t.Offset, Max: t.Offset}
		}
		v := vars[t.Var]
		return Interval{Min: v.Length.Min + t.Offset, Max: v.Length.Max + t.Offset}
	}
	lIV := termInterval(lt)
	rIV := termInterval(rt)

	applyBound := func(t *LenTerm, bound Interval) error {
		if t.Var == 0 {
			if intersectInterval(Interval{Min: t.Offset, Max: t.Offset}, bound).IsEmpty() {
				return &SyntaxError{Span: cmp.Span, Message: "unsatisfiable length comparison"}
			}
			return nil
		}
		v := vars[t.Var]
		nv := intersectInterval(v.Length, Interval{Min: bound.Min - t.Offset, Max: bound.Max - t.Offset})
		if nv.IsEmpty() {
			return &SyntaxError{Span: cmp.Span, Message: fmt.Sprintf("variable %c length constraint is unsatisfiable", t.Var)}
		}
		if nv != v.Length {
			v.Length = nv
			changed = true
		}
		return nil
	}

	switch cmp.Op {
	case CmpEq:
		both := intersectInterval(lIV, rIV)
		if err := applyBound(lt, both); err != nil {
			return false, err
		}
		if err := applyBound(rt, both); err != nil {
			return false, err
		}
	case CmpLt:
		if err := applyBound(lt, Interval{Min: 0, Max: rIV.Max - 1}); err != nil {
			return false, err
		}
		if err := applyBound(rt, Interval{Min: lIV.Min + 1, Max: maxL + 100}); err != nil {
			return false, err
		}
	case CmpLte:
		if err := applyBound(lt, Interval{Min: 0, Max: rIV.Max}); err != nil {
			return false, err
		}
		if err := applyBound(rt, Interval{Min: lIV.Min, Max: maxL + 100}); err != nil {
			return false, err
		}
	case CmpGt:
		if err := applyBound(lt, Interval{Min: rIV.Min + 1, Max: maxL + 100}); err != nil {
			return false, err
		}
		if err := applyBound(rt, Interval{Min: 0, Max: lIV.Max - 1}); err != nil {
			return false, err
		}
	case CmpGte:
		if err := applyBound(lt, Interval{Min: rIV.Min, Max: maxL + 100}); err != nil {
			return false, err
		}
		if err := applyBound(rt, Interval{Min: 0, Max: lIV.Max}); err != nil {
			return false, err
		}
	}
	return changed, nil
}
