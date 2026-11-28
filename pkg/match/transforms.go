package match

import (
	"bytes"

	"wordlawn/pkg/alphabet"
	"wordlawn/pkg/syntax"
)

func evalDeterministicTransform(t *syntax.TransformExpr, env *Env, out *[]byte) bool {
	var aBuf, bBuf [alphabet.MaxWordLength]byte
	switch t.Name {
	case "rev":
		a, ok := EvalDeterministic(t.Args[0].Expr, env, aBuf[:0])
		if !ok {
			return false
		}
		reverseSlice(a)
		*out = append(*out, a...)
		return true

	case "rot":
		if len(t.Args) != 2 || !t.Args[1].IsInt {
			return false
		}
		a, ok := EvalDeterministic(t.Args[0].Expr, env, aBuf[:0])
		if !ok {
			return false
		}
		k := byte(t.Args[1].IntVal % alphabet.NumLetters)
		for _, c := range a {
			*out = append(*out, (c+k)%alphabet.NumLetters)
		}
		return true

	case "alt":
		a, ok1 := EvalDeterministic(t.Args[0].Expr, env, aBuf[:0])
		b, ok2 := EvalDeterministic(t.Args[1].Expr, env, bBuf[:0])
		if !ok1 || !ok2 {
			return false
		}
		if len(a) != len(b) && len(a) != len(b)+1 {
			return false
		}
		for i := 0; i < len(a); i++ {
			*out = append(*out, a[i])
			if i < len(b) {
				*out = append(*out, b[i])
			}
		}
		return true

	case "odd":
		a, ok := EvalDeterministic(t.Args[0].Expr, env, aBuf[:0])
		if !ok {
			return false
		}
		for i := 0; i < len(a); i += 2 {
			*out = append(*out, a[i])
		}
		return true

	case "even":
		a, ok := EvalDeterministic(t.Args[0].Expr, env, aBuf[:0])
		if !ok {
			return false
		}
		for i := 1; i < len(a); i += 2 {
			*out = append(*out, a[i])
		}
		return true
	}
	return false
}

func (m *Matcher) matchTransform(
	t *syntax.TransformExpr,
	canon []byte,
	pos, end int,
	env *Env,
	cont func(*Env, int) bool,
) bool {
	// Fast path for deterministic transforms ($rev, $rot(X, k), $alt(X, Y), $odd(W), $even(W)).
	var detBuf [alphabet.MaxWordLength]byte
	if det, ok := EvalDeterministic(t, env, detBuf[:0]); ok {
		if pos+len(det) <= end && bytes.Equal(canon[pos:pos+len(det)], det) {
			return cont(env, pos+len(det))
		}
		return true
	}

	var argBuf [alphabet.MaxWordLength]byte
	switch t.Name {
	case "rev":
		return m.matchPrefix(&syntax.ReverseExpr{Inner: t.Args[0].Expr, Span: t.Span}, canon, pos, end, env, cont)

	case "phrase":
		// Inside single-entry Matcher, $phrase(inner) matches inner against the canonical sequence.
		return m.matchPrefix(t.Args[0].Expr, canon, pos, end, env, cont)

	case "bank":
		arg, ok := EvalDeterministic(t.Args[0].Expr, env, argBuf[:0])
		if !ok {
			return true
		}
		wantMask := alphabet.AlphaMask(arg)
		for split := end; split >= pos+1; split-- {
			if alphabet.AlphaMask(canon[pos:split]) == wantMask {
				if !cont(env, split) {
					return false
				}
			}
		}
		return true

	case "subbank":
		arg, ok := EvalDeterministic(t.Args[0].Expr, env, argBuf[:0])
		if !ok {
			return true
		}
		allowMask := alphabet.AlphaMask(arg)
		for split := end; split >= pos+1; split-- {
			if (alphabet.AlphaMask(canon[pos:split]) & ^allowMask) == 0 {
				if !cont(env, split) {
					return false
				}
			}
		}
		return true

	case "rot":
		arg, ok := EvalDeterministic(t.Args[0].Expr, env, argBuf[:0])
		if !ok || pos+len(arg) > end {
			return true
		}
		lo, hi := 1, 25
		if len(t.Args) == 2 {
			if t.Args[1].IsInt {
				lo, hi = t.Args[1].IntVal, t.Args[1].IntVal
			} else if t.Args[1].IsRange {
				lo, hi = t.Args[1].RangeMin, t.Args[1].RangeMax
			}
		}
		seg := canon[pos : pos+len(arg)]
		if len(arg) == 0 {
			return cont(env, pos)
		}
		shift := (int(seg[0]) - int(arg[0]) + alphabet.NumLetters) % alphabet.NumLetters
		if shift < lo || shift > hi {
			return true
		}
		for i := 1; i < len(arg); i++ {
			if (int(arg[i])+shift)%alphabet.NumLetters != int(seg[i]) {
				return true
			}
		}
		prevShift := env.RotShift
		env.RotShift = shift
		kg := cont(env, pos+len(arg))
		if !kg {
			return false
		}
		env.RotShift = prevShift
		return true

	case "iso":
		arg, ok := EvalDeterministic(t.Args[0].Expr, env, argBuf[:0])
		if !ok || pos+len(arg) > end {
			return true
		}
		var wantSig, gotSig [alphabet.MaxWordLength]byte
		ws := alphabet.IsoSignature(wantSig[:0], arg)
		gs := alphabet.IsoSignature(gotSig[:0], canon[pos:pos+len(arg)])
		if bytes.Equal(ws, gs) {
			return cont(env, pos+len(arg))
		}
		return true

	case "subseq":
		arg, ok := EvalDeterministic(t.Args[0].Expr, env, argBuf[:0])
		if !ok {
			return true
		}
		maxSplit := min(end, pos+len(arg))
		for split := maxSplit; split >= pos; split-- {
			if isSubsequence(canon[pos:split], arg) {
				if !cont(env, split) {
					return false
				}
			}
		}
		return true

	case "superseq":
		arg, ok := EvalDeterministic(t.Args[0].Expr, env, argBuf[:0])
		if !ok {
			return true
		}
		for split := end; split >= pos+len(arg); split-- {
			if isSubsequence(arg, canon[pos:split]) {
				if !cont(env, split) {
					return false
				}
			}
		}
		return true

	case "drop":
		arg, ok := EvalDeterministic(t.Args[0].Expr, env, argBuf[:0])
		if !ok {
			return true
		}
		k := t.Args[1].IntVal
		wantLen := len(arg) - k
		if wantLen < 0 || pos+wantLen > end {
			return true
		}
		if isSubsequence(canon[pos:pos+wantLen], arg) {
			return cont(env, pos+wantLen)
		}
		return true

	case "alt":
		// Support binding unbound X and/or Y from a candidate word W in $alt(X, Y).
		var oddBuf, evenBuf [alphabet.MaxWordLength]byte
		for split := end; split >= pos+2; split-- {
			seg := canon[pos:split]
			odd := oddBuf[:0]
			even := evenBuf[:0]
			for i, c := range seg {
				if i%2 == 0 {
					odd = append(odd, c)
				} else {
					even = append(even, c)
				}
			}
			snap := env.Clone()
			stopped := false
			m.matchPrefix(t.Args[0].Expr, odd, 0, len(odd), env, func(e1 *Env, np1 int) bool {
				if np1 != len(odd) {
					return true
				}
				return m.matchPrefix(t.Args[1].Expr, even, 0, len(even), e1, func(e2 *Env, np2 int) bool {
					if np2 != len(even) {
						return true
					}
					if !cont(e2, split) {
						stopped = true
						return false
					}
					return true
				})
			})
			if stopped {
				return false
			}
			env.CopyFrom(snap)
		}
		return true

	case "odd", "even":
		// Handled by EvalDeterministic once arg is bound.
		return true
	}
	return true
}

// isSubsequence reports whether sub appears in order (not necessarily contiguously) inside sup.
func isSubsequence(sub, sup []byte) bool {
	if len(sub) > len(sup) {
		return false
	}
	i := 0
	for j := 0; j < len(sup) && i < len(sub); j++ {
		if sub[i] == sup[j] {
			i++
		}
	}
	return i == len(sub)
}
