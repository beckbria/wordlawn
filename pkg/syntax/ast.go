package syntax

// Query is the root AST node of a parsed Wordlawn query.
type Query struct {
	Raw         string
	Slots       []Slot
	Constraints []Constraint
}

// Slot represents one comma-separated word slot in a query.
type Slot struct {
	DictAlias        string // Optional dictionary alias (e.g. "states" from "states::X")
	BindVar          byte   // Optional top-level slot binding ('A'..'Z'), or 0
	Expr             Expr
	HasExplicitSpace bool
	Span             Span
}

// Expr is implemented by all pattern expression AST nodes.
type Expr interface {
	exprNode()
	NodeSpan() Span
}

type OrExpr struct {
	Terms []Expr
	Span  Span
}

func (*OrExpr) exprNode()          {}
func (e *OrExpr) NodeSpan() Span   { return e.Span }

type AndExpr struct {
	Terms []Expr
	Span  Span
}

func (*AndExpr) exprNode()         {}
func (e *AndExpr) NodeSpan() Span  { return e.Span }

type NotExpr struct {
	Inner Expr
	Span  Span
}

func (*NotExpr) exprNode()         {}
func (e *NotExpr) NodeSpan() Span  { return e.Span }

type ConcatExpr struct {
	Items []Expr
	Span  Span
}

func (*ConcatExpr) exprNode()        {}
func (e *ConcatExpr) NodeSpan() Span { return e.Span }

// RepeatExpr applies a postfix regex quantifier (*, +, ?, {m,n}) to Inner.
// Max == -1 denotes unbounded repetition.
type RepeatExpr struct {
	Inner Expr
	Min   int
	Max   int
	Span  Span
}

func (*RepeatExpr) exprNode()        {}
func (e *RepeatExpr) NodeSpan() Span { return e.Span }

type ReverseExpr struct {
	Inner Expr
	Span  Span
}

func (*ReverseExpr) exprNode()        {}
func (e *ReverseExpr) NodeSpan() Span { return e.Span }

// LiteralExpr represents a single literal letter (case-folded or exact) or literal punctuation.
type LiteralExpr struct {
	Canon     byte // 0..25 when !IsPunct
	ExactRune rune // Original rune when Exact is true
	Exact     bool // True when escaped alphabetic (\A, \é)
	IsPunct   bool // True for spaces, hyphens, apostrophes, or escaped punctuation
	Punct     rune // Literal punctuation rune when IsPunct is true
	Span      Span
}

func (*LiteralExpr) exprNode()        {}
func (e *LiteralExpr) NodeSpan() Span { return e.Span }

type AnyLetterExpr struct {
	Span Span
}

func (*AnyLetterExpr) exprNode()        {}
func (e *AnyLetterExpr) NodeSpan() Span { return e.Span }

// CharClassExpr matches one canonical letter whose bit is set in Mask (bits 0..25).
type CharClassExpr struct {
	Mask    uint32
	Negated bool
	Span    Span
}

func (*CharClassExpr) exprNode()        {}
func (e *CharClassExpr) NodeSpan() Span { return e.Span }

// VarRefExpr references a single-letter digit variable ('0'..'9') or span variable ('A'..'Z').
type VarRefExpr struct {
	Name    byte
	IsDigit bool
	Span    Span
}

func (*VarRefExpr) exprNode()        {}
func (e *VarRefExpr) NodeSpan() Span { return e.Span }

// CaptureExpr binds span variable Name ('A'..'Z') to the match of Inner: (Name: Inner).
type CaptureExpr struct {
	Name  byte
	Inner Expr
	Span  Span
}

func (*CaptureExpr) exprNode()        {}
func (e *CaptureExpr) NodeSpan() Span { return e.Span }

// GroupExpr represents parenthesized grouping (...), preserved so <balderd(ash)>
// distinguishes contiguous slices from loose multiset letters.
type GroupExpr struct {
	Inner Expr
	Span  Span
}

func (*GroupExpr) exprNode()        {}
func (e *GroupExpr) NodeSpan() Span { return e.Span }

// PhraseGroupExpr represents a double-quoted exact-space group ("...").
type PhraseGroupExpr struct {
	Inner Expr
	Span  Span
}

func (*PhraseGroupExpr) exprNode()        {}
func (e *PhraseGroupExpr) NodeSpan() Span { return e.Span }

// AnagramExpr represents <add1 + add2 - sub1 ...>.
type AnagramExpr struct {
	Add  []Expr
	Sub  []Expr
	Span Span
}

func (*AnagramExpr) exprNode()        {}
func (e *AnagramExpr) NodeSpan() Span { return e.Span }

// TransformArg is one argument passed to a $fn(...) transform call.
type TransformArg struct {
	Expr     Expr // Non-nil for pattern/expression arguments
	IsInt    bool // True for integer literal argument (e.g. $rot(X, 7))
	IntVal   int
	IsRange  bool // True for integer range argument (e.g. $rot(X, 1..25))
	RangeMin int
	RangeMax int
	Span     Span
}

type TransformExpr struct {
	Name string // Lowercase function name without '$' (e.g. "bank", "rot", "phrase")
	Args []TransformArg
	Span Span
}

func (*TransformExpr) exprNode()        {}
func (e *TransformExpr) NodeSpan() Span { return e.Span }

// --- Side Constraints (after ';') ---

type Constraint interface {
	constraintNode()
	NodeSpan() Span
}

type CompareOp uint8

const (
	CmpEq    CompareOp = iota // = or ==
	CmpNeq                    // !=
	CmpLt                     // <
	CmpLte                    // <=
	CmpGt                     // >
	CmpGte                    // >=
	CmpMatch                  // ~
)

func (op CompareOp) String() string {
	switch op {
	case CmpEq:
		return "="
	case CmpNeq:
		return "!="
	case CmpLt:
		return "<"
	case CmpLte:
		return "<="
	case CmpGt:
		return ">"
	case CmpGte:
		return ">="
	case CmpMatch:
		return "~"
	default:
		return "?"
	}
}

type ConstraintTerm interface {
	constraintTermNode()
	NodeSpan() Span
}

// PatternTerm is a pattern/anagram/variable expression inside a side constraint.
type PatternTerm struct {
	Expr Expr
	Span Span
}

func (*PatternTerm) constraintTermNode() {}
func (t *PatternTerm) NodeSpan() Span    { return t.Span }

// LenTerm represents len(Var) + Offset or a pure integer constant (when Var == 0).
type LenTerm struct {
	Var    byte // 'A'..'Z' or '0'..'9', or 0 for pure integer constant
	Offset int  // Integer constant or additive offset
	Span   Span
}

func (*LenTerm) constraintTermNode() {}
func (t *LenTerm) NodeSpan() Span    { return t.Span }

type CompareConstraint struct {
	Op    CompareOp
	Left  ConstraintTerm
	Right ConstraintTerm
	Span  Span
}

func (*CompareConstraint) constraintNode() {}
func (c *CompareConstraint) NodeSpan() Span {
	return c.Span
}

type DistinctConstraint struct {
	Vars []byte
	Span Span
}

func (*DistinctConstraint) constraintNode() {}
func (c *DistinctConstraint) NodeSpan() Span {
	return c.Span
}

type NotConstraint struct {
	Inner Constraint
	Span  Span
}

func (*NotConstraint) constraintNode() {}
func (c *NotConstraint) NodeSpan() Span {
	return c.Span
}
