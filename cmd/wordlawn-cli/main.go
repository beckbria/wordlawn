// Command wordlawn-cli provides a high-speed CLI and interactive REPL for single-word,
// multi-word phrase, and relational wordplay dictionary searches.
package main

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"wordlawn"
	"wordlawn/internal/fsutil"
	"wordlawn/pkg/alphabet"
	"wordlawn/pkg/lookup"
	"wordlawn/pkg/profile"
	"wordlawn/pkg/search"
	"wordlawn/pkg/wld"
)

type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ";") }
func (m *multiFlag) Set(v string) error {
	for _, part := range strings.Split(v, ";") {
		part = strings.TrimSpace(part)
		if part != "" {
			*m = append(*m, part)
		}
	}
	return nil
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("wordlawn-cli", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		dictFlags      multiFlag
		phraseMode     bool
		limit          int
		sortName       string
		showBalances   bool
		minLen         int
		maxLen         int
		noProper       bool
		noPunct        bool
		includePhrases bool
		exclusiveVars  bool
		explainOnly    bool
		formatName     string
		defineWord     string
		interactive    bool
		showVersion    bool
	)

	fs.Var(&dictFlags, "d", "Dictionary path or alias=path (repeatable or ';'-separated)")
	fs.BoolVar(&phraseMode, "p", false, "Enable Nutrimatic-style multi-word phrase splicing")
	fs.IntVar(&limit, "n", 0, "Maximum number of results to display (0 = unlimited)")
	fs.StringVar(&sortName, "sort", "freq", "Sort order: freq, smart, alpha, alpha-desc, len, len-desc, dict")
	fs.BoolVar(&showBalances, "b", false, "Show anagram +ADDED/-OMITTED letter balances")
	fs.IntVar(&minLen, "min-len", 1, "Minimum canonical word length")
	fs.IntVar(&maxLen, "max-len", alphabet.MaxWordLength, "Maximum canonical word length")
	fs.BoolVar(&noProper, "no-proper", false, "Exclude capitalized proper nouns")
	fs.BoolVar(&noPunct, "no-punct", false, "Exclude punctuated entries")
	fs.BoolVar(&includePhrases, "phrases", false, "Include multi-word dictionary phrases in unspaced slots")
	fs.BoolVar(&exclusiveVars, "exclusive-vars", false, "Require distinct digit variables 0..9 to bind distinct letters")
	fs.BoolVar(&explainOnly, "explain", false, "Print the physical query plan without running the search")
	fs.StringVar(&formatName, "format", "text", "Output format: text, json, jsonl, csv")
	fs.StringVar(&defineWord, "define", "", "Look up local definitions and web links for a word")
	fs.BoolVar(&interactive, "i", false, "Launch interactive REPL mode")
	fs.BoolVar(&showVersion, "version", false, "Print wordlawn-cli version")

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	if showVersion {
		fmt.Fprintf(stdout, "wordlawn-cli %s\n", wordlawn.Version)
		return 0
	}

	pos := fs.Args()
	if bad := fsutil.FindMisplacedFlag(args, pos); bad != "" {
		fmt.Fprintf(stderr, "error: flag %q must appear before positional query arguments\n", bad)
		return 2
	}

	sortMode, ok := parseSortMode(sortName)
	if !ok {
		fmt.Fprintf(stderr, "error: unknown --sort mode %q\n", sortName)
		return 2
	}

	cfg := loadCLIProfile()
	bindings, cleanup, err := openDictionaries(dictFlags, cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	defer cleanup()

	if defineWord != "" {
		return runDefine(defineWord, bindings, cfg, stdout, stderr)
	}

	entryFilter := alphabet.FlagLower
	if !noProper {
		entryFilter |= alphabet.FlagCapitalized
	}
	if !noPunct {
		entryFilter |= alphabet.FlagPunct
	}
	if includePhrases {
		entryFilter |= alphabet.FlagPhrase
	}

	baseReq := search.Request{
		Dictionaries:       bindings,
		PhraseMode:         phraseMode,
		MinLength:          minLen,
		MaxLength:          maxLen,
		EntryFilter:        entryFilter,
		ExclusiveDigitVars: exclusiveVars,
		ShowBalances:       showBalances,
		Sort:               sortMode,
		Limit:              limit,
		AtMacro:            cfg.AtMacro,
		HashMacro:          cfg.HashMacro,
	}

	eng := search.NewEngine()
	if interactive {
		return runREPL(eng, baseReq, cfg, formatName, stdin, stdout, stderr)
	}

	if len(pos) == 0 {
		fmt.Fprintln(stderr, "usage: wordlawn-cli [-d [alias=]file.wld] [flags] <query>")
		fmt.Fprintln(stderr, "       wordlawn-cli [-d file.wld] -i")
		return 2
	}
	baseReq.Query = strings.Join(pos, " ")

	if explainOnly {
		planStr, err := eng.Explain(baseReq)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, planStr)
		return 0
	}

	sum, err := eng.Search(context.Background(), baseReq)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if err := writeResults(stdout, sum.Results, formatName); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

func loadCLIProfile() *profile.Config {
	cfgPath, err := profile.DefaultConfigPath()
	if err != nil || cfgPath == "" {
		return profile.DefaultConfig()
	}
	cfg, err := profile.Load(cfgPath)
	if err != nil {
		return profile.DefaultConfig()
	}
	_, _ = profile.Migrate(cfg, profile.DefaultMigrationEnv(cfg, false), profile.Version)
	return cfg
}

func openDictionaries(specs []string, cfg *profile.Config) ([]search.DictBinding, func(), error) {
	type dictSpec struct {
		alias string
		path  string
	}
	var resolved []dictSpec
	if len(specs) > 0 {
		for _, s := range specs {
			alias := ""
			p := s
			if eq := strings.IndexByte(s, '='); eq > 0 {
				alias = strings.TrimSpace(s[:eq])
				p = strings.TrimSpace(s[eq+1:])
			}
			// Match registered dictionary names/aliases from config if p does not exist on disk.
			if _, err := os.Stat(p); err != nil && cfg != nil {
				for _, dc := range cfg.Dictionaries {
					if strings.EqualFold(dc.Name, p) || strings.EqualFold(dc.Alias, p) {
						p = dc.Path
						if alias == "" {
							alias = dc.Alias
						}
						break
					}
				}
			}
			if alias == "" {
				alias = profile.DeriveAlias(p)
			}
			resolved = append(resolved, dictSpec{alias: alias, path: p})
		}
	} else if cfg != nil && len(cfg.Dictionaries) > 0 {
		for _, dc := range cfg.Dictionaries {
			if dc.Enabled {
				al := dc.Alias
				if al == "" {
					al = profile.DeriveAlias(dc.Name)
				}
				resolved = append(resolved, dictSpec{alias: al, path: dc.Path})
			}
		}
	} else {
		discovered, _ := profile.DiscoverDictionaries(profile.DefaultSearchDirs(cfg)...)
		for _, p := range discovered {
			resolved = append(resolved, dictSpec{alias: profile.DeriveAlias(p), path: p})
		}
	}

	if len(resolved) == 0 {
		return nil, func() {}, fmt.Errorf("no .wld dictionaries found (pass -d path/to/dict.wld)")
	}

	bindings := make([]search.DictBinding, 0, len(resolved))
	cleanup := func() {
		for _, b := range bindings {
			if b.Dict != nil {
				_ = b.Dict.Close()
			}
		}
	}
	for _, rs := range resolved {
		d, err := wld.Open(rs.path)
		if err != nil {
			cleanup()
			return nil, func() {}, err
		}
		bindings = append(bindings, search.DictBinding{
			Alias: rs.alias,
			Name:  strings.TrimSuffix(filepath.Base(rs.path), filepath.Ext(rs.path)),
			Dict:  d,
		})
	}
	return bindings, cleanup, nil
}

func parseSortMode(name string) (search.SortMode, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "freq":
		return search.SortFreq, true
	case "smart":
		return search.SortSmartBalance, true
	case "alpha":
		return search.SortAlphaAsc, true
	case "alpha-desc":
		return search.SortAlphaDesc, true
	case "len":
		return search.SortLenAsc, true
	case "len-desc":
		return search.SortLenDesc, true
	case "dict":
		return search.SortDict, true
	default:
		return search.SortFreq, false
	}
}

func runDefine(word string, bindings []search.DictBinding, cfg *profile.Config, stdout, stderr io.Writer) int {
	dicts := make([]*wld.Dictionary, len(bindings))
	for i, b := range bindings {
		dicts[i] = b.Dict
	}
	res, err := lookup.Lookup(context.Background(), word, dicts, lookup.Options{
		WebProviders: cfg.WebProviders,
	})
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if len(res.Definitions) == 0 {
		fmt.Fprintf(stdout, "No local definitions for %q.\n", res.Word)
		for _, wl := range res.WebLinks {
			fmt.Fprintf(stdout, "  %s: %s\n", wl.ProviderName, wl.URL)
		}
		return 0
	}
	for _, card := range res.Definitions {
		qual := ""
		if card.Qualifier != "" {
			qual = " (" + card.Qualifier + ")"
		}
		fmt.Fprintf(stdout, "[%s] %s%s: %s\n", card.DictName, card.Headword, qual, card.PlainText)
	}
	return 0
}

func formatResultText(r search.ResultTuple) string {
	words := make([]string, len(r.Slots))
	for i, s := range r.Slots {
		words[i] = s.Word
	}
	line := strings.Join(words, " / ")
	if r.Balance != "" {
		line += " " + r.Balance
	}
	if len(r.Bindings) > 0 {
		parts := make([]string, len(r.Bindings))
		for i, b := range r.Bindings {
			parts[i] = b.Name + "=" + b.Value
		}
		line += " [" + strings.Join(parts, ", ") + "]"
	}
	return line
}

func writeResults(w io.Writer, results []search.ResultTuple, format string) error {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "text":
		for _, r := range results {
			fmt.Fprintln(w, formatResultText(r))
		}
		return nil
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(results)
	case "jsonl":
		enc := json.NewEncoder(w)
		for _, r := range results {
			if err := enc.Encode(r); err != nil {
				return err
			}
		}
		return nil
	case "csv":
		cw := csv.NewWriter(w)
		for _, r := range results {
			row := make([]string, 0, len(r.Slots)+2)
			for _, s := range r.Slots {
				row = append(row, s.Word)
			}
			row = append(row, r.Balance, strconv.FormatUint(uint64(r.JointScore), 10))
			if err := cw.Write(row); err != nil {
				return err
			}
		}
		cw.Flush()
		return cw.Error()
	default:
		return fmt.Errorf("unknown --format %q (expected text, json, jsonl, or csv)", format)
	}
}

func runREPL(eng *search.Engine, req search.Request, cfg *profile.Config, format string, stdin io.Reader, stdout, stderr io.Writer) int {
	fmt.Fprintf(stdout, "Wordlawn %s REPL (%d dictionaries loaded; type :help or :quit)\n", wordlawn.Version, len(req.Dictionaries))
	sc := bufio.NewScanner(stdin)
	for {
		fmt.Fprint(stdout, "wordlawn> ")
		if !sc.Scan() {
			return 0
		}
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, ":") {
			parts := strings.Fields(line)
			switch parts[0] {
			case ":q", ":quit", ":exit":
				return 0
			case ":help":
				fmt.Fprintln(stdout, "Commands: :dicts, :plan <query>, :limit <n>, :sort <mode>, :phrase <on|off>, :def <word>, :quit")
			case ":dicts":
				for _, b := range req.Dictionaries {
					fmt.Fprintf(stdout, "  %s (%s): %d words\n", b.Alias, b.Name, b.Dict.WordCount())
				}
			case ":plan":
				q := strings.TrimSpace(strings.TrimPrefix(line, ":plan"))
				req.Query = q
				if p, err := eng.Explain(req); err != nil {
					fmt.Fprintf(stderr, "error: %v\n", err)
				} else {
					fmt.Fprintln(stdout, p)
				}
			case ":limit":
				if len(parts) == 2 {
					if n, err := strconv.Atoi(parts[1]); err == nil && n >= 0 {
						req.Limit = n
					}
				}
			case ":sort":
				if len(parts) == 2 {
					if m, ok := parseSortMode(parts[1]); ok {
						req.Sort = m
					}
				}
			case ":phrase":
				if len(parts) == 2 {
					req.PhraseMode = parts[1] == "on" || parts[1] == "true" || parts[1] == "1"
				}
			case ":def":
				w := strings.TrimSpace(strings.TrimPrefix(line, ":def"))
				_ = runDefine(w, req.Dictionaries, cfg, stdout, stderr)
			default:
				fmt.Fprintf(stderr, "unknown command %q (type :help)\n", parts[0])
			}
			continue
		}

		req.Query = line
		sum, err := eng.Search(context.Background(), req)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			continue
		}
		_ = writeResults(stdout, sum.Results, format)
	}
}
