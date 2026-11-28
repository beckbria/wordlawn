package syntax

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"wordlawn/pkg/alphabet"
)

const allAlphaMask uint32 = (1 << alphabet.NumLetters) - 1

type parser struct {
	eq       expandedQuery
	s        string
	pos      int
	inQuote  bool
	inAnag   bool
	inConstr bool
}

// Parse lexes, macro-expands, and parses a Wordlawn query string into an AST.
func Parse(raw string, opts ParseOptions) (*Query, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, &SyntaxError{
			Span:    Span{Start: 0, End: len(raw)},
			Message: "query is empty",
		}
	}
	eq := expandMacros(raw, opts)
	p := &parser{eq: eq, s: eq.text}
	q, err := p.parseQuery()
	if err != nil {
		return nil, err
	}
	return q, nil
}

func (p *parser) errAt(start, end int, msg, hint string) error {
	return &SyntaxError{
		Span:    p.eq.span(start, end),
		Message: msg,
		Hint:    hint,
	}
}

func (p *parser) eof() bool { return p.pos >= len(p.s) }

func (p *parser) peek() byte {
	if p.pos >= len(p.s) {
		return 0
	}
	return p.s[p.pos]
}

func (p *parser) skipSpaces() {
	for p.pos < len(p.s) && (p.s[p.pos] == ' ' || p.s[p.pos] == '\t' || p.s[p.pos] == '\n' || p.s[p.pos] == '\r') {
		p.pos++
	}
}

func (p *parser) parseQuery() (*Query, error) {
	p.skipSpaces()
	if p.peek() == ';' {
		rest := strings.TrimSpace(p.s[p.pos+1:])
		example := "letters"
		if rest != "" && len(rest) <= 24 && !strings.ContainsAny(rest, " \t\n,;") {
			example = rest
		}
		return nil, p.errAt(p.pos, p.pos+1,
			"expected a pattern slot before ';'",
			fmt.Sprintf("use '<%s>' for anagrams; ';' introduces side constraints after word slots", example))
	}

	var slots []Slot
	for {
		slot, err := p.parseSlot()
		if err != nil {
			return nil, err
		}
		slots = append(slots, slot)
		p.skipSpaces()
		if p.peek() == ',' {
			p.pos++
			p.skipSpaces()
			if p.eof() || p.peek() == ';' {
				return nil, p.errAt(p.pos-1, p.pos, "expected a word slot after ','", "")
			}
			continue
		}
		break
	}

	var constraints []Constraint
	if p.peek() == ';' {
		p.pos++
		p.skipSpaces()
		if p.eof() {
			return nil, p.errAt(p.pos-1, p.pos, "expected a constraint after ';'", "")
		}
		p.inConstr = true
		for {
			c, err := p.parseConstraint()
			if err != nil {
				return nil, err
			}
			constraints = append(constraints, c)
			p.skipSpaces()
			if p.peek() == ',' {
				p.pos++
				p.skipSpaces()
				if p.eof() {
					return nil, p.errAt(p.pos-1, p.pos, "expected a constraint after ','", "")
				}
				continue
			}
			break
		}
		p.inConstr = false
	}

	p.skipSpaces()
	if !p.eof() {
		return nil, p.errAt(p.pos, p.pos+1, fmt.Sprintf("unexpected character %q", p.peek()), "")
	}

	return &Query{
		Raw:         p.eq.raw,
		Slots:       slots,
		Constraints: constraints,
	}, nil
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentPart(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9') || b == '-'
}

func (p *parser) tryReadDictAlias() string {
	save := p.pos
	if p.eof() || !isIdentStart(p.peek()) {
		return ""
	}
	for !p.eof() && isIdentPart(p.peek()) {
		p.pos++
	}
	if p.pos+1 < len(p.s) && p.s[p.pos] == ':' && p.s[p.pos+1] == ':' {
		alias := p.s[save:p.pos]
		p.pos += 2
		return alias
	}
	p.pos = save
	return ""
}

func (p *parser) tryReadSlotBindVar() byte {
	save := p.pos
	if p.eof() {
		return 0
	}
	b := p.peek()
	if b < 'A' || b > 'Z' {
		return 0
	}
	p.pos++
	p.skipSpaces()
	if p.peek() == ':' && (p.pos+1 >= len(p.s) || p.s[p.pos+1] != ':') {
		p.pos++
		return b
	}
	p.pos = save
	return 0
}

func (p *parser) parseSlot() (Slot, error) {
	p.skipSpaces()
	start := p.pos

	var dictAlias string
	var bindVar byte

	// Allow either `dict::B: expr` or `B: dict::expr`.
	if alias := p.tryReadDictAlias(); alias != "" {
		dictAlias = alias
		p.skipSpaces()
		bindVar = p.tryReadSlotBindVar()
	} else if bv := p.tryReadSlotBindVar(); bv != 0 {
		bindVar = bv
		p.skipSpaces()
		dictAlias = p.tryReadDictAlias()
	}

	p.skipSpaces()
	expr, err := p.parseOrExpr()
	if err != nil {
		return Slot{}, err
	}

	return Slot{
		DictAlias:        dictAlias,
		BindVar:          bindVar,
		Expr:             expr,
		HasExplicitSpace: exprHasExplicitSpace(expr),
		Span:             p.eq.span(start, p.pos),
	}, nil
}

func exprHasExplicitSpace(e Expr) bool {
	switch n := e.(type) {
	case *LiteralExpr:
		return n.IsPunct && n.Punct == ' '
	case *PhraseGroupExpr:
		return true
	case *OrExpr:
		for _, t := range n.Terms {
			if exprHasExplicitSpace(t) {
				return true
			}
		}
	case *AndExpr:
		for _, t := range n.Terms {
			if exprHasExplicitSpace(t) {
				return true
			}
		}
	case *NotExpr:
		return exprHasExplicitSpace(n.Inner)
	case *ConcatExpr:
		for _, it := range n.Items {
			if exprHasExplicitSpace(it) {
				return true
			}
		}
	case *RepeatExpr:
		return exprHasExplicitSpace(n.Inner)
	case *ReverseExpr:
		return exprHasExplicitSpace(n.Inner)
	case *CaptureExpr:
		return exprHasExplicitSpace(n.Inner)
	case *GroupExpr:
		return exprHasExplicitSpace(n.Inner)
	}
	return false
}

func (p *parser) parseOrExpr() (Expr, error) {
	p.skipSpaces()
	start := p.pos
	first, err := p.parseAndExpr()
	if err != nil {
		return nil, err
	}
	terms := []Expr{first}
	for {
		save := p.pos
		p.skipSpaces()
		if p.peek() == '|' {
			p.pos++
			p.skipSpaces()
			next, err := p.parseAndExpr()
			if err != nil {
				return nil, err
			}
			terms = append(terms, next)
			continue
		}
		p.pos = save
		break
	}
	if len(terms) == 1 {
		return first, nil
	}
	return &OrExpr{Terms: terms, Span: p.eq.span(start, p.pos)}, nil
}

func (p *parser) parseAndExpr() (Expr, error) {
	p.skipSpaces()
	start := p.pos
	first, err := p.parseUnaryExpr()
	if err != nil {
		return nil, err
	}
	terms := []Expr{first}
	for {
		save := p.pos
		p.skipSpaces()
		if p.peek() == '&' {
			p.pos++
			p.skipSpaces()
			next, err := p.parseUnaryExpr()
			if err != nil {
				return nil, err
			}
			terms = append(terms, next)
			continue
		}
		p.pos = save
		break
	}
	if len(terms) == 1 {
		return first, nil
	}
	return &AndExpr{Terms: terms, Span: p.eq.span(start, p.pos)}, nil
}

func (p *parser) parseUnaryExpr() (Expr, error) {
	p.skipSpaces()
	start := p.pos
	if p.peek() == '!' {
		p.pos++
		inner, err := p.parseUnaryExpr()
		if err != nil {
			return nil, err
		}
		return &NotExpr{Inner: inner, Span: p.eq.span(start, p.pos)}, nil
	}
	return p.parseConcatExpr()
}

func (p *parser) stopConcat() bool {
	if p.eof() {
		return true
	}
	ch := p.peek()
	if ch == ',' || ch == ';' || ch == ')' || ch == '|' || ch == '&' || ch == ']' || ch == '}' {
		return true
	}
	if p.inQuote && ch == '"' {
		return true
	}
	if p.inAnag && (ch == '>' || ch == '+' || ch == '-') {
		return true
	}
	if p.inConstr && (ch == '=' || ch == '!' || ch == '>' || ch == '~' || ch == '<') {
		// Note: inside constraints, '<' starts an anagram only at term start or when balanced;
		// after at least one item, '<' followed by space/var/op is the comparison operator!
		if ch == '<' {
			return true
		}
		return true
	}
	return false
}

func (p *parser) parseConcatExpr() (Expr, error) {
	if !p.inQuote {
		p.skipSpaces()
	}
	start := p.pos
	var items []Expr

	for !p.eof() {
		// Inside constraints, spaces terminate a ConcatExpr before operators like '<', '=', '!='.
		if p.inConstr && !p.inQuote && !p.inAnag && (p.peek() == ' ' || p.peek() == '\t') {
			save := p.pos
			p.skipSpaces()
			if p.eof() || p.peek() == ',' || p.peek() == ';' || p.peek() == ')' ||
				p.peek() == '=' || p.peek() == '!' || p.peek() == '<' || p.peek() == '>' || p.peek() == '~' {
				p.pos = save
				break
			}
			// Otherwise ignore spacing between juxtaposed atoms inside constraints (e.g. `<X Y>`).
		}

		// Outside quotes, spaces before binary/closing delimiters end the concat cleanly.
		if !p.inQuote && (p.peek() == ' ' || p.peek() == '\t') {
			save := p.pos
			p.skipSpaces()
			if p.stopConcat() {
				p.pos = save
				break
			}
			if p.inAnag {
				// Spaces inside <...> are ignored visual separators (e.g. <p X> or <X - .>).
				continue
			}
			// Spaces between tokens outside quotes are visual separators inside patterns like `X .? ~X`.
			continue
		}

		if len(items) > 0 && p.stopConcat() {
			break
		}
		if len(items) == 0 && p.stopConcat() {
			// Exception: inside a constraint term, leading '<' starts an anagram expression `<XYZ>`!
			if !(p.inConstr && p.peek() == '<') {
				break
			}
		}

		q, err := p.parseQuantified()
		if err != nil {
			return nil, err
		}
		items = append(items, q)
	}

	if len(items) == 0 {
		if p.peek() == '*' {
			return nil, p.errAt(p.pos, p.pos+1,
				"leading '*' has nothing to repeat",
				"use '.*' for zero or more letters")
		}
		return nil, p.errAt(start, p.pos+1, "expected pattern expression", "")
	}
	if len(items) == 1 {
		return items[0], nil
	}
	return &ConcatExpr{Items: items, Span: p.eq.span(start, p.pos)}, nil
}

func (p *parser) parseQuantified() (Expr, error) {
	start := p.pos
	atom, err := p.parsePrefixAtom()
	if err != nil {
		return nil, err
	}

	if p.eof() {
		return atom, nil
	}
	switch p.peek() {
	case '*':
		p.pos++
		return &RepeatExpr{Inner: atom, Min: 0, Max: -1, Span: p.eq.span(start, p.pos)}, nil
	case '+':
		if p.inAnag {
			// '+' inside <...> is the multiset addition separator, not postfix repeat unless in (...).
			return atom, nil
		}
		p.pos++
		return &RepeatExpr{Inner: atom, Min: 1, Max: -1, Span: p.eq.span(start, p.pos)}, nil
	case '?':
		p.pos++
		return &RepeatExpr{Inner: atom, Min: 0, Max: 1, Span: p.eq.span(start, p.pos)}, nil
	case '{':
		minV, maxV, err := p.parseBraceQuantifier()
		if err != nil {
			return nil, err
		}
		return &RepeatExpr{Inner: atom, Min: minV, Max: maxV, Span: p.eq.span(start, p.pos)}, nil
	default:
		return atom, nil
	}
}

func (p *parser) parseBraceQuantifier() (int, int, error) {
	start := p.pos
	p.pos++ // consume '{'
	p.skipSpaces()
	minV, ok := p.readInt()
	if !ok {
		return 0, 0, p.errAt(start, p.pos+1, "expected integer inside '{...}' quantifier", "")
	}
	maxV := minV
	p.skipSpaces()
	if p.peek() == ',' {
		p.pos++
		p.skipSpaces()
		if p.peek() == '}' {
			maxV = -1
		} else {
			v, ok2 := p.readInt()
			if !ok2 {
				return 0, 0, p.errAt(start, p.pos+1, "expected upper bound or '}' after ',' in quantifier", "")
			}
			maxV = v
		}
	}
	p.skipSpaces()
	if p.peek() != '}' {
		return 0, 0, p.errAt(start, p.pos+1, "unclosed '{' quantifier", "close with '}'")
	}
	p.pos++
	if maxV != -1 && maxV < minV {
		return 0, 0, p.errAt(start, p.pos, fmt.Sprintf("quantifier max %d < min %d", maxV, minV), "")
	}
	if minV > alphabet.MaxWordLength || (maxV > alphabet.MaxWordLength) {
		return 0, 0, p.errAt(start, p.pos, fmt.Sprintf("quantifier bound exceeds maximum word length %d", alphabet.MaxWordLength), "")
	}
	return minV, maxV, nil
}

func (p *parser) readInt() (int, bool) {
	start := p.pos
	for !p.eof() && p.peek() >= '0' && p.peek() <= '9' {
		p.pos++
	}
	if p.pos == start {
		return 0, false
	}
	v, err := strconv.Atoi(p.s[start:p.pos])
	if err != nil {
		return 0, false
	}
	return v, true
}

func (p *parser) parsePrefixAtom() (Expr, error) {
	start := p.pos
	if p.peek() == '~' {
		p.pos++
		inner, err := p.parsePrefixAtom()
		if err != nil {
			return nil, err
		}
		return &ReverseExpr{Inner: inner, Span: p.eq.span(start, p.pos)}, nil
	}
	return p.parseAtom()
}

func (p *parser) parseAtom() (Expr, error) {
	start := p.pos
	if p.eof() {
		return nil, p.errAt(start, start, "unexpected end of query", "")
	}
	ch := p.peek()

	switch ch {
	case '*':
		return nil, p.errAt(start, start+1,
			"unexpected '*' with nothing to repeat",
			"use '.*' for zero or more letters")
	case '+', '?', '{':
		return nil, p.errAt(start, start+1, fmt.Sprintf("quantifier %q has nothing to repeat", ch), "")
	case '.':
		p.pos++
		return &AnyLetterExpr{Span: p.eq.span(start, p.pos)}, nil
	case '\\':
		return p.parseEscape()
	case '[':
		return p.parseCharClass()
	case '(':
		return p.parseParenOrCapture()
	case '"':
		return p.parsePhraseGroup()
	case '<':
		return p.parseAnagramExpr()
	case '$':
		return p.parseTransformCall()
	case ' ':
		if p.inQuote {
			p.pos++
			return &LiteralExpr{IsPunct: true, Punct: ' ', Span: p.eq.span(start, p.pos)}, nil
		}
		return nil, p.errAt(start, start+1, "unexpected space", "")
	case '-':
		if p.inQuote {
			// Inside "...", '-' means optional space (' '?), matching Nutrimatic.
			p.pos++
			sp := &LiteralExpr{IsPunct: true, Punct: ' ', Span: p.eq.span(start, p.pos)}
			return &RepeatExpr{Inner: sp, Min: 0, Max: 1, Span: sp.Span}, nil
		}
		p.pos++
		return &LiteralExpr{IsPunct: true, Punct: '-', Span: p.eq.span(start, p.pos)}, nil
	case '\'':
		p.pos++
		return &LiteralExpr{IsPunct: true, Punct: '\'', Span: p.eq.span(start, p.pos)}, nil
	}

	if ch >= '0' && ch <= '9' {
		p.pos++
		return &VarRefExpr{Name: ch, IsDigit: true, Span: p.eq.span(start, p.pos)}, nil
	}
	if ch >= 'A' && ch <= 'Z' {
		p.pos++
		return &VarRefExpr{Name: ch, IsDigit: false, Span: p.eq.span(start, p.pos)}, nil
	}
	if ch >= 'a' && ch <= 'z' {
		p.pos++
		return &LiteralExpr{Canon: ch - 'a', Span: p.eq.span(start, p.pos)}, nil
	}

	r, size := utf8.DecodeRuneInString(p.s[p.pos:])
	if idx, ok := alphabet.FoldRune(r); ok {
		p.pos += size
		return &LiteralExpr{Canon: idx, Span: p.eq.span(start, p.pos)}, nil
	}
	return nil, p.errAt(start, start+size, fmt.Sprintf("unexpected token %q", r), "")
}

func (p *parser) parseEscape() (Expr, error) {
	start := p.pos
	p.pos++ // consume '\'
	if p.eof() {
		return nil, p.errAt(start, p.pos, "trailing '\\' escape", "follow '\\' with the literal character to match")
	}
	r, size := utf8.DecodeRuneInString(p.s[p.pos:])
	p.pos += size
	if idx, ok := alphabet.FoldRune(r); ok {
		return &LiteralExpr{
			Canon:     idx,
			ExactRune: r,
			Exact:     true,
			Span:      p.eq.span(start, p.pos),
		}, nil
	}
	return &LiteralExpr{
		IsPunct: true,
		Punct:   r,
		Exact:   true,
		Span:    p.eq.span(start, p.pos),
	}, nil
}

func (p *parser) parseCharClass() (Expr, error) {
	start := p.pos
	p.pos++ // consume '['
	negated := false
	if p.peek() == '^' {
		negated = true
		p.pos++
	}
	var mask uint32
	count := 0
	var lastIdx byte
	hasLast := false

	for !p.eof() && p.peek() != ']' {
		ch := p.peek()
		if ch == '-' && hasLast && p.pos+1 < len(p.s) && p.s[p.pos+1] != ']' {
			p.pos++ // consume '-'
			r2, sz2 := utf8.DecodeRuneInString(p.s[p.pos:])
			endIdx, ok := alphabet.FoldRune(r2)
			if !ok {
				return nil, p.errAt(p.pos, p.pos+sz2, fmt.Sprintf("invalid range endpoint %q inside character class", r2), "")
			}
			p.pos += sz2
			if endIdx < lastIdx {
				return nil, p.errAt(start, p.pos, "character range out of order", "")
			}
			for c := lastIdx; c <= endIdx; c++ {
				mask |= 1 << c
			}
			hasLast = false
			count++
			continue
		}

		r, sz := utf8.DecodeRuneInString(p.s[p.pos:])
		idx, ok := alphabet.FoldRune(r)
		if !ok {
			return nil, p.errAt(p.pos, p.pos+sz, fmt.Sprintf("character class may only contain letters (found %q)", r), "")
		}
		p.pos += sz
		mask |= 1 << idx
		lastIdx = idx
		hasLast = true
		count++
	}

	if p.eof() || p.peek() != ']' {
		return nil, p.errAt(start, p.pos, "unclosed '[' character class", "close with ']'")
	}
	p.pos++ // consume ']'
	if count == 0 {
		return nil, p.errAt(start, p.pos, "character class cannot be empty", "")
	}
	if negated {
		mask = (^mask) & allAlphaMask
		if mask == 0 {
			return nil, p.errAt(start, p.pos, "negated character class excludes every letter", "")
		}
	}
	return &CharClassExpr{Mask: mask, Negated: negated, Span: p.eq.span(start, p.pos)}, nil
}

func (p *parser) parseParenOrCapture() (Expr, error) {
	start := p.pos
	p.pos++ // consume '('
	savedAnag := p.inAnag
	savedConstr := p.inConstr
	p.inAnag = false
	p.inConstr = false
	defer func() {
		p.inAnag = savedAnag
		p.inConstr = savedConstr
	}()

	p.skipSpaces()
	if bv := p.tryReadSlotBindVar(); bv != 0 {
		p.skipSpaces()
		inner, err := p.parseOrExpr()
		if err != nil {
			return nil, err
		}
		p.skipSpaces()
		if p.peek() != ')' {
			return nil, p.errAt(start, p.pos, "unclosed '(' capture group", "close with ')'")
		}
		p.pos++
		return &CaptureExpr{Name: bv, Inner: inner, Span: p.eq.span(start, p.pos)}, nil
	}

	inner, err := p.parseOrExpr()
	if err != nil {
		return nil, err
	}
	p.skipSpaces()
	if p.peek() != ')' {
		return nil, p.errAt(start, p.pos, "unclosed '(' group", "close with ')'")
	}
	p.pos++
	return &GroupExpr{Inner: inner, Span: p.eq.span(start, p.pos)}, nil
}

func (p *parser) parsePhraseGroup() (Expr, error) {
	start := p.pos
	if p.inQuote {
		return nil, p.errAt(start, start+1, "nested quotes are not allowed", "")
	}
	p.pos++ // consume '"'
	savedQuote := p.inQuote
	p.inQuote = true
	inner, err := p.parseOrExpr()
	p.inQuote = savedQuote
	if err != nil {
		return nil, err
	}
	if p.peek() != '"' {
		return nil, p.errAt(start, p.pos, "unclosed '\"' phrase group", "close with '\"'")
	}
	p.pos++
	return &PhraseGroupExpr{Inner: inner, Span: p.eq.span(start, p.pos)}, nil
}

func (p *parser) parseAnagramExpr() (Expr, error) {
	start := p.pos
	p.pos++ // consume '<'
	savedAnag := p.inAnag
	savedConstr := p.inConstr
	p.inAnag = true
	p.inConstr = false
	defer func() {
		p.inAnag = savedAnag
		p.inConstr = savedConstr
	}()

	p.skipSpaces()
	if p.peek() == '>' {
		return nil, p.errAt(start, p.pos+1, "anagram '<>' cannot be empty", "")
	}

	first, err := p.parseConcatExpr()
	if err != nil {
		return nil, err
	}
	adds := []Expr{first}
	var subs []Expr

	for {
		p.skipSpaces()
		ch := p.peek()
		if ch == '+' || ch == '-' {
			p.pos++
			p.skipSpaces()
			term, err := p.parseConcatExpr()
			if err != nil {
				return nil, err
			}
			if ch == '+' {
				adds = append(adds, term)
			} else {
				subs = append(subs, term)
			}
			continue
		}
		break
	}

	p.skipSpaces()
	if p.peek() != '>' {
		return nil, p.errAt(start, p.pos, "unclosed '<' anagram expression", "close with '>'")
	}
	p.pos++
	return &AnagramExpr{Add: adds, Sub: subs, Span: p.eq.span(start, p.pos)}, nil
}

func (p *parser) parseTransformCall() (Expr, error) {
	start := p.pos
	p.pos++ // consume '$'
	nameStart := p.pos
	for !p.eof() && ((p.peek() >= 'a' && p.peek() <= 'z') || (p.peek() >= 'A' && p.peek() <= 'Z') || (p.peek() >= '0' && p.peek() <= '9') || p.peek() == '_') {
		p.pos++
	}
	if p.pos == nameStart {
		return nil, p.errAt(start, p.pos+1, "expected transform name after '$'", "e.g. $bank(X), $rot(X), $phrase(...)")
	}
	name := strings.ToLower(p.s[nameStart:p.pos])
	p.skipSpaces()
	if p.peek() != '(' {
		return nil, p.errAt(start, p.pos+1, fmt.Sprintf("expected '(' after transform $%s", name), "")
	}
	p.pos++ // consume '('

	savedAnag := p.inAnag
	savedConstr := p.inConstr
	p.inAnag = false
	p.inConstr = false
	defer func() {
		p.inAnag = savedAnag
		p.inConstr = savedConstr
	}()

	var args []TransformArg
	p.skipSpaces()
	if p.peek() != ')' {
		for {
			p.skipSpaces()
			argStart := p.pos
			arg, err := p.parseTransformArg()
			if err != nil {
				return nil, err
			}
			arg.Span = p.eq.span(argStart, p.pos)
			args = append(args, arg)
			p.skipSpaces()
			if p.peek() == ',' {
				p.pos++
				continue
			}
			break
		}
	}
	if p.peek() != ')' {
		return nil, p.errAt(start, p.pos, fmt.Sprintf("unclosed '(' in $%s(...)", name), "close with ')'")
	}
	p.pos++
	return &TransformExpr{Name: name, Args: args, Span: p.eq.span(start, p.pos)}, nil
}

func (p *parser) parseTransformArg() (TransformArg, error) {
	// Check for integer or integer range (e.g. `7` or `1..25`) strictly followed by ',' or ')'.
	save := p.pos
	if v1, ok := p.readInt(); ok {
		p.skipSpaces()
		if p.pos+1 < len(p.s) && p.s[p.pos] == '.' && p.s[p.pos+1] == '.' {
			p.pos += 2
			p.skipSpaces()
			if v2, ok2 := p.readInt(); ok2 {
				p.skipSpaces()
				if p.peek() == ',' || p.peek() == ')' {
					return TransformArg{IsRange: true, RangeMin: v1, RangeMax: v2}, nil
				}
			}
		} else if p.peek() == ',' || p.peek() == ')' {
			return TransformArg{IsInt: true, IntVal: v1}, nil
		}
	}
	p.pos = save
	expr, err := p.parseOrExpr()
	if err != nil {
		return TransformArg{}, err
	}
	return TransformArg{Expr: expr}, nil
}

// --- Side Constraint Parsing ---

func (p *parser) parseConstraint() (Constraint, error) {
	p.skipSpaces()
	start := p.pos

	if p.peek() == '!' {
		p.pos++
		p.skipSpaces()
		if p.peek() == '(' {
			p.pos++
			inner, err := p.parseConstraint()
			if err != nil {
				return nil, err
			}
			p.skipSpaces()
			if p.peek() != ')' {
				return nil, p.errAt(start, p.pos, "unclosed '!(' constraint", "")
			}
			p.pos++
			return &NotConstraint{Inner: inner, Span: p.eq.span(start, p.pos)}, nil
		}
		return nil, p.errAt(start, p.pos, "expected '(' after '!' in constraint", "")
	}

	if strings.HasPrefix(p.s[p.pos:], "distinct") && p.pos+8 < len(p.s) {
		save := p.pos
		p.pos += 8
		p.skipSpaces()
		if p.peek() == '(' {
			p.pos++
			var vars []byte
			for {
				p.skipSpaces()
				b := p.peek()
				if !((b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')) {
					return nil, p.errAt(p.pos, p.pos+1, "expected variable name inside distinct(...)", "")
				}
				vars = append(vars, b)
				p.pos++
				p.skipSpaces()
				if p.peek() == ',' {
					p.pos++
					continue
				}
				break
			}
			if p.peek() != ')' {
				return nil, p.errAt(start, p.pos, "unclosed distinct(...) constraint", "")
			}
			p.pos++
			return &DistinctConstraint{Vars: vars, Span: p.eq.span(start, p.pos)}, nil
		}
		p.pos = save
	}

	left, err := p.parseConstraintTerm()
	if err != nil {
		return nil, err
	}
	p.skipSpaces()
	op, err := p.parseCompareOp()
	if err != nil {
		return nil, err
	}
	p.skipSpaces()
	right, err := p.parseConstraintTerm()
	if err != nil {
		return nil, err
	}
	return &CompareConstraint{
		Op:    op,
		Left:  left,
		Right: right,
		Span:  p.eq.span(start, p.pos),
	}, nil
}

func (p *parser) parseCompareOp() (CompareOp, error) {
	start := p.pos
	if p.eof() {
		return 0, p.errAt(start, start, "expected comparison operator (=, !=, <, <=, >, >=, ~)", "")
	}
	switch p.peek() {
	case '=':
		p.pos++
		if p.peek() == '=' {
			p.pos++
		}
		return CmpEq, nil
	case '!':
		if p.pos+1 < len(p.s) && p.s[p.pos+1] == '=' {
			p.pos += 2
			return CmpNeq, nil
		}
	case '<':
		p.pos++
		if p.peek() == '=' {
			p.pos++
			return CmpLte, nil
		}
		return CmpLt, nil
	case '>':
		p.pos++
		if p.peek() == '=' {
			p.pos++
			return CmpGte, nil
		}
		return CmpGt, nil
	case '~':
		p.pos++
		return CmpMatch, nil
	}
	return 0, p.errAt(start, start+1, fmt.Sprintf("expected comparison operator, found %q", p.peek()), "")
}

func (p *parser) parseConstraintTerm() (ConstraintTerm, error) {
	p.skipSpaces()
	start := p.pos

	// Try `len(Var) [+/- Int]`.
	if strings.HasPrefix(p.s[p.pos:], "len") {
		save := p.pos
		p.pos += 3
		p.skipSpaces()
		if p.peek() == '(' {
			p.pos++
			p.skipSpaces()
			v := p.peek()
			if !((v >= 'A' && v <= 'Z') || (v >= '0' && v <= '9')) {
				return nil, p.errAt(p.pos, p.pos+1, "expected variable inside len(...)", "")
			}
			p.pos++
			p.skipSpaces()
			if p.peek() != ')' {
				return nil, p.errAt(start, p.pos, "unclosed len(...)", "")
			}
			p.pos++
			offset := 0
			saveOff := p.pos
			p.skipSpaces()
			if p.peek() == '+' || p.peek() == '-' {
				sign := 1
				if p.peek() == '-' {
					sign = -1
				}
				p.pos++
				p.skipSpaces()
				if n, ok := p.readInt(); ok {
					offset = sign * n
				} else {
					p.pos = saveOff
				}
			} else {
				p.pos = saveOff
			}
			return &LenTerm{Var: v, Offset: offset, Span: p.eq.span(start, p.pos)}, nil
		}
		p.pos = save
	}

	// Try pure integer literal (only when followed by constraint delimiter/operator, not a digit var like `1X`).
	save := p.pos
	if n, ok := p.readInt(); ok {
		nextPos := p.pos
		p.skipSpaces()
		if p.eof() || p.peek() == ',' || p.peek() == ')' ||
			p.peek() == '=' || p.peek() == '!' || p.peek() == '<' || p.peek() == '>' {
			p.pos = nextPos
			return &LenTerm{Var: 0, Offset: n, Span: p.eq.span(start, p.pos)}, nil
		}
	}
	p.pos = save

	expr, err := p.parseConcatExpr()
	if err != nil {
		return nil, err
	}
	return &PatternTerm{Expr: expr, Span: p.eq.span(start, p.pos)}, nil
}
