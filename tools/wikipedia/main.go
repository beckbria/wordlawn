package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"wordlawn/pkg/wld"
)

type wikiConfig struct {
	mode         string
	outputPath   string
	workDir      string
	dateOverride string
	keepDump     bool
	keepTSV      bool
	tsvOnly      bool
	includeDefs  bool
	keepDisambig bool
	minCount     uint64
	maxEntries   int
	minLen       int
	maxLen       int
	maxVocab     int
	description  string
	contactURL   string
	contactEmail string
	requestDelay time.Duration
	yes          bool
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(runContext(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return runContext(context.Background(), args, stdin, stdout, stderr)
}

func runContext(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("wordlawn-wiki", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		inputFlag   string
		sourceURL   string
		minCountSet bool
		cfg         wikiConfig
	)

	fs.StringVar(&inputFlag, "i", "", "Local already-downloaded dump file(s), comma-separated")
	fs.StringVar(&inputFlag, "input", "", "Local already-downloaded dump file(s), comma-separated")
	fs.StringVar(&sourceURL, "u", "", "Remote Wikimedia dump URL or index URL (default: "+DefaultFullDumpURL+" in full mode)")
	fs.StringVar(&sourceURL, "url", "", "Remote Wikimedia dump URL or index URL (default: "+DefaultFullDumpURL+" in full mode)")
	fs.StringVar(&cfg.mode, "mode", modeFull, "Extraction mode: 'full' (pages-articles XML with corpus/wikilink frequencies) or 'titles' (pagetitles only)")
	fs.StringVar(&cfg.outputPath, "o", "", "Output .wld path (or .tsv with --tsv-only; dump date is enforced)")
	fs.StringVar(&cfg.outputPath, "output", "", "Output .wld path (or .tsv with --tsv-only; dump date is enforced)")
	fs.StringVar(&cfg.workDir, "work-dir", "", "Directory for temporary downloaded dump shards")
	fs.StringVar(&cfg.dateOverride, "date", "", "Override dump date (YYYYMMDD) for output filename")
	fs.BoolVar(&cfg.keepDump, "keep-dump", false, "Preserve downloaded dump shard(s) after processing instead of deleting")
	fs.BoolVar(&cfg.keepTSV, "keep-tsv", false, "Keep intermediate ranked TSV file alongside the .wld output")
	fs.BoolVar(&cfg.tsvOnly, "tsv-only", false, "Write only the ranked TSV file without compiling a .wld dictionary")
	fs.BoolVar(&cfg.includeDefs, "defs", false, "Include cleaned lead-sentence article summaries as .wld definitions (full mode only)")
	fs.BoolVar(&cfg.keepDisambig, "keep-disambig", false, "Keep trailing parenthetical disambiguators like 'Mercury (planet)' in full mode")
	fs.Uint64Var(&cfg.minCount, "min-count", 0, "Minimum occurrence count to include (default: 2 in full mode, 1 in titles mode)")
	fs.IntVar(&cfg.maxEntries, "max-entries", 0, "Optional cap on top-ranked entries kept (0 = unlimited)")
	fs.IntVar(&cfg.minLen, "min-len", 1, "Minimum canonical letter length")
	fs.IntVar(&cfg.maxLen, "max-len", wld.MaxWordLength, "Maximum canonical letter length")
	fs.IntVar(&cfg.maxVocab, "max-vocab", 8_000_000, "Maximum in-memory vocabulary size before pruning singleton body tokens")
	fs.StringVar(&cfg.description, "desc", "", "Dictionary description stored in the .wld header")
	fs.StringVar(&cfg.contactURL, "contact-url", "", "Contact URL for Wikimedia User-Agent header (prompts if omitted)")
	fs.StringVar(&cfg.contactEmail, "contact-email", "", "Contact email for Wikimedia User-Agent header (prompts if omitted)")
	fs.DurationVar(&cfg.requestDelay, "delay", time.Second, "Polite delay between consecutive Wikimedia HTTP requests")
	fs.BoolVar(&cfg.yes, "y", false, "Skip interactive download confirmation prompt")

	fs.Usage = func() {
		fmt.Fprintf(stderr, "Wordlawn Wikipedia Dictionary Generator\n\n")
		fmt.Fprintf(stderr, "Builds a frequency-weighted Wordlawn (.wld) dictionary from full Wikimedia\n")
		fmt.Fprintf(stderr, "latest-revision article dumps (pages-articles*.xml*.bz2) or pagetitles dumps.\n")
		fmt.Fprintf(stderr, "Complies with Wikimedia Terms of Use: identifying User-Agent and strictly\n")
		fmt.Fprintf(stderr, "one sequential HTTP download at a time.\n\n")
		fmt.Fprintf(stderr, "Usage:\n")
		fmt.Fprintf(stderr, "  wordlawn-wiki [options] [local-dump-file... | remote-url]\n\n")
		fmt.Fprintf(stderr, "Examples:\n")
		fmt.Fprintf(stderr, "  wordlawn-wiki                                          # Download latest enwiki pages-articles shards sequentially\n")
		fmt.Fprintf(stderr, "  wordlawn-wiki --mode titles                            # Fast title-only build from pagetitles dump\n")
		fmt.Fprintf(stderr, "  wordlawn-wiki enwiki-20261101-pages-articles1.xml-p1p41242.bz2\n")
		fmt.Fprintf(stderr, "  wordlawn-wiki --max-entries 250000 --defs enwiki-20261101-pages-articles.xml.bz2\n\n")
		fmt.Fprintf(stderr, "Options:\n")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	fs.Visit(func(f *flag.Flag) {
		if f.Name == "min-count" {
			minCountSet = true
		}
	})

	cfg.mode = strings.ToLower(strings.TrimSpace(cfg.mode))
	if cfg.mode != modeFull && cfg.mode != modeTitles {
		fmt.Fprintf(stderr, "wordlawn-wiki: invalid --mode %q (want 'full' or 'titles')\n", cfg.mode)
		return 2
	}
	if !minCountSet {
		if cfg.mode == modeFull {
			cfg.minCount = 2
		} else {
			cfg.minCount = 1
		}
	}

	var localFiles []string
	if inputFlag != "" {
		for _, part := range strings.Split(inputFlag, ",") {
			p := strings.TrimSpace(part)
			if p != "" {
				localFiles = append(localFiles, p)
			}
		}
	}
	for _, arg := range fs.Args() {
		if strings.HasPrefix(arg, "http://") || strings.HasPrefix(arg, "https://") {
			if sourceURL != "" {
				fmt.Fprintln(stderr, "wordlawn-wiki: multiple URLs specified")
				return 2
			}
			sourceURL = arg
		} else {
			localFiles = append(localFiles, arg)
		}
	}

	if len(localFiles) > 0 && sourceURL != "" {
		fmt.Fprintln(stderr, "wordlawn-wiki: specify either local dump file(s) or a remote URL, not both")
		return 2
	}

	if len(localFiles) > 0 {
		return runLocal(ctx, localFiles, cfg, stdout, stderr)
	}

	if sourceURL == "" {
		if cfg.mode == modeTitles {
			sourceURL = DefaultPageTitlesURL
		} else {
			sourceURL = DefaultFullDumpURL
		}
	}
	return runRemote(ctx, sourceURL, cfg, stdin, stdout, stderr)
}

func runLocal(ctx context.Context, files []string, cfg wikiConfig, stdout, stderr io.Writer) int {
	date := strings.TrimSpace(cfg.dateOverride)
	prefix := ""
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil {
			fmt.Fprintf(stderr, "wordlawn-wiki: cannot access %q: %v\n", f, err)
			return 1
		}
		if info.IsDir() {
			fmt.Fprintf(stderr, "wordlawn-wiki: %q is a directory, expected a dump file\n", f)
			return 1
		}
		if date == "" {
			date = ExtractDateFromStrings(filepath.Base(f))
		}
		if prefix == "" {
			prefix = extractWikiPrefix(filepath.Base(f))
		}
	}
	if date == "" {
		if info, err := os.Stat(files[0]); err == nil {
			date = info.ModTime().UTC().Format("20060102")
		} else {
			date = time.Now().UTC().Format("20060102")
		}
	}

	finalOut := EnsureOutputFilename(cfg.outputPath, prefix, date, cfg.tsvOnly)
	acc := NewCorpusAccumulator(cfg.mode, cfg.includeDefs, cfg.keepDisambig, cfg.minLen, cfg.maxLen, cfg.maxVocab)

	start := time.Now()
	var totalPages int64
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return 130
		}
		fmt.Fprintf(stdout, "Processing %s (%s mode)...\n", f, cfg.mode)
		n, err := acc.ProcessDumpFile(ctx, f)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				return 130
			}
			fmt.Fprintf(stderr, "wordlawn-wiki: %v\n", err)
			return 1
		}
		totalPages += n
	}

	fmt.Fprintf(stdout, "Processed %d pages (%d redirects, %d tokens, %d wikilinks in %s)\n",
		totalPages, acc.redirects, acc.tokensSeen, acc.linksSeen, time.Since(start).Round(time.Millisecond))

	return finishBuild(finalOut, date, cfg, acc, stdout, stderr)
}

func runRemote(
	ctx context.Context,
	sourceURL string,
	cfg wikiConfig,
	stdin io.Reader,
	stdout, stderr io.Writer,
) int {
	if IsHistoryDumpURL(sourceURL) {
		fmt.Fprintf(stderr, "wordlawn-wiki: refusing full-history dump %q (only latest-revision dumps are allowed)\n", sourceURL)
		return 2
	}

	inReader := bufio.NewReader(stdin)
	ua, err := resolveUserAgent(cfg.contactURL, cfg.contactEmail, inReader, stdout)
	if err != nil {
		fmt.Fprintf(stderr, "wordlawn-wiki: %v\n", err)
		return 1
	}

	client := NewWikimediaClient(ua)
	client.RequestDelay = cfg.requestDelay
	fmt.Fprintf(stdout, "Checking %s (%s mode)...\n", sourceURL, cfg.mode)
	plan, err := client.ResolveDumpURLs(ctx, sourceURL, cfg.mode)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return 130
		}
		fmt.Fprintf(stderr, "wordlawn-wiki: %v\n", err)
		return 1
	}

	if strings.TrimSpace(cfg.dateOverride) != "" {
		plan.Date = strings.TrimSpace(cfg.dateOverride)
	}
	finalOut := EnsureOutputFilename(cfg.outputPath, plan.WikiPrefix, plan.Date, cfg.tsvOnly)

	if !cfg.yes {
		confirmed, err := ConfirmDownload(inReader, stdout, plan, finalOut)
		if err != nil {
			fmt.Fprintf(stderr, "wordlawn-wiki: failed reading confirmation: %v\n", err)
			return 1
		}
		if !confirmed {
			fmt.Fprintln(stdout, "Download cancelled by user.")
			return 0
		}
	}

	tempWorkDir := cfg.workDir
	createdTemp := false
	if tempWorkDir == "" {
		if cfg.keepDump {
			tempWorkDir = "downloads"
		} else {
			tempWorkDir, err = os.MkdirTemp("", "wordlawn-wiki-*")
			if err != nil {
				fmt.Fprintf(stderr, "wordlawn-wiki: failed creating temp directory: %v\n", err)
				return 1
			}
			createdTemp = true
		}
	}
	if createdTemp {
		defer os.RemoveAll(tempWorkDir)
	}

	acc := NewCorpusAccumulator(cfg.mode, cfg.includeDefs, cfg.keepDisambig, cfg.minLen, cfg.maxLen, cfg.maxVocab)
	start := time.Now()
	totalPages, err := RunSequentialDownloadPipeline(ctx, client, plan.URLs, tempWorkDir, acc, cfg.keepDump, stdout)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return 130
		}
		fmt.Fprintf(stderr, "wordlawn-wiki: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Processed %d pages (%d redirects, %d tokens, %d wikilinks in %s)\n",
		totalPages, acc.redirects, acc.tokensSeen, acc.linksSeen, time.Since(start).Round(time.Millisecond))

	return finishBuild(finalOut, plan.Date, cfg, acc, stdout, stderr)
}

func resolveUserAgent(contactURL, contactEmail string, r *bufio.Reader, out io.Writer) (string, error) {
	if strings.TrimSpace(contactURL) != "" || strings.TrimSpace(contactEmail) != "" {
		u, err := ValidateURL(contactURL)
		if err != nil {
			return "", fmt.Errorf("--contact-url: %w", err)
		}
		e, err := ValidateEmail(contactEmail)
		if err != nil {
			return "", fmt.Errorf("--contact-email: %w", err)
		}
		return FormatUserAgent(u, e), nil
	}
	return PromptUserAgent(r, out)
}

func finishBuild(finalOut, date string, cfg wikiConfig, acc *CorpusAccumulator, stdout, stderr io.Writer) int {
	hasFreqs := cfg.mode == modeFull
	ranked, maxCount := acc.Finalize(cfg.minCount, cfg.maxEntries)
	if len(ranked) == 0 {
		fmt.Fprintln(stderr, "wordlawn-wiki: no dictionary entries matched filters")
		return 1
	}

	if cfg.tsvOnly || cfg.keepTSV {
		tsvPath := finalOut
		if !cfg.tsvOnly {
			tsvPath = strings.TrimSuffix(finalOut, filepath.Ext(finalOut)) + ".tsv"
		}
		if dir := filepath.Dir(tsvPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				fmt.Fprintf(stderr, "wordlawn-wiki: create output dir: %v\n", err)
				return 1
			}
		}
		if err := WriteTSV(tsvPath, ranked, hasFreqs); err != nil {
			fmt.Fprintf(stderr, "wordlawn-wiki: write TSV: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Wrote %d entries to %s\n", len(ranked), tsvPath)
		if cfg.tsvOnly {
			return 0
		}
	}

	desc := strings.TrimSpace(cfg.description)
	if desc == "" {
		desc = defaultDescription(cfg.mode, date)
	}
	wldEntries := BuildWLDEntries(ranked, maxCount, hasFreqs)
	buildOpts := wld.BuildOptions{
		Description: desc,
		MinLen:      cfg.minLen,
		MaxLen:      cfg.maxLen,
		HasFreqs:    hasFreqs,
	}

	buildStart := time.Now()
	if err := wld.BuildFile(finalOut, wldEntries, buildOpts); err != nil {
		fmt.Fprintf(stderr, "wordlawn-wiki: dictionary build failed: %v\n", err)
		return 1
	}
	info, _ := os.Stat(finalOut)
	var size int64
	if info != nil {
		size = info.Size()
	}
	fmt.Fprintf(stdout, "Built %s (%d bytes, %d entries, hasFreqs=%v, defs=%v in %s)\n",
		finalOut, size, len(wldEntries), hasFreqs, cfg.includeDefs, time.Since(buildStart).Round(time.Millisecond))
	return 0
}

func defaultDescription(mode, date string) string {
	if mode == modeTitles {
		return fmt.Sprintf("Wikipedia English article titles (%s)\nReleased under CC-BY-SA https://creativecommons.org/licenses/by-sa/4.0/", formatISODate(date))
	}
	return fmt.Sprintf("Wikipedia English corpus & article titles (%s)\nReleased under CC-BY-SA https://creativecommons.org/licenses/by-sa/4.0/", formatISODate(date))
}

func formatISODate(date string) string {
	d := strings.TrimSpace(date)
	if len(d) == 8 {
		allDigits := true
		for i := 0; i < 8; i++ {
			if d[i] < '0' || d[i] > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			return d[0:4] + "-" + d[4:6] + "-" + d[6:8]
		}
	}
	if d == "" {
		return "unknown"
	}
	return d
}
