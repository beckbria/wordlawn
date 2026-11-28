package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"wordlawn/pkg/alphabet"
	"wordlawn/pkg/lookup"
	"wordlawn/pkg/wld"
)

type lookupWebProvider = lookup.WebProvider

// WordListRequest paginates entries of a registered dictionary for the Word List modal.
type WordListRequest struct {
	DictID string `json:"dictId"`
	Prefix string `json:"prefix"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

// WordListPage returns a slice of entries from a dictionary.
type WordListPage struct {
	DictName string   `json:"dictName"`
	Total    int      `json:"total"`
	Offset   int      `json:"offset"`
	Words    []string `json:"words"`
}

// DictionaryService manages registered .wld dictionaries for the GUI.
type DictionaryService struct {
	state *State
}

// NewDictionaryService creates a DictionaryService backed by state.
func NewDictionaryService(state *State) *DictionaryService {
	return &DictionaryService{state: state}
}

// ListDictionaries returns metadata for all registered dictionaries in priority order.
func (ds *DictionaryService) ListDictionaries() []DictionaryInfo {
	ds.state.mu.RLock()
	defer ds.state.mu.RUnlock()
	return ds.state.listDictInfosLocked()
}

// SetEnabled toggles whether dictionary id participates in searches.
func (ds *DictionaryService) SetEnabled(id string, enabled bool) ([]DictionaryInfo, error) {
	ds.state.mu.Lock()
	found := false
	for _, ld := range ds.state.dicts {
		if ld.info.ID == id {
			ld.info.Enabled = enabled
			found = true
			break
		}
	}
	if !found {
		ds.state.mu.Unlock()
		return nil, fmt.Errorf("%w: %s", errDictNotFound, id)
	}
	ds.state.syncConfigDictionariesLocked()
	_ = ds.state.saveConfigLocked()
	infos := ds.state.listDictInfosLocked()
	ds.state.mu.Unlock()

	ds.state.Bridge().EmitEvent(EventDictsUpdated, infos)
	return infos, nil
}

// SetAlias updates the short query alias (e.g. "states", "core") for dictionary id.
func (ds *DictionaryService) SetAlias(id string, alias string) ([]DictionaryInfo, error) {
	if err := ds.state.checkHostIOAllowed("modifying dictionary aliases"); err != nil {
		return nil, err
	}
	cleaned := sanitizeAlias(alias)
	if cleaned == "" {
		return nil, fmt.Errorf("alias must contain at least one letter or digit")
	}

	ds.state.mu.Lock()
	var target *loadedDict
	for _, ld := range ds.state.dicts {
		if ld.info.ID == id {
			target = ld
		} else if strings.EqualFold(ld.info.Alias, cleaned) {
			ds.state.mu.Unlock()
			return nil, fmt.Errorf("alias %q is already assigned to %q", cleaned, ld.info.Name)
		}
	}
	if target == nil {
		ds.state.mu.Unlock()
		return nil, fmt.Errorf("%w: %s", errDictNotFound, id)
	}
	target.info.Alias = cleaned
	ds.state.syncConfigDictionariesLocked()
	_ = ds.state.saveConfigLocked()
	infos := ds.state.listDictInfosLocked()
	ds.state.mu.Unlock()

	ds.state.Bridge().EmitEvent(EventDictsUpdated, infos)
	return infos, nil
}

func sanitizeAlias(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ReorderDictionaries updates the priority order of registered dictionaries.
func (ds *DictionaryService) ReorderDictionaries(orderedIDs []string) ([]DictionaryInfo, error) {
	ds.state.mu.Lock()
	byID := make(map[string]*loadedDict, len(ds.state.dicts))
	for _, ld := range ds.state.dicts {
		byID[ld.info.ID] = ld
	}
	reordered := make([]*loadedDict, 0, len(ds.state.dicts))
	seen := make(map[string]bool, len(orderedIDs))
	for _, id := range orderedIDs {
		if ld, ok := byID[id]; ok && !seen[id] {
			seen[id] = true
			reordered = append(reordered, ld)
		}
	}
	for _, ld := range ds.state.dicts {
		if !seen[ld.info.ID] {
			reordered = append(reordered, ld)
		}
	}
	ds.state.dicts = reordered
	ds.state.syncConfigDictionariesLocked()
	_ = ds.state.saveConfigLocked()
	infos := ds.state.listDictInfosLocked()
	ds.state.mu.Unlock()

	ds.state.Bridge().EmitEvent(EventDictsUpdated, infos)
	return infos, nil
}

// BrowseAndAddDictionaries opens a native file picker for .wld dictionaries and registers selections.
func (ds *DictionaryService) BrowseAndAddDictionaries(ctx context.Context) ([]DictionaryInfo, error) {
	if err := ds.state.checkHostIOAllowed("adding dictionaries from host files"); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	paths, err := ds.state.Bridge().PickDictionaryFiles()
	if err != nil || len(paths) == 0 {
		return ds.ListDictionaries(), err
	}
	return ds.addDictionaryPaths(paths)
}

// BrowseAndAddDirectory opens a native directory picker and registers all .wld files inside it.
func (ds *DictionaryService) BrowseAndAddDirectory(ctx context.Context) ([]DictionaryInfo, error) {
	if err := ds.state.checkHostIOAllowed("scanning host directories for dictionaries"); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := ds.state.Bridge().PickDictionaryDirectory()
	if err != nil || strings.TrimSpace(dir) == "" {
		return ds.ListDictionaries(), err
	}
	paths := ds.scanDirectory(dir)
	if len(paths) == 0 {
		return ds.ListDictionaries(), nil
	}
	return ds.addDictionaryPaths(paths)
}

func (ds *DictionaryService) scanDirectory(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".wld") {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	slices.Sort(out)
	return out
}

func (ds *DictionaryService) addDictionaryPaths(paths []string) ([]DictionaryInfo, error) {
	ds.state.mu.Lock()
	var firstErr error
	for _, p := range paths {
		if _, err := ds.state.openAndAppendLocked(p, "", "", true); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	ds.state.syncConfigDictionariesLocked()
	_ = ds.state.saveConfigLocked()
	infos := ds.state.listDictInfosLocked()
	ds.state.mu.Unlock()

	ds.state.Bridge().EmitEvent(EventDictsUpdated, infos)
	return infos, firstErr
}

// RemoveDictionary unregisters id and decrements its reference count (unmapping only when no search holds it).
func (ds *DictionaryService) RemoveDictionary(id string) ([]DictionaryInfo, error) {
	if err := ds.state.checkHostIOAllowed("removing dictionaries"); err != nil {
		return nil, err
	}
	ds.state.mu.Lock()
	var removed *loadedDict
	kept := ds.state.dicts[:0]
	for _, ld := range ds.state.dicts {
		if ld.info.ID == id {
			removed = ld
		} else {
			kept = append(kept, ld)
		}
	}
	if removed == nil {
		ds.state.mu.Unlock()
		return nil, fmt.Errorf("%w: %s", errDictNotFound, id)
	}
	ds.state.dicts = kept
	ds.state.syncConfigDictionariesLocked()
	_ = ds.state.saveConfigLocked()
	infos := ds.state.listDictInfosLocked()
	ds.state.mu.Unlock()

	// Release State's base reference outside lock; any in-flight search still holding a ref stays safe!
	_ = removed.release()
	ds.state.Bridge().EmitEvent(EventDictsUpdated, infos)
	return infos, nil
}

// OpenDictionaryDirectory opens the containing folder of registered dictionary id in the OS file manager.
// Resolves the directory strictly from the registered ID rather than accepting raw paths from JS.
func (ds *DictionaryService) OpenDictionaryDirectory(id string) error {
	if err := ds.state.checkHostIOAllowed("opening directories on the server host"); err != nil {
		return err
	}
	ds.state.mu.RLock()
	var dictPath string
	for _, ld := range ds.state.dicts {
		if ld.info.ID == id {
			dictPath = ld.info.Path
			break
		}
	}
	ds.state.mu.RUnlock()
	if dictPath == "" {
		return fmt.Errorf("%w: %s", errDictNotFound, id)
	}
	return ds.state.Bridge().OpenDirectory(filepath.Dir(dictPath))
}

// GetDictionaryWords returns a paginated list of words from dictionary req.DictID (filtered by optional Prefix).
func (ds *DictionaryService) GetDictionaryWords(ctx context.Context, req WordListRequest) (*WordListPage, error) {
	ds.state.mu.RLock()
	var held *loadedDict
	for _, ld := range ds.state.dicts {
		if ld.info.ID == req.DictID {
			ld.acquire()
			held = ld
			break
		}
	}
	ds.state.mu.RUnlock()
	if held == nil {
		return nil, fmt.Errorf("%w: %s", errDictNotFound, req.DictID)
	}
	defer func() { _ = held.release() }()

	limit := req.Limit
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	offset := max(0, req.Offset)

	d := held.dict
	prefCanon, _ := alphabet.FoldString(strings.TrimSpace(req.Prefix), nil)

	var matched []string
	if len(prefCanon) > 0 && d.ForwardDAFSA() != nil {
		d.ForwardDAFSA().WalkSubtrie(prefCanon, func(canon []byte) bool {
			if ctx.Err() != nil {
				return false
			}
			start, end := d.LookupRange(canon)
			for id := start; id < end; id++ {
				matched = append(matched, d.DisplayString(id))
			}
			return true
		})
	} else {
		total := int(d.WordCount())
		if offset >= total {
			return &WordListPage{DictName: held.info.Name, Total: total, Offset: offset, Words: []string{}}, nil
		}
		end := min(total, offset+limit)
		words := make([]string, 0, end-offset)
		for id := wld.WordID(offset); id < wld.WordID(end); id++ {
			words = append(words, d.DisplayString(id))
		}
		return &WordListPage{DictName: held.info.Name, Total: total, Offset: offset, Words: words}, nil
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	total := len(matched)
	if offset >= total {
		return &WordListPage{DictName: held.info.Name, Total: total, Offset: offset, Words: []string{}}, nil
	}
	end := min(total, offset+limit)
	return &WordListPage{
		DictName: held.info.Name,
		Total:    total,
		Offset:   offset,
		Words:    matched[offset:end],
	}, nil
}
