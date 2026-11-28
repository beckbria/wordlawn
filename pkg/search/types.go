// Package search executes single-slot indexed queries, A* multi-word phrase splicing,
// and cost-based relational multi-slot joins over .wld dictionaries.
package search

import (
	"context"
	"fmt"
	"iter"
	"slices"
	"strings"

	"wordlawn/pkg/alphabet"
	"wordlawn/pkg/match"
	"wordlawn/pkg/syntax"
	"wordlawn/pkg/wld"
)

// SortMode controls result ordering.
type SortMode int

const (
	SortFreq SortMode = iota // Joint log-frequency descending (default)
	SortSmartBalance         // Anagram balance letter count ascending, then frequency descending
	SortAlphaAsc             // Canonical alphabetical ascending
	SortAlphaDesc            // Canonical alphabetical descending
	SortLenAsc               // Total canonical length ascending, then alphabetical
	SortLenDesc              // Total canonical length descending, then alphabetical
	SortDict                 // Dictionary/scan order
)

// DictBinding binds an opened .wld dictionary to an optional short alias (e.g. "core", "states").
type DictBinding struct {
	Alias string
	Name  string
	Dict  *wld.Dictionary
}

// Request describes a single-word, phrase, or multi-slot relational search.
type Request struct {
	Query                string
	Dictionaries         []DictBinding
	PhraseMode           bool                // When true, wraps single-slot queries in $phrase(...)
	MinLength            int                 // Optional override (default 1)
	MaxLength            int                 // Optional override (default 64)
	EntryFilter          alphabet.EntryFlags // Default: Lower|Capitalized|Punct (Phrase added if explicit space)
	ExclusiveDigitVars   bool
	ShowBalances         bool
	Sort                 SortMode
	Limit                int // Maximum results to return (0 = default cap or unlimited for single-slot)
	MaxPhraseNodes       int // A* node expansion budget for $phrase (default 250,000)
	AtMacro              string
	HashMacro            string
	DisableDefaultMacros bool
}

// MatchedWord represents one matched slot entry within a ResultTuple.
type MatchedWord struct {
	Word          string     `json:"word"`
	Annotation    string     `json:"annotation,omitempty"`
	DictName      string     `json:"dictName"`
	DictIndex     int        `json:"dictIndex"`
	WordID        wld.WordID `json:"wordId"`
	LogFreq       uint16     `json:"logFreq"`
	CanonLen      int        `json:"canonLen"`
	HasDefinition bool       `json:"hasDefinition"`
}

// ResultTuple is one emitted match (1 slot for single-word/phrase queries, k slots for relational queries).
type ResultTuple struct {
	Slots          []MatchedWord      `json:"slots"`
	Bindings       []match.VarBinding `json:"bindings,omitempty"`
	Balance        string             `json:"balance,omitempty"`
	BalanceLetters int                `json:"balanceLetters,omitempty"`
	JointScore     uint32             `json:"jointScore"`
}

// Progress reports incremental scan counters for streaming UIs.
type Progress struct {
	WordsScanned uint64 `json:"wordsScanned"`
	TotalFound   int    `json:"totalFound"`
}

// Batch delivers a chunk of streamed results.
type Batch struct {
	Results  []ResultTuple
	Progress Progress
}

// Summary holds the consolidated output of Engine.Search.
type Summary struct {
	Results      []ResultTuple
	PlanExplain  string
	WordsScanned uint64
	Truncated    bool
}

// Engine executes single-slot, phrase, and multi-slot queries.
// Engine is stateless and safe for concurrent use by multiple goroutines.
type Engine struct {
	// multiSlotExec is wired by join.go (Commit 9) to execute k >= 2 relational queries.
	multiSlotExec func(ctx context.Context, rq *syntax.ResolvedQuery, req Request, yield func(ResultTuple) bool, scanned *uint64) (string, error)
}

var defaultMultiSlotExec func(ctx context.Context, rq *syntax.ResolvedQuery, req Request, yield func(ResultTuple) bool, scanned *uint64) (string, error)

// NewEngine creates a stateless search Engine.
func NewEngine() *Engine {
	return &Engine{multiSlotExec: defaultMultiSlotExec}
}

const (
	defaultEntryFilter   = alphabet.FlagLower | alphabet.FlagCapitalized | alphabet.FlagPunct
	defaultPhraseNodes   = 250_000
	streamBatchChunkSize = 512
)

func normalizeRequest(req Request) Request {
	if req.MinLength <= 0 {
		req.MinLength = 1
	}
	if req.MaxLength <= 0 || req.MaxLength > alphabet.MaxWordLength {
		req.MaxLength = alphabet.MaxWordLength
	}
	if req.EntryFilter == 0 {
		req.EntryFilter = defaultEntryFilter
	}
	if req.MaxPhraseNodes <= 0 {
		req.MaxPhraseNodes = defaultPhraseNodes
	}
	return req
}

func resolveSlotDicts(alias string, bindings []DictBinding) ([]DictBinding, error) {
	if alias == "" {
		out := make([]DictBinding, 0, len(bindings))
		for _, b := range bindings {
			if b.Dict != nil {
				out = append(out, b)
			}
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("search: no dictionaries configured")
		}
		return out, nil
	}
	var out []DictBinding
	for _, b := range bindings {
		if b.Dict == nil {
			continue
		}
		if strings.EqualFold(b.Alias, alias) || strings.EqualFold(b.Name, alias) {
			out = append(out, b)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("search: unknown dictionary alias %q", alias)
	}
	return out, nil
}

func (e *Engine) parseRequest(req Request) (*syntax.ResolvedQuery, error) {
	pOpts := syntax.ParseOptions{
		AtMacro:              req.AtMacro,
		HashMacro:            req.HashMacro,
		DisableDefaultMacros: req.DisableDefaultMacros,
	}
	raw := req.Query
	rq, err := syntax.ParseAndAnalyze(raw, pOpts, syntax.AnalyzeOptions{
		MinLength: req.MinLength,
		MaxLength: req.MaxLength,
	})
	if err != nil {
		return nil, err
	}
	if req.PhraseMode && len(rq.Slots) == 1 && !rq.Slots[0].HasPhraseTransform {
		wrapped := "$phrase(" + strings.TrimSpace(raw) + ")"
		if rq2, err2 := syntax.ParseAndAnalyze(wrapped, pOpts, syntax.AnalyzeOptions{
			MinLength: req.MinLength,
			MaxLength: req.MaxLength,
		}); err2 == nil {
			rq = rq2
		}
	}
	return rq, nil
}

// Search executes req to completion and returns sorted, limit-capped results.
func (e *Engine) Search(ctx context.Context, req Request) (*Summary, error) {
	req = normalizeRequest(req)
	rq, err := e.parseRequest(req)
	if err != nil {
		return nil, err
	}

	sum := &Summary{}
	var scanned uint64

	emit := func(rt ResultTuple) bool {
		if ctx.Err() != nil {
			return false
		}
		sum.Results = append(sum.Results, rt)
		// When preserving scan/phrase order with a Limit, halt early once Limit is reached.
		if req.Limit > 0 && (req.Sort == SortDict || (len(rq.Slots) == 1 && rq.Slots[0].HasPhraseTransform)) && len(sum.Results) >= req.Limit {
			sum.Truncated = true
			return false
		}
		return true
	}

	if len(rq.Slots) == 1 && len(rq.Query.Constraints) == 0 {
		planDesc, err := e.execSingleSlot(ctx, rq, req, emit, &scanned)
		if err != nil {
			return nil, err
		}
		sum.PlanExplain = planDesc
	} else {
		if e.multiSlotExec == nil {
			return nil, fmt.Errorf("search: multi-slot relational execution not initialized")
		}
		planDesc, err := e.multiSlotExec(ctx, rq, req, emit, &scanned)
		if err != nil {
			return nil, err
		}
		sum.PlanExplain = planDesc
	}

	sum.WordsScanned = scanned
	if req.Sort != SortDict && !(len(rq.Slots) == 1 && rq.Slots[0].HasPhraseTransform && req.Sort == SortFreq) {
		SortResults(sum.Results, req.Sort)
	}
	if req.Limit > 0 && len(sum.Results) > req.Limit {
		sum.Results = slices.Clone(sum.Results[:req.Limit])
		sum.Truncated = true
	}
	if sum.Results == nil {
		sum.Results = []ResultTuple{}
	}
	return sum, nil
}

// SearchStream streams ResultTuple batches as they are discovered, halting on ctx cancellation.
func (e *Engine) SearchStream(ctx context.Context, req Request) iter.Seq2[Batch, error] {
	req = normalizeRequest(req)
	return func(yield func(Batch, error) bool) {
		rq, err := e.parseRequest(req)
		if err != nil {
			yield(Batch{}, err)
			return
		}
		var scanned uint64
		total := 0
		buf := make([]ResultTuple, 0, streamBatchChunkSize)
		stopped := false

		flush := func() bool {
			if len(buf) == 0 {
				return true
			}
			b := Batch{
				Results:  slices.Clone(buf),
				Progress: Progress{WordsScanned: scanned, TotalFound: total},
			}
			buf = buf[:0]
			if !yield(b, nil) {
				stopped = true
				return false
			}
			return true
		}

		emit := func(rt ResultTuple) bool {
			if stopped || ctx.Err() != nil {
				return false
			}
			buf = append(buf, rt)
			total++
			if req.Limit > 0 && total >= req.Limit {
				_ = flush()
				stopped = true
				return false
			}
			if len(buf) >= streamBatchChunkSize {
				return flush()
			}
			return true
		}

		if len(rq.Slots) == 1 && len(rq.Query.Constraints) == 0 {
			_, err = e.execSingleSlot(ctx, rq, req, emit, &scanned)
		} else if e.multiSlotExec != nil {
			_, err = e.multiSlotExec(ctx, rq, req, emit, &scanned)
		} else {
			err = fmt.Errorf("search: multi-slot relational execution not initialized")
		}
		if err != nil && ctx.Err() == nil {
			yield(Batch{}, err)
			return
		}
		if !stopped && ctx.Err() == nil {
			_ = flush()
		}
	}
}

// SortResults orders results in place according to mode.
func SortResults(results []ResultTuple, mode SortMode) {
	if len(results) <= 1 || mode == SortDict {
		return
	}
	slices.SortStableFunc(results, func(a, b ResultTuple) int {
		switch mode {
		case SortFreq:
			if a.JointScore != b.JointScore {
				if a.JointScore > b.JointScore {
					return -1
				}
				return 1
			}
			return compareTupleAlpha(a, b)
		case SortSmartBalance:
			if a.BalanceLetters != b.BalanceLetters {
				if a.BalanceLetters < b.BalanceLetters {
					return -1
				}
				return 1
			}
			if a.JointScore != b.JointScore {
				if a.JointScore > b.JointScore {
					return -1
				}
				return 1
			}
			return compareTupleAlpha(a, b)
		case SortAlphaAsc:
			return compareTupleAlpha(a, b)
		case SortAlphaDesc:
			return compareTupleAlpha(b, a)
		case SortLenAsc:
			la, lb := tupleTotalLen(a), tupleTotalLen(b)
			if la != lb {
				if la < lb {
					return -1
				}
				return 1
			}
			return compareTupleAlpha(a, b)
		case SortLenDesc:
			la, lb := tupleTotalLen(a), tupleTotalLen(b)
			if la != lb {
				if la > lb {
					return -1
				}
				return 1
			}
			return compareTupleAlpha(a, b)
		default:
			return 0
		}
	})
}

func tupleTotalLen(r ResultTuple) int {
	total := 0
	for _, s := range r.Slots {
		total += s.CanonLen
	}
	return total
}

func compareTupleAlpha(a, b ResultTuple) int {
	n := min(len(a.Slots), len(b.Slots))
	for i := 0; i < n; i++ {
		if c := strings.Compare(strings.ToLower(a.Slots[i].Word), strings.ToLower(b.Slots[i].Word)); c != 0 {
			return c
		}
	}
	if len(a.Slots) < len(b.Slots) {
		return -1
	}
	if len(a.Slots) > len(b.Slots) {
		return 1
	}
	return 0
}
