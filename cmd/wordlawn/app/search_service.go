package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"wordlawn/pkg/alphabet"
	"wordlawn/pkg/search"
	"wordlawn/pkg/syntax"
)

// ValidateRequest carries live pattern-bar parameters for instant syntax & plan validation.
type ValidateRequest struct {
	Query      string `json:"query"`
	PhraseMode bool   `json:"phraseMode"`
	MinLength  int    `json:"minLength"`
	MaxLength  int    `json:"maxLength"`
	AtMacro    string `json:"atMacro"`
	HashMacro  string `json:"hashMacro"`
}

// VarSummary summarizes one unified variable's inferred length interval for UI badges.
type VarSummary struct {
	Name   string `json:"name"`
	MinLen int    `json:"minLen"`
	MaxLen int    `json:"maxLen"`
}

// ValidationResult describes syntax validity, error highlight spans, and the compiled query plan.
type ValidationResult struct {
	Valid       bool         `json:"valid"`
	Message     string       `json:"message"`
	Hint        string       `json:"hint,omitempty"`
	ErrorStart  int          `json:"errorStart"`
	ErrorEnd    int          `json:"errorEnd"`
	SlotCount   int          `json:"slotCount"`
	IsMultiSlot bool         `json:"isMultiSlot"`
	PlanExplain string       `json:"planExplain,omitempty"`
	Vars        []VarSummary `json:"vars,omitempty"`
}

// SearchRequest represents a GUI search invocation from Svelte 5.
type SearchRequest struct {
	SearchID           uint64   `json:"searchId,omitempty"`
	Query              string   `json:"query"`
	PhraseMode         bool     `json:"phraseMode"`
	MinLength          int      `json:"minLength"`
	MaxLength          int      `json:"maxLength"`
	AtMacro            string   `json:"atMacro"`
	HashMacro          string   `json:"hashMacro"`
	ExclusiveDigitVars bool     `json:"exclusiveDigitVars"`
	ShowBalances       bool     `json:"showBalances"`
	EntryCategories    []string `json:"entryCategories"` // ["lowercase", "capitalized", "punctuated", "phrase"]
	SortMode           string   `json:"sortMode"`        // "freq", "smart", "alpha", "alpha-desc", "len", "len-desc", "dict"
	Limit              int      `json:"limit"`
}

// SearchBatchEvent is emitted on "search:batch".
type SearchBatchEvent struct {
	SearchID uint64               `json:"searchId"`
	Results  []search.ResultTuple `json:"results"`
	Progress search.Progress      `json:"progress"`
}

// SearchCompleteEvent is emitted on "search:complete".
type SearchCompleteEvent struct {
	SearchID     uint64           `json:"searchId"`
	TotalMatches int              `json:"totalMatches"`
	WordsScanned uint64           `json:"wordsScanned"`
	ElapsedMs    float64          `json:"elapsedMs"`
	PlanExplain  string           `json:"planExplain"`
	IsMultiSlot  bool             `json:"isMultiSlot"`
	ActiveDicts  []DictionaryInfo `json:"activeDicts"`
}

// SearchErrorEvent is emitted on "search:error".
type SearchErrorEvent struct {
	SearchID uint64 `json:"searchId"`
	Message  string `json:"message"`
}

// SearchCancelledEvent is emitted on "search:cancelled".
type SearchCancelledEvent struct {
	SearchID uint64 `json:"searchId"`
}

// SearchService coordinates live validation, per-searchId cancellable streaming search, and plan inspection.
type SearchService struct {
	state  *State
	eng    *search.Engine
	seq    atomic.Uint64
	mu     sync.Mutex
	active map[uint64]context.CancelFunc
	wg     sync.WaitGroup
}

// ShutdownSearch cancels all active searches and waits for worker goroutines to exit.
// Package-level function so Wails v3 does not bind it as a WebView RPC.
func ShutdownSearch(ss *SearchService) {
	if ss == nil {
		return
	}
	ss.cancelAll(false)
	ss.wg.Wait()
}

// NewSearchService creates a SearchService backed by state.
func NewSearchService(state *State) *SearchService {
	return &SearchService{
		state:  state,
		eng:    search.NewEngine(),
		active: make(map[uint64]context.CancelFunc),
	}
}

// ValidateQuery parses, analyzes, and plans req.Query without executing the search.
func (ss *SearchService) ValidateQuery(req ValidateRequest) ValidationResult {
	activeDicts, _, cfg, release := ss.state.SnapshotSearchDicts()
	defer release()

	atMacro := req.AtMacro
	if atMacro == "" {
		atMacro = cfg.AtMacro
	}
	hashMacro := req.HashMacro
	if hashMacro == "" {
		hashMacro = cfg.HashMacro
	}
	if strings.TrimSpace(req.Query) == "" {
		return ValidationResult{Valid: false, Message: "Enter a pattern or relational query"}
	}

	rq, err := syntax.ParseAndAnalyze(req.Query, syntax.ParseOptions{
		AtMacro:   atMacro,
		HashMacro: hashMacro,
	}, syntax.AnalyzeOptions{
		MinLength: req.MinLength,
		MaxLength: req.MaxLength,
	})
	if err != nil {
		vr := ValidationResult{Valid: false, Message: err.Error()}
		var se *syntax.SyntaxError
		if errors.As(err, &se) {
			vr.Message = se.Message
			vr.Hint = se.Hint
			vr.ErrorStart = se.Span.Start
			vr.ErrorEnd = se.Span.End
		}
		return vr
	}

	vars := make([]VarSummary, 0, len(rq.VarOrder))
	for _, name := range rq.VarOrder {
		v := rq.Vars[name]
		vars = append(vars, VarSummary{
			Name:   string(name),
			MinLen: v.Length.Min,
			MaxLen: v.Length.Max,
		})
	}

	planStr := ""
	if len(activeDicts) > 0 {
		planStr, _ = ss.eng.Explain(search.Request{
			Query:        req.Query,
			Dictionaries: activeDicts,
			PhraseMode:   req.PhraseMode,
			MinLength:    req.MinLength,
			MaxLength:    req.MaxLength,
			AtMacro:      atMacro,
			HashMacro:    hashMacro,
		})
	}

	return ValidationResult{
		Valid:       true,
		Message:     "Query is valid",
		SlotCount:   len(rq.Slots),
		IsMultiSlot: len(rq.Slots) > 1 || len(rq.Query.Constraints) > 0,
		PlanExplain: planStr,
		Vars:        vars,
	}
}

// StartSearch launches an asynchronous search correlated by req.SearchID (or an auto-assigned ID)
// and streams results via search:batch / search:complete / search:error / search:cancelled events.
func (ss *SearchService) StartSearch(req SearchRequest) uint64 {
	id := req.SearchID
	if id == 0 {
		id = ss.seq.Add(1)
	}

	// In single-user desktop mode, supersede previous active searches so stale events stop immediately.
	if !ss.state.RestrictHostIO() {
		ss.cancelAll(false)
	}

	ctx, cancel := context.WithCancel(context.Background())
	ss.mu.Lock()
	ss.active[id] = cancel
	ss.mu.Unlock()

	activeDicts, activeInfos, cfg, release := ss.state.SnapshotSearchDicts()

	ss.wg.Add(1)
	go func() {
		defer ss.wg.Done()
		defer release()
		defer func() {
			ss.mu.Lock()
			delete(ss.active, id)
			ss.mu.Unlock()
		}()

		startTime := time.Now()
		bridge := ss.state.Bridge()

		if len(activeDicts) == 0 {
			bridge.EmitEvent(EventSearchError, SearchErrorEvent{
				SearchID: id,
				Message:  "No enabled .wld dictionaries; add or enable a dictionary first.",
			})
			return
		}

		atMacro := req.AtMacro
		if atMacro == "" {
			atMacro = cfg.AtMacro
		}
		hashMacro := req.HashMacro
		if hashMacro == "" {
			hashMacro = cfg.HashMacro
		}

		sReq := search.Request{
			Query:              req.Query,
			Dictionaries:       activeDicts,
			PhraseMode:         req.PhraseMode,
			MinLength:          req.MinLength,
			MaxLength:          req.MaxLength,
			EntryFilter:        parseEntryCategories(req.EntryCategories),
			ExclusiveDigitVars: req.ExclusiveDigitVars,
			ShowBalances:       req.ShowBalances,
			Sort:               parseGUISortMode(req.SortMode),
			Limit:              req.Limit,
			AtMacro:            atMacro,
			HashMacro:          hashMacro,
		}

		// Parse once to determine single vs multi-slot metadata for the frontend layout.
		isMulti := false
		if rq, err := syntax.ParseAndAnalyze(req.Query, syntax.ParseOptions{AtMacro: atMacro, HashMacro: hashMacro}, syntax.AnalyzeOptions{MinLength: req.MinLength, MaxLength: req.MaxLength}); err == nil {
			isMulti = len(rq.Slots) > 1 || len(rq.Query.Constraints) > 0
		}

		// When global sorting is requested, execute and emit sorted batches; for SortDict/phrase, stream directly.
		if sReq.Sort == search.SortDict || sReq.PhraseMode {
			totalFound := 0
			var scanned uint64
			planStr, _ := ss.eng.Explain(sReq)
			for batch, err := range ss.eng.SearchStream(ctx, sReq) {
				if err != nil {
					if ctx.Err() != nil {
						bridge.EmitEvent(EventSearchCancelled, SearchCancelledEvent{SearchID: id})
						return
					}
					bridge.EmitEvent(EventSearchError, SearchErrorEvent{SearchID: id, Message: err.Error()})
					return
				}
				totalFound += len(batch.Results)
				scanned = batch.Progress.WordsScanned
				bridge.EmitEvent(EventSearchBatch, SearchBatchEvent{
					SearchID: id,
					Results:  batch.Results,
					Progress: batch.Progress,
				})
			}
			if ctx.Err() != nil {
				bridge.EmitEvent(EventSearchCancelled, SearchCancelledEvent{SearchID: id})
				return
			}
			bridge.EmitEvent(EventSearchComplete, SearchCompleteEvent{
				SearchID:     id,
				TotalMatches: totalFound,
				WordsScanned: scanned,
				ElapsedMs:    float64(time.Since(startTime).Microseconds()) / 1000.0,
				PlanExplain:  planStr,
				IsMultiSlot:  isMulti,
				ActiveDicts:  activeInfos,
			})
			return
		}

		sum, err := ss.eng.Search(ctx, sReq)
		if err != nil {
			if ctx.Err() != nil {
				bridge.EmitEvent(EventSearchCancelled, SearchCancelledEvent{SearchID: id})
				return
			}
			bridge.EmitEvent(EventSearchError, SearchErrorEvent{SearchID: id, Message: err.Error()})
			return
		}
		if ctx.Err() != nil {
			bridge.EmitEvent(EventSearchCancelled, SearchCancelledEvent{SearchID: id})
			return
		}

		const chunkSize = 2000
		for off := 0; off < len(sum.Results); off += chunkSize {
			end := min(len(sum.Results), off+chunkSize)
			bridge.EmitEvent(EventSearchBatch, SearchBatchEvent{
				SearchID: id,
				Results:  sum.Results[off:end],
				Progress: search.Progress{WordsScanned: sum.WordsScanned, TotalFound: end},
			})
		}
		bridge.EmitEvent(EventSearchComplete, SearchCompleteEvent{
			SearchID:     id,
			TotalMatches: len(sum.Results),
			WordsScanned: sum.WordsScanned,
			ElapsedMs:    float64(time.Since(startTime).Microseconds()) / 1000.0,
			PlanExplain:  sum.PlanExplain,
			IsMultiSlot:  isMulti,
			ActiveDicts:  activeInfos,
		})
	}()

	return id
}

// CancelSearch cancels the active search matching searchID (or all active searches when searchID == 0).
func (ss *SearchService) CancelSearch(searchID uint64) bool {
	if searchID == 0 {
		return ss.cancelAll(true)
	}
	ss.mu.Lock()
	cancel, ok := ss.active[searchID]
	if ok {
		delete(ss.active, searchID)
	}
	ss.mu.Unlock()
	if ok {
		cancel()
		ss.state.Bridge().EmitEvent(EventSearchCancelled, SearchCancelledEvent{SearchID: searchID})
	}
	return ok
}

func (ss *SearchService) cancelAll(emitEvent bool) bool {
	ss.mu.Lock()
	if len(ss.active) == 0 {
		ss.mu.Unlock()
		return false
	}
	toCancel := ss.active
	ss.active = make(map[uint64]context.CancelFunc)
	ss.mu.Unlock()

	for id, cancel := range toCancel {
		cancel()
		if emitEvent {
			ss.state.Bridge().EmitEvent(EventSearchCancelled, SearchCancelledEvent{SearchID: id})
		}
	}
	return true
}

func parseEntryCategories(cats []string) alphabet.EntryFlags {
	if len(cats) == 0 {
		return alphabet.FlagLower | alphabet.FlagCapitalized | alphabet.FlagPunct
	}
	var f alphabet.EntryFlags
	for _, c := range cats {
		switch strings.ToLower(strings.TrimSpace(c)) {
		case "lowercase":
			f |= alphabet.FlagLower
		case "capitalized":
			f |= alphabet.FlagCapitalized
		case "punctuated":
			f |= alphabet.FlagPunct
		case "phrase":
			f |= alphabet.FlagPhrase
		}
	}
	return f
}

func parseGUISortMode(s string) search.SortMode {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "smart":
		return search.SortSmartBalance
	case "alpha":
		return search.SortAlphaAsc
	case "alpha-desc":
		return search.SortAlphaDesc
	case "len":
		return search.SortLenAsc
	case "len-desc":
		return search.SortLenDesc
	case "dict":
		return search.SortDict
	default:
		return search.SortFreq
	}
}
