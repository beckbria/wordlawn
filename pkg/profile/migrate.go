package profile

import (
	"slices"
	"strconv"
	"strings"
)

// MigrationEnv describes the runtime environment during versioned startup migrations.
type MigrationEnv struct {
	AllowHostIO bool
	FirstRun    bool
	SearchDirs  []string
}

// DefaultMigrationEnv builds a MigrationEnv for cfg.
func DefaultMigrationEnv(cfg *Config, allowHostIO bool) MigrationEnv {
	return MigrationEnv{
		AllowHostIO: allowHostIO,
		SearchDirs:  DefaultSearchDirs(cfg),
	}
}

// MigrationResult summarizes actions performed by Migrate.
type MigrationResult struct {
	FromVersion  string
	ToVersion    string
	StepsApplied []string
	ConfigDirty  bool
}

// Changed reports whether Migrate modified cfg or bumped ConfigVersion.
func (r MigrationResult) Changed() bool {
	return r.ConfigDirty || len(r.StepsApplied) > 0
}

// MigrationStep is a version-stamped state or bundled-file migration.
type MigrationStep struct {
	Version string
	Name    string
	Apply   func(cfg *Config, env MigrationEnv) (changed bool, err error)
}

var registeredMigrations []MigrationStep

// CompareSemVer compares two MAJOR.MINOR.PATCH strings ("" treated as 0.0.0).
func CompareSemVer(a, b string) int {
	pa := parseSemVer(a)
	pb := parseSemVer(b)
	for i := 0; i < 3; i++ {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	return 0
}

func parseSemVer(v string) [3]int {
	v = strings.TrimSpace(strings.TrimPrefix(v, "v"))
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		if n, err := strconv.Atoi(parts[i]); err == nil {
			out[i] = n
		}
	}
	return out
}

// Migrate runs registered MigrationSteps with cfg.ConfigVersion < step.Version <= appVersion
// in ascending SemVer order. Downgrades (cfg.ConfigVersion > appVersion) are never modified.
func Migrate(cfg *Config, env MigrationEnv, appVersion string) (MigrationResult, error) {
	return migrateWithSteps(cfg, env, appVersion, registeredMigrations)
}

func migrateWithSteps(cfg *Config, env MigrationEnv, appVersion string, steps []MigrationStep) (MigrationResult, error) {
	res := MigrationResult{
		FromVersion: cfg.ConfigVersion,
		ToVersion:   cfg.ConfigVersion,
	}
	if cfg == nil || CompareSemVer(cfg.ConfigVersion, appVersion) >= 0 {
		// Already up to date or newer (downgrade safety).
		return res, nil
	}

	sorted := slices.Clone(steps)
	slices.SortFunc(sorted, func(a, b MigrationStep) int {
		return CompareSemVer(a.Version, b.Version)
	})

	for _, st := range sorted {
		if CompareSemVer(st.Version, cfg.ConfigVersion) <= 0 {
			continue
		}
		if CompareSemVer(st.Version, appVersion) > 0 {
			continue
		}
		if st.Apply != nil {
			ch, err := st.Apply(cfg, env)
			if err != nil {
				return res, err
			}
			if ch {
				res.ConfigDirty = true
			}
		}
		res.StepsApplied = append(res.StepsApplied, st.Name)
	}

	cfg.ConfigVersion = appVersion
	res.ToVersion = appVersion
	res.ConfigDirty = true
	return res, nil
}
