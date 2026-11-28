package app

import (
	"context"
	"fmt"
	"strings"

	"wordlawn/pkg/lookup"
)

// LookupService provides backend-sanitized local definition lookup and validated web lookup launches.
type LookupService struct {
	state *State
}

// NewLookupService creates a LookupService backed by state.
func NewLookupService(state *State) *LookupService {
	return &LookupService{state: state}
}

// GetDefinitions retrieves sanitized HTML definition cards and web fallback links for word.
func (ls *LookupService) GetDefinitions(ctx context.Context, word string) (*lookup.Result, error) {
	dicts, cfg, release := ls.state.SnapshotAllDicts()
	defer release()
	return lookup.Lookup(ctx, word, dicts, lookup.Options{
		WebProviders: cfg.WebProviders,
	})
}

// OpenWebLookup builds and validates the external lookup URL for word and launches it via HostBridge.
func (ls *LookupService) OpenWebLookup(word string, providerID string) (string, error) {
	if err := ls.state.checkHostIOAllowed("opening external web lookups on the server host"); err != nil {
		return "", err
	}
	_, cfg, release := ls.state.SnapshotAllDicts()
	release()

	providers := cfg.WebProviders
	if len(providers) == 0 {
		providers = lookup.DefaultWebProviders()
	}
	explicit := strings.TrimSpace(providerID)
	targetID := explicit
	if targetID == "" {
		targetID = cfg.DefaultWebProvider
	}

	var chosen *lookup.WebProvider
	for i := range providers {
		if strings.EqualFold(providers[i].ID, targetID) {
			chosen = &providers[i]
			break
		}
	}
	if chosen == nil {
		if explicit != "" {
			return "", fmt.Errorf("unknown web lookup provider %q", explicit)
		}
		chosen = &providers[0]
	}

	if err := lookup.ValidateURLTemplate(chosen.URLTemplate); err != nil {
		return "", fmt.Errorf("invalid URL template for provider %q: %w", chosen.ID, err)
	}
	built := lookup.BuildWebURL(chosen.URLTemplate, word)
	validated, err := lookup.ValidateExternalURL(built, false)
	if err != nil {
		return "", fmt.Errorf("invalid web lookup URL for provider %q: %w", chosen.ID, err)
	}
	if err := ls.state.Bridge().OpenURL(validated); err != nil {
		return validated, err
	}
	return validated, nil
}

// OpenExternalURL validates that rawURL uses http, https, or mailto before opening it via HostBridge.
func (ls *LookupService) OpenExternalURL(rawURL string) error {
	if err := ls.state.checkHostIOAllowed("opening external URLs on the server host"); err != nil {
		return err
	}
	validated, err := lookup.ValidateExternalURL(rawURL, true)
	if err != nil {
		return err
	}
	return ls.state.Bridge().OpenURL(validated)
}
