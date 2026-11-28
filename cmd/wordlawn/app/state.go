package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"wordlawn/pkg/profile"
	"wordlawn/pkg/search"
	"wordlawn/pkg/wld"
)

// EnvServerAllowHostIO opts headless "-tags server" builds into permitting host file mutations
// and server-side browser/file-manager launches ("1", "true", or "yes").
const EnvServerAllowHostIO = "WORDLAWN_SERVER_ALLOW_HOST_IO"

// ServerHostIOAllowedFromEnv reports whether WORDLAWN_SERVER_ALLOW_HOST_IO enables host I/O.
func ServerHostIOAllowedFromEnv() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(EnvServerAllowHostIO)))
	return v == "1" || v == "true" || v == "yes"
}

// HostBridge abstracts OS and Wails runtime operations so all services can be race-tested headlessly.
type HostBridge interface {
	EmitEvent(name string, data any)
	OpenURL(url string) error
	OpenDirectory(dir string) error
	PickDictionaryFiles() ([]string, error)
	PickDictionaryDirectory() (string, error)
	PickInputSourceFile() (string, error)
	PickFrequencyFile() (string, error)
	PickSaveDictionaryFile(defaultDir, defaultName string) (string, error)
}

// NoopBridge is a safe default HostBridge for headless execution and unit tests.
type NoopBridge struct{}

func (NoopBridge) EmitEvent(string, any)                                 {}
func (NoopBridge) OpenURL(string) error                                  { return nil }
func (NoopBridge) OpenDirectory(string) error                            { return nil }
func (NoopBridge) PickDictionaryFiles() ([]string, error)                { return nil, nil }
func (NoopBridge) PickDictionaryDirectory() (string, error)              { return "", nil }
func (NoopBridge) PickInputSourceFile() (string, error)                  { return "", nil }
func (NoopBridge) PickFrequencyFile() (string, error)                    { return "", nil }
func (NoopBridge) PickSaveDictionaryFile(string, string) (string, error) { return "", nil }

// DictionaryInfo describes a configured .wld dictionary for the Svelte 5 frontend.
type DictionaryInfo struct {
	ID             string `json:"id"`
	Path           string `json:"path"`
	Name           string `json:"name"`
	Alias          string `json:"alias"`
	Description    string `json:"description"`
	FileSize       int64  `json:"fileSize"`
	WordCount      uint32 `json:"wordCount"`
	MaxWordLength  int    `json:"maxWordLength"`
	HasFrequencies bool   `json:"hasFrequencies"`
	HasDefinitions bool   `json:"hasDefinitions"`
	Enabled        bool   `json:"enabled"`
}

// loadedDict wraps an open mmap-backed *wld.Dictionary with atomic reference counting so
// munmap/Close never runs while an in-flight search or lookup still reads mapped memory.
type loadedDict struct {
	info DictionaryInfo
	dict *wld.Dictionary
	refs atomic.Int32
}

func (ld *loadedDict) acquire() {
	ld.refs.Add(1)
}

func (ld *loadedDict) release() error {
	if ld.refs.Add(-1) == 0 && ld.dict != nil {
		return ld.dict.Close()
	}
	return nil
}

// State owns shared profile configuration and reference-counted *wld.Dictionary handles.
type State struct {
	mu             sync.RWMutex
	cfg            *profile.Config
	cfgPath        string
	dicts          []*loadedDict
	bridge         HostBridge
	restrictHostIO bool
	nextDictSeq    uint64
}

// NewState initializes desktop application state without server host-I/O restrictions.
func NewState(cfgPath string, bridge HostBridge) (*State, error) {
	return NewStateWithOptions(cfgPath, bridge, false)
}

// NewStateWithOptions initializes application state with an explicit host-I/O policy.
func NewStateWithOptions(cfgPath string, bridge HostBridge, restrictHostIO bool) (*State, error) {
	if bridge == nil {
		bridge = NoopBridge{}
	}
	cfgPath = strings.TrimSpace(cfgPath)
	if cfgPath == "" {
		if p, err := profile.DefaultConfigPath(); err == nil {
			cfgPath = p
		}
	}

	var (
		cfg        *profile.Config
		isFirstRun bool
	)
	if cfgPath != "" {
		loaded, err := profile.Load(cfgPath)
		if err != nil {
			cfg = profile.DefaultConfig()
			isFirstRun = true
		} else {
			cfg = loaded
		}
	} else {
		cfg = profile.DefaultConfig()
		isFirstRun = true
	}

	s := &State{
		cfg:            cfg,
		cfgPath:        cfgPath,
		bridge:         bridge,
		restrictHostIO: restrictHostIO,
	}

	migEnv := profile.DefaultMigrationEnv(cfg, !restrictHostIO)
	if isFirstRun {
		migEnv.FirstRun = true
		cfg.ConfigVersion = ""
		_, _ = profile.Migrate(cfg, migEnv, profile.Version)
		discovered, _ := profile.DiscoverDictionaries(profile.DefaultSearchDirs(cfg)...)
		for _, p := range discovered {
			_, _ = s.openAndAppendLocked(p, "", "", true)
		}
		s.syncConfigDictionariesLocked()
		if !restrictHostIO && s.cfgPath != "" {
			_ = profile.Save(s.cfgPath, s.cfg)
		}
	} else {
		migRes, _ := profile.Migrate(cfg, migEnv, profile.Version)
		if migRes.Changed() && !restrictHostIO && s.cfgPath != "" {
			_ = profile.Save(s.cfgPath, s.cfg)
		}
		for _, dc := range cfg.Dictionaries {
			_, _ = s.openAndAppendLocked(dc.Path, dc.Name, dc.Alias, dc.Enabled)
		}
	}
	return s, nil
}

// SetBridge replaces the active HostBridge (called by main.go once Wails initializes).
func (s *State) SetBridge(b HostBridge) {
	if b == nil {
		b = NoopBridge{}
	}
	s.mu.Lock()
	s.bridge = b
	s.mu.Unlock()
}

// Bridge returns the active HostBridge.
func (s *State) Bridge() HostBridge {
	s.mu.RLock()
	b := s.bridge
	s.mu.RUnlock()
	return b
}

// RestrictHostIO reports whether server-mode host I/O restrictions are active.
func (s *State) RestrictHostIO() bool {
	s.mu.RLock()
	v := s.restrictHostIO
	s.mu.RUnlock()
	return v
}

func (s *State) checkHostIOAllowed(action string) error {
	if s.RestrictHostIO() {
		return fmt.Errorf("server mode blocks %s unless %s=1 is set", action, EnvServerAllowHostIO)
	}
	return nil
}

// Close releases State's base references to all open dictionaries.
func (s *State) Close() error {
	s.mu.Lock()
	dicts := s.dicts
	s.dicts = nil
	s.mu.Unlock()

	var firstErr error
	for _, ld := range dicts {
		if err := ld.release(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (s *State) openAndAppendLocked(path, name, alias string, enabled bool) (*loadedDict, error) {
	absPath := path
	if p, err := filepath.Abs(path); err == nil {
		absPath = p
	}
	for _, existing := range s.dicts {
		if existing.info.Path == absPath {
			return existing, nil
		}
	}
	d, err := wld.Open(absPath)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(name) == "" {
		name = d.Name()
	}
	if strings.TrimSpace(alias) == "" {
		alias = s.uniqueAliasLocked(profile.DeriveAlias(name))
	}
	s.nextDictSeq++
	id := fmt.Sprintf("dict-%d", s.nextDictSeq)
	ld := &loadedDict{
		dict: d,
		info: DictionaryInfo{
			ID:             id,
			Path:           absPath,
			Name:           name,
			Alias:          alias,
			Description:    d.Description(),
			FileSize:       d.FileSize(),
			WordCount:      d.WordCount(),
			MaxWordLength:  d.MaxWordLength(),
			HasFrequencies: d.HasFrequencies(),
			HasDefinitions: d.HasDefinitions(),
			Enabled:        enabled,
		},
	}
	ld.refs.Store(1) // State owns base reference.
	s.dicts = append(s.dicts, ld)
	return ld, nil
}

func (s *State) uniqueAliasLocked(base string) string {
	used := make(map[string]bool, len(s.dicts))
	for _, ld := range s.dicts {
		used[strings.ToLower(ld.info.Alias)] = true
	}
	cand := strings.ToLower(base)
	if !used[cand] {
		return cand
	}
	for n := 2; n < 1000; n++ {
		try := fmt.Sprintf("%s%d", cand, n)
		if !used[try] {
			return try
		}
	}
	return cand
}

func (s *State) syncConfigDictionariesLocked() {
	out := make([]profile.DictConfig, len(s.dicts))
	for i, ld := range s.dicts {
		out[i] = profile.DictConfig{
			Path:    ld.info.Path,
			Name:    ld.info.Name,
			Alias:   ld.info.Alias,
			Enabled: ld.info.Enabled,
		}
	}
	s.cfg.Dictionaries = out
}

func (s *State) saveConfigLocked() error {
	if s.restrictHostIO || s.cfgPath == "" {
		return nil
	}
	return profile.Save(s.cfgPath, s.cfg)
}

func (s *State) listDictInfosLocked() []DictionaryInfo {
	out := make([]DictionaryInfo, len(s.dicts))
	for i, ld := range s.dicts {
		out[i] = ld.info
	}
	return out
}

// SnapshotSearchDicts acquires references to all enabled dictionaries (plus all dictionaries for alias lookups)
// and returns a release closure that callers MUST defer.
func (s *State) SnapshotSearchDicts() (
	active []search.DictBinding,
	activeInfos []DictionaryInfo,
	cfgCopy profile.Config,
	release func(),
) {
	s.mu.RLock()
	held := make([]*loadedDict, 0, len(s.dicts))
	for _, ld := range s.dicts {
		if !ld.info.Enabled {
			continue
		}
		ld.acquire()
		held = append(held, ld)
		active = append(active, search.DictBinding{
			Alias: ld.info.Alias,
			Name:  ld.info.Name,
			Dict:  ld.dict,
		})
		activeInfos = append(activeInfos, ld.info)
	}
	cfgCopy = cloneConfig(s.cfg)
	s.mu.RUnlock()

	var once sync.Once
	release = func() {
		once.Do(func() {
			for _, ld := range held {
				_ = ld.release()
			}
		})
	}
	return active, activeInfos, cfgCopy, release
}

// SnapshotAllDicts acquires references to all registered dictionaries (enabled first) for definition lookups.
func (s *State) SnapshotAllDicts() (dicts []*wld.Dictionary, cfgCopy profile.Config, release func()) {
	s.mu.RLock()
	held := make([]*loadedDict, 0, len(s.dicts))
	for _, ld := range s.dicts {
		if ld.info.Enabled {
			ld.acquire()
			held = append(held, ld)
			dicts = append(dicts, ld.dict)
		}
	}
	for _, ld := range s.dicts {
		if !ld.info.Enabled {
			ld.acquire()
			held = append(held, ld)
			dicts = append(dicts, ld.dict)
		}
	}
	cfgCopy = cloneConfig(s.cfg)
	s.mu.RUnlock()

	var once sync.Once
	release = func() {
		once.Do(func() {
			for _, ld := range held {
				_ = ld.release()
			}
		})
	}
	return dicts, cfgCopy, release
}

func cloneConfig(src *profile.Config) profile.Config {
	if src == nil {
		return *profile.DefaultConfig()
	}
	cp := *src
	cp.WebProviders = append([]lookupWebProvider(nil), src.WebProviders...)
	cp.DictSearchPaths = append([]string(nil), src.DictSearchPaths...)
	cp.Dictionaries = append([]profile.DictConfig(nil), src.Dictionaries...)
	return cp
}

// errDictNotFound indicates an unknown dictionary ID.
var errDictNotFound = errors.New("dictionary not found")
