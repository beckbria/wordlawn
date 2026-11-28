package search

import (
	"bytes"

	"wordlawn/pkg/alphabet"
	"wordlawn/pkg/match"
	"wordlawn/pkg/syntax"
)

// evalConstraints evaluates all `;` side constraints against env.
func evalConstraints(constraints []syntax.Constraint, m *match.Matcher, env *match.Env) bool {
	for _, c := range constraints {
		if !evalConstraint(c, m, env) {
			return false
		}
	}
	return true
}

func evalConstraint(c syntax.Constraint, m *match.Matcher, env *match.Env) bool {
	switch n := c.(type) {
	case *syntax.NotConstraint:
		return !evalConstraint(n.Inner, m, env)

	case *syntax.DistinctConstraint:
		for i := 0; i < len(n.Vars); i++ {
			vi, oki := env.Get(n.Vars[i])
			if !oki {
				return false
			}
			for j := i + 1; j < len(n.Vars); j++ {
				vj, okj := env.Get(n.Vars[j])
				if !okj || bytes.Equal(vi, vj) {
					return false
				}
			}
		}
		return true

	case *syntax.CompareConstraint:
		// Numeric len(...) comparisons.
		if lt, lok := n.Left.(*syntax.LenTerm); lok {
			rt, rok := n.Right.(*syntax.LenTerm)
			if !rok {
				return false
			}
			lv, ok1 := evalLenTerm(lt, env)
			rv, ok2 := evalLenTerm(rt, env)
			if !ok1 || !ok2 {
				return false
			}
			return compareInt(lv, rv, n.Op)
		}

		// Pattern/string comparisons.
		lt, lok := n.Left.(*syntax.PatternTerm)
		rt, rok := n.Right.(*syntax.PatternTerm)
		if !lok || !rok {
			return false
		}
		var lBuf, rBuf [alphabet.MaxWordLength]byte
		lDet, lOK := match.EvalDeterministic(lt.Expr, env, lBuf[:0])
		rDet, rOK := match.EvalDeterministic(rt.Expr, env, rBuf[:0])

		if lOK && rOK {
			cmp := bytes.Compare(lDet, rDet)
			switch n.Op {
			case syntax.CmpEq, syntax.CmpMatch:
				return cmp == 0
			case syntax.CmpNeq:
				return cmp != 0
			case syntax.CmpLt:
				return cmp < 0
			case syntax.CmpLte:
				return cmp <= 0
			case syntax.CmpGt:
				return cmp > 0
			case syntax.CmpGte:
				return cmp >= 0
			}
		}

		// One side deterministic and the other a pattern (e.g. `<XYZ> = clinteastwood` or `XY ~ <waterhegm>`).
		if rOK && (n.Op == syntax.CmpEq || n.Op == syntax.CmpMatch || n.Op == syntax.CmpNeq) {
			hit := m.Match(lt.Expr, rDet, alphabet.CanonToASCII(rDet), env.Clone())
			if n.Op == syntax.CmpNeq {
				return !hit
			}
			return hit
		}
		if lOK && (n.Op == syntax.CmpEq || n.Op == syntax.CmpMatch || n.Op == syntax.CmpNeq) {
			hit := m.Match(rt.Expr, lDet, alphabet.CanonToASCII(lDet), env.Clone())
			if n.Op == syntax.CmpNeq {
				return !hit
			}
			return hit
		}
		return false
	}
	return true
}

func evalLenTerm(t *syntax.LenTerm, env *match.Env) (int, bool) {
	if t.Var == 0 {
		return t.Offset, true
	}
	v, ok := env.Get(t.Var)
	if !ok {
		return 0, false
	}
	return len(v) + t.Offset, true
}

func compareInt(a, b int, op syntax.CompareOp) bool {
	switch op {
	case syntax.CmpEq, syntax.CmpMatch:
		return a == b
	case syntax.CmpNeq:
		return a != b
	case syntax.CmpLt:
		return a < b
	case syntax.CmpLte:
		return a <= b
	case syntax.CmpGt:
		return a > b
	case syntax.CmpGte:
		return a >= b
	default:
		return false
	}
}
