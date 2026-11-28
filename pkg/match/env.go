// Package match implements Wordlawn's backtracking unification VM, multiset anagram algebra,
// and wordplay transform evaluators ($bank, $rot, $iso, $alt, $odd, $even, $subseq, $drop).
package match

import (
	"bytes"

	"wordlawn/pkg/alphabet"
	"wordlawn/pkg/syntax"
)

const totalVarSlots = 36 // 0..9 -> '0'..'9', 10..35 -> 'A'..'Z'

// VarIndex maps a variable name ('0'..'9' or 'A'..'Z') to [0, 35], or -1 if invalid.
func VarIndex(name byte) int {
	if name >= '0' && name <= '9' {
		return int(name - '0')
	}
	if name >= 'A' && name <= 'Z' {
		return 10 + int(name-'A')
	}
	return -1
}

// VarName maps [0, 35] back to '0'..'9' or 'A'..'Z'.
func VarName(idx int) byte {
	if idx >= 0 && idx < 10 {
		return byte('0' + idx)
	}
	return byte('A' + idx - 10)
}

// Env stores bound canonical letter sequences for variables and auxiliary match metadata.
type Env struct {
	bound      [totalVarSlots]bool
	vals       [totalVarSlots][]byte
	RotShift   int // -1 if unset, else 0..25 from $rot
	HasBalance bool
	Balance    [alphabet.NumLetters]int8 // >0: added letter, <0: omitted letter
}

// NewEnv creates an empty variable binding environment.
func NewEnv() *Env {
	return &Env{RotShift: -1}
}

// Reset clears all bindings and metadata on e.
func (e *Env) Reset() {
	e.bound = [totalVarSlots]bool{}
	e.RotShift = -1
	e.HasBalance = false
	e.Balance = [alphabet.NumLetters]int8{}
}

// Clone returns an independent copy of e (copying bound canonical slices).
func (e *Env) Clone() *Env {
	cp := &Env{
		bound:      e.bound,
		RotShift:   e.RotShift,
		HasBalance: e.HasBalance,
		Balance:    e.Balance,
	}
	for i := range cp.bound {
		if cp.bound[i] {
			cp.vals[i] = append([]byte(nil), e.vals[i]...)
		}
	}
	return cp
}

// CopyFrom overwrites e with a snapshot of src.
func (e *Env) CopyFrom(src *Env) {
	e.bound = src.bound
	e.RotShift = src.RotShift
	e.HasBalance = src.HasBalance
	e.Balance = src.Balance
	for i := range src.bound {
		if src.bound[i] {
			e.vals[i] = append(e.vals[i][:0], src.vals[i]...)
		}
	}
}

// Get returns the bound canonical bytes for name and whether it is bound.
func (e *Env) Get(name byte) ([]byte, bool) {
	idx := VarIndex(name)
	if idx < 0 || !e.bound[idx] {
		return nil, false
	}
	return e.vals[idx], true
}

// Set binds name to val (copying into e's internal buffer).
func (e *Env) Set(name byte, val []byte) {
	idx := VarIndex(name)
	if idx < 0 {
		return
	}
	e.bound[idx] = true
	e.vals[idx] = append(e.vals[idx][:0], val...)
}

// Unset removes the binding for name.
func (e *Env) Unset(name byte) {
	idx := VarIndex(name)
	if idx >= 0 {
		e.bound[idx] = false
	}
}

// FormatBalance formats the anagram balance suffix (e.g. "-K+R", "+RS") and total balance count.
func (e *Env) FormatBalance() (string, int) {
	if !e.HasBalance {
		return "", 0
	}
	var buf []byte
	total := 0
	wroteMinus := false
	for c := 0; c < alphabet.NumLetters; c++ {
		if e.Balance[c] < 0 {
			if !wroteMinus {
				buf = append(buf, '-')
				wroteMinus = true
			}
			for k := 0; k < int(-e.Balance[c]); k++ {
				buf = append(buf, byte('A'+c))
				total++
			}
		}
	}
	wrotePlus := false
	for c := 0; c < alphabet.NumLetters; c++ {
		if e.Balance[c] > 0 {
			if !wrotePlus {
				buf = append(buf, '+')
				wrotePlus = true
			}
			for k := 0; k < int(e.Balance[c]); k++ {
				buf = append(buf, byte('A'+c))
				total++
			}
		}
	}
	return string(buf), total
}

// EqualBindings reports whether two environments have identical variable bindings and shift.
func EqualBindings(a, b *Env) bool {
	if a.RotShift != b.RotShift {
		return false
	}
	for i := 0; i < totalVarSlots; i++ {
		if a.bound[i] != b.bound[i] {
			return false
		}
		if a.bound[i] && !bytes.Equal(a.vals[i], b.vals[i]) {
			return false
		}
	}
	return true
}

// BindingSummary extracts sorted (name, asciiValue) pairs for the requested variable names.
type VarBinding struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// ExtractBindings builds displayable bindings for the given variable names (plus rot if set).
func (e *Env) ExtractBindings(vars []byte) []VarBinding {
	var out []VarBinding
	for _, name := range vars {
		if val, ok := e.Get(name); ok {
			out = append(out, VarBinding{
				Name:  string(name),
				Value: alphabet.CanonToASCII(val),
			})
		}
	}
	if e.RotShift >= 0 {
		out = append(out, VarBinding{
			Name:  "rot",
			Value: itoaSmall(e.RotShift),
		})
	}
	return out
}

func itoaSmall(n int) string {
	if n < 10 {
		return string(byte('0' + n))
	}
	return string([]byte{byte('0' + n/10), byte('0' + n%10)})
}

// EvalDeterministic computes the exact canonical bytes of expr if all variables inside expr
// are bound in env and expr has no nondeterministic wildcards or anagrams.
func EvalDeterministic(e syntax.Expr, env *Env, dst []byte) ([]byte, bool) {
	out := dst[:0]
	var eval func(syntax.Expr) bool
	eval = func(expr syntax.Expr) bool {
		switch n := expr.(type) {
		case *syntax.LiteralExpr:
			if n.IsPunct {
				return true
			}
			out = append(out, n.Canon)
			return true
		case *syntax.VarRefExpr:
			if env == nil {
				return false
			}
			v, ok := env.Get(n.Name)
			if !ok {
				return false
			}
			out = append(out, v...)
			return true
		case *syntax.GroupExpr:
			return eval(n.Inner)
		case *syntax.PhraseGroupExpr:
			return eval(n.Inner)
		case *syntax.CaptureExpr:
			if env != nil {
				if v, ok := env.Get(n.Name); ok {
					out = append(out, v...)
					return true
				}
			}
			return eval(n.Inner)
		case *syntax.ConcatExpr:
			for _, it := range n.Items {
				if !eval(it) {
					return false
				}
			}
			return true
		case *syntax.ReverseExpr:
			start := len(out)
			if !eval(n.Inner) {
				return false
			}
			reverseSlice(out[start:])
			return true
		case *syntax.TransformExpr:
			return evalDeterministicTransform(n, env, &out)
		default:
			return false
		}
	}
	if !eval(e) {
		return nil, false
	}
	return out, true
}

func reverseSlice(b []byte) {
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
}
