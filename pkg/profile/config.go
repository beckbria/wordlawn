// Package profile manages Wordlawn's portable TOML configuration, dictionary discovery,
// and SemVer-ordered config/bundled-file migrations.
package profile

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"wordlawn"
	"wordlawn/internal/fsutil"
	"wordlawn/pkg/lookup"
	"wordlawn/pkg/syntax"
)

// Version is the canonical Wordlawn release version from the root VERSION file.
var Version = wordlawn.Version

// DictConfig describes one registered .wld dictionary in config.toml.
type DictConfig struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	Alias   string `json:"alias"`
	Enabled bool   `json:"enabled"`
}

// FontConfig controls user-customizable font families and base size in the UI.
type FontConfig struct {
	UIFont      string `json:"uiFont"`
	PatternFont string `json:"patternFont"`
	ResultFont  string `json:"resultFont"`
	DefFont     string `json:"defFont"`
	BaseSize    int    `json:"baseSize"`
}

// Config is Wordlawn's persisted user configuration (`config.toml`).
type Config struct {
	ConfigVersion      string               `json:"configVersion"`
	Theme              string               `json:"theme"`  // "dark", "light", "system"
	UIZoom             int                  `json:"uiZoom"` // 75..200
	Fonts              FontConfig           `json:"fonts"`
	AtMacro            string               `json:"atMacro"`
	HashMacro          string               `json:"hashMacro"`
	DefaultWebProvider string               `json:"defaultWebProvider"`
	WebProviders       []lookup.WebProvider `json:"webProviders"`
	DictSearchPaths    []string             `json:"dictSearchPaths"`
	Dictionaries       []DictConfig         `json:"dictionaries"`
}

// DefaultConfig returns a clean default Config stamped with the current Version.
func DefaultConfig() *Config {
	return &Config{
		ConfigVersion:      Version,
		Theme:              "dark",
		UIZoom:             100,
		Fonts:              FontConfig{BaseSize: 14},
		AtMacro:            syntax.DefaultAtMacro,
		HashMacro:          syntax.DefaultHashMacro,
		DefaultWebProvider: "onelook",
		WebProviders:       lookup.DefaultWebProviders(),
		DictSearchPaths:    []string{},
		Dictionaries:       []DictConfig{},
	}
}

// DefaultConfigPath returns WORDLAWN_CONFIG or <UserConfigDir>/wordlawn/config.toml.
func DefaultConfigPath() (string, error) {
	if env := strings.TrimSpace(os.Getenv("WORDLAWN_CONFIG")); env != "" {
		return env, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "wordlawn", "config.toml"), nil
}

// DefaultSearchDirs returns candidate directories scanned for .wld dictionaries on first run.
func DefaultSearchDirs(cfg *Config) []string {
	var dirs []string
	seen := make(map[string]bool)
	add := func(d string) {
		d = strings.TrimSpace(d)
		if d == "" {
			return
		}
		clean := filepath.Clean(d)
		if !seen[clean] {
			seen[clean] = true
			dirs = append(dirs, clean)
		}
	}

	if env := os.Getenv("WORDLAWN_DICT_PATH"); env != "" {
		for _, part := range filepath.SplitList(env) {
			add(part)
		}
	}
	if cfg != nil {
		for _, p := range cfg.DictSearchPaths {
			add(p)
		}
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		add(filepath.Join(exeDir, "dictionaries"))
		add(exeDir)
	}
	if wd, err := os.Getwd(); err == nil {
		add(filepath.Join(wd, "dictionaries"))
		add(wd)
	}
	return dirs
}

// DiscoverDictionaries scans dirs for *.wld files and returns deduplicated sorted paths.
func DiscoverDictionaries(dirs ...string) ([]string, error) {
	seen := make(map[string]bool)
	var out []string
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".wld") {
				continue
			}
			full := filepath.Join(dir, e.Name())
			if abs, err := filepath.Abs(full); err == nil {
				full = abs
			}
			if !seen[full] {
				seen[full] = true
				out = append(out, full)
			}
		}
	}
	slices.Sort(out)
	return out, nil
}

// DeriveAlias generates a concise lowercase alias (e.g. "core" from "Core English.wld").
func DeriveAlias(name string) string {
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	var b strings.Builder
	for _, r := range strings.ToLower(base) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if b.Len() > 0 {
			break
		}
	}
	if b.Len() == 0 {
		return "dict"
	}
	return b.String()
}

// Normalize clamps and validates configuration fields to safe defaults.
func (c *Config) Normalize() {
	switch c.Theme {
	case "dark", "light", "system":
	default:
		c.Theme = "dark"
	}
	if c.UIZoom < 75 || c.UIZoom > 200 {
		c.UIZoom = 100
	}
	if c.Fonts.BaseSize < 10 || c.Fonts.BaseSize > 28 {
		c.Fonts.BaseSize = 14
	}
	if c.AtMacro == "" {
		c.AtMacro = syntax.DefaultAtMacro
	}
	if c.HashMacro == "" {
		c.HashMacro = syntax.DefaultHashMacro
	}
	if len(c.WebProviders) == 0 {
		c.WebProviders = lookup.DefaultWebProviders()
	}
	if c.DefaultWebProvider == "" && len(c.WebProviders) > 0 {
		c.DefaultWebProvider = c.WebProviders[0].ID
	}
}

// Save writes cfg atomically as portable TOML with 0600 permissions.
func Save(path string, cfg *Config) error {
	if cfg == nil {
		return fmt.Errorf("profile: nil config")
	}
	cfg.Normalize()
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "config_version = %q\n", cfg.ConfigVersion)
	fmt.Fprintf(&buf, "theme = %q\n", cfg.Theme)
	fmt.Fprintf(&buf, "ui_zoom = %d\n", cfg.UIZoom)
	fmt.Fprintf(&buf, "at_macro = %q\n", cfg.AtMacro)
	fmt.Fprintf(&buf, "hash_macro = %q\n", cfg.HashMacro)
	fmt.Fprintf(&buf, "default_web_provider = %q\n", cfg.DefaultWebProvider)
	fmt.Fprintf(&buf, "dict_search_paths = %s\n", formatStringArray(cfg.DictSearchPaths))
	buf.WriteString("\n[fonts]\n")
	fmt.Fprintf(&buf, "ui_font = %q\n", cfg.Fonts.UIFont)
	fmt.Fprintf(&buf, "pattern_font = %q\n", cfg.Fonts.PatternFont)
	fmt.Fprintf(&buf, "result_font = %q\n", cfg.Fonts.ResultFont)
	fmt.Fprintf(&buf, "def_font = %q\n", cfg.Fonts.DefFont)
	fmt.Fprintf(&buf, "base_size = %d\n", cfg.Fonts.BaseSize)

	for _, d := range cfg.Dictionaries {
		buf.WriteString("\n[[dictionaries]]\n")
		fmt.Fprintf(&buf, "path = %q\n", d.Path)
		fmt.Fprintf(&buf, "name = %q\n", d.Name)
		fmt.Fprintf(&buf, "alias = %q\n", d.Alias)
		fmt.Fprintf(&buf, "enabled = %t\n", d.Enabled)
	}
	for _, p := range cfg.WebProviders {
		buf.WriteString("\n[[web_providers]]\n")
		fmt.Fprintf(&buf, "id = %q\n", p.ID)
		fmt.Fprintf(&buf, "name = %q\n", p.Name)
		fmt.Fprintf(&buf, "url_template = %q\n", p.URLTemplate)
	}
	return fsutil.WritePrivateBytes(path, buf.Bytes())
}

// Load parses a Wordlawn TOML config file from path.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg := DefaultConfig()
	cfg.ConfigVersion = "" // Missing config_version parses as "" ("0.0.0") for migrations.
	cfg.WebProviders = nil

	section := ""
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[[") && strings.HasSuffix(line, "]]") {
			section = strings.TrimSpace(line[2 : len(line)-2])
			switch section {
			case "dictionaries":
				cfg.Dictionaries = append(cfg.Dictionaries, DictConfig{Enabled: true})
			case "web_providers":
				cfg.WebProviders = append(cfg.WebProviders, lookup.WebProvider{})
			}
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(line[1 : len(line)-1])
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			return nil, fmt.Errorf("profile: invalid TOML line %q", line)
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])

		switch section {
		case "":
			switch key {
			case "config_version":
				cfg.ConfigVersion = unquoteTOML(val)
			case "theme":
				cfg.Theme = unquoteTOML(val)
			case "ui_zoom":
				if n, err := strconv.Atoi(val); err == nil {
					cfg.UIZoom = n
				}
			case "at_macro":
				cfg.AtMacro = unquoteTOML(val)
			case "hash_macro":
				cfg.HashMacro = unquoteTOML(val)
			case "default_web_provider":
				cfg.DefaultWebProvider = unquoteTOML(val)
			case "dict_search_paths":
				cfg.DictSearchPaths = parseStringArray(val)
			}
		case "fonts":
			switch key {
			case "ui_font":
				cfg.Fonts.UIFont = unquoteTOML(val)
			case "pattern_font":
				cfg.Fonts.PatternFont = unquoteTOML(val)
			case "result_font":
				cfg.Fonts.ResultFont = unquoteTOML(val)
			case "def_font":
				cfg.Fonts.DefFont = unquoteTOML(val)
			case "base_size":
				if n, err := strconv.Atoi(val); err == nil {
					cfg.Fonts.BaseSize = n
				}
			}
		case "dictionaries":
			cur := &cfg.Dictionaries[len(cfg.Dictionaries)-1]
			switch key {
			case "path":
				cur.Path = unquoteTOML(val)
			case "name":
				cur.Name = unquoteTOML(val)
			case "alias":
				cur.Alias = unquoteTOML(val)
			case "enabled":
				cur.Enabled = (val == "true")
			}
		case "web_providers":
			cur := &cfg.WebProviders[len(cfg.WebProviders)-1]
			switch key {
			case "id":
				cur.ID = unquoteTOML(val)
			case "name":
				cur.Name = unquoteTOML(val)
			case "url_template":
				cur.URLTemplate = unquoteTOML(val)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	cfg.Normalize()
	return cfg, nil
}

func unquoteTOML(s string) string {
	if u, err := strconv.Unquote(s); err == nil {
		return u
	}
	return strings.Trim(s, `"`)
}

func formatStringArray(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	var b strings.Builder
	b.WriteByte('[')
	for i, it := range items {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "%q", it)
	}
	b.WriteByte(']')
	return b.String()
}

func parseStringArray(s string) []string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "]") {
		return nil
	}
	inner := strings.TrimSpace(s[1 : len(s)-1])
	if inner == "" {
		return []string{}
	}
	var out []string
	var cur strings.Builder
	inQ := false
	esc := false
	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		if esc {
			cur.WriteByte(ch)
			esc = false
			continue
		}
		if ch == '\\' && inQ {
			cur.WriteByte(ch)
			esc = true
			continue
		}
		if ch == '"' {
			inQ = !inQ
			cur.WriteByte(ch)
			continue
		}
		if ch == ',' && !inQ {
			if tok := strings.TrimSpace(cur.String()); tok != "" {
				out = append(out, unquoteTOML(tok))
			}
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	if tok := strings.TrimSpace(cur.String()); tok != "" {
		out = append(out, unquoteTOML(tok))
	}
	return out
}
