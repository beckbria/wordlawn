package profile

import (
	"path/filepath"
	"testing"
)

func TestSaveLoadAndMigrate(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")

	cfg := DefaultConfig()
	cfg.Theme = "light"
	cfg.UIZoom = 125
	cfg.Dictionaries = []DictConfig{
		{Path: filepath.Join(dir, "core.wld"), Name: "Core English", Alias: "core", Enabled: true},
	}
	if err := Save(cfgPath, cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	loaded, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.Theme != "light" || loaded.UIZoom != 125 || len(loaded.Dictionaries) != 1 || loaded.Dictionaries[0].Alias != "core" {
		t.Fatalf("loaded mismatch: %+v", loaded)
	}

	// Test SemVer migration ordering and downgrade safety.
	loaded.ConfigVersion = "0.0.0"
	var order []string
	steps := []MigrationStep{
		{Version: "0.2.0", Name: "future", Apply: func(c *Config, _ MigrationEnv) (bool, error) { order = append(order, "0.2.0"); return true, nil }},
		{Version: "0.1.0", Name: "init", Apply: func(c *Config, _ MigrationEnv) (bool, error) { order = append(order, "0.1.0"); return true, nil }},
	}
	res, err := migrateWithSteps(loaded, MigrationEnv{AllowHostIO: true}, "0.1.0", steps)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if !res.Changed() || loaded.ConfigVersion != "0.1.0" || len(order) != 1 || order[0] != "0.1.0" {
		t.Fatalf("unexpected migration result: %+v order=%v", res, order)
	}

	// Downgrade safety: 0.9.0 config running on 0.1.0 app must not mutate.
	loaded.ConfigVersion = "0.9.0"
	res2, err := migrateWithSteps(loaded, MigrationEnv{AllowHostIO: true}, "0.1.0", steps)
	if err != nil || res2.Changed() || loaded.ConfigVersion != "0.9.0" {
		t.Fatalf("expected downgrade no-op, got %+v version=%q", res2, loaded.ConfigVersion)
	}
}
