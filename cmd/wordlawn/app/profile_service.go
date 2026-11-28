package app

import (
	"fmt"
	"strings"

	"wordlawn/pkg/lookup"
	"wordlawn/pkg/profile"
)

// ConfigPatch specifies partial updates submitted by the Svelte 5 Settings UI.
type ConfigPatch struct {
	Theme              *string               `json:"theme,omitempty"`
	UIZoom             *int                  `json:"uiZoom,omitempty"`
	Fonts              *profile.FontConfig   `json:"fonts,omitempty"`
	AtMacro            *string               `json:"atMacro,omitempty"`
	HashMacro          *string               `json:"hashMacro,omitempty"`
	DefaultWebProvider *string               `json:"defaultWebProvider,omitempty"`
	WebProviders       *[]lookup.WebProvider `json:"webProviders,omitempty"`
}

// ProfileService exposes user configuration read/update/reset RPCs.
type ProfileService struct {
	state *State
}

// NewProfileService creates a ProfileService backed by state.
func NewProfileService(state *State) *ProfileService {
	return &ProfileService{state: state}
}

// GetConfig returns a snapshot of the active user configuration.
func (ps *ProfileService) GetConfig() profile.Config {
	ps.state.mu.RLock()
	defer ps.state.mu.RUnlock()
	return cloneConfig(ps.state.cfg)
}

// UpdateConfig validates and applies patch to the active config, persisting to config.toml.
func (ps *ProfileService) UpdateConfig(patch ConfigPatch) (profile.Config, error) {
	if err := ps.state.checkHostIOAllowed("saving configuration changes"); err != nil {
		return ps.GetConfig(), err
	}

	if patch.WebProviders != nil {
		for _, p := range *patch.WebProviders {
			if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.Name) == "" {
				return ps.GetConfig(), fmt.Errorf("web provider id and name cannot be empty")
			}
			if err := lookup.ValidateURLTemplate(p.URLTemplate); err != nil {
				return ps.GetConfig(), fmt.Errorf("invalid provider %q: %w", p.Name, err)
			}
		}
	}

	ps.state.mu.Lock()
	cfg := ps.state.cfg
	if patch.Theme != nil {
		switch *patch.Theme {
		case "dark", "light", "system":
			cfg.Theme = *patch.Theme
		default:
			ps.state.mu.Unlock()
			return cloneConfig(cfg), fmt.Errorf("invalid theme %q", *patch.Theme)
		}
	}
	if patch.UIZoom != nil {
		z := *patch.UIZoom
		if z < 75 || z > 200 {
			ps.state.mu.Unlock()
			return cloneConfig(cfg), fmt.Errorf("uiZoom %d out of bounds [75, 200]", z)
		}
		cfg.UIZoom = z
	}
	if patch.Fonts != nil {
		cfg.Fonts = sanitizeFontConfig(*patch.Fonts)
	}
	if patch.AtMacro != nil {
		cfg.AtMacro = *patch.AtMacro
	}
	if patch.HashMacro != nil {
		cfg.HashMacro = *patch.HashMacro
	}
	if patch.WebProviders != nil {
		cfg.WebProviders = append([]lookup.WebProvider(nil), (*patch.WebProviders)...)
	}
	if patch.DefaultWebProvider != nil {
		cfg.DefaultWebProvider = *patch.DefaultWebProvider
	}
	cfg.Normalize()
	err := ps.state.saveConfigLocked()
	cp := cloneConfig(cfg)
	ps.state.mu.Unlock()
	return cp, err
}

// ResetConfig restores default settings (and optionally re-discovers dictionaries).
func (ps *ProfileService) ResetConfig(resetDictionaries bool) (profile.Config, error) {
	if err := ps.state.checkHostIOAllowed("resetting configuration"); err != nil {
		return ps.GetConfig(), err
	}
	ps.state.mu.Lock()
	def := profile.DefaultConfig()
	if !resetDictionaries {
		def.Dictionaries = ps.state.cfg.Dictionaries
	} else {
		old := ps.state.dicts
		ps.state.dicts = nil
		for _, ld := range old {
			_ = ld.release()
		}
		discovered, _ := profile.DiscoverDictionaries(profile.DefaultSearchDirs(def)...)
		for _, p := range discovered {
			_, _ = ps.state.openAndAppendLocked(p, "", "", true)
		}
	}
	ps.state.cfg = def
	ps.state.syncConfigDictionariesLocked()
	err := ps.state.saveConfigLocked()
	cp := cloneConfig(ps.state.cfg)
	infos := ps.state.listDictInfosLocked()
	ps.state.mu.Unlock()

	if resetDictionaries {
		ps.state.Bridge().EmitEvent(EventDictsUpdated, infos)
	}
	return cp, err
}

func sanitizeFontConfig(f profile.FontConfig) profile.FontConfig {
	clean := func(s string) string {
		var b strings.Builder
		for _, r := range strings.TrimSpace(s) {
			switch r {
			case ';', '{', '}', '(', ')', '\\', '"', '\'':
				continue
			}
			b.WriteRune(r)
		}
		return b.String()
	}
	f.UIFont = clean(f.UIFont)
	f.PatternFont = clean(f.PatternFont)
	f.ResultFont = clean(f.ResultFont)
	f.DefFont = clean(f.DefFont)
	if f.BaseSize < 10 || f.BaseSize > 28 {
		f.BaseSize = 14
	}
	return f
}
