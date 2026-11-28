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
	"regexp"
	"strings"
	"syscall"
	"time"

	"wordlawn/pkg/wld"
)

type wordnetConfig struct {
	outputPath  string
	workDir     string
	freqPath    string
	keepDump    bool
	keepTxt     bool
	txtOnly     bool
	noDefs      bool
	minLen      int
	maxLen      int
	description string
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(runContext(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	return runContext(context.Background(), args, stdout, stderr)
}

func runContext(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("wordlawn-wordnet", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		inputPath string
		sourceURL string
		cfg       wordnetConfig
	)

	fs.StringVar(&inputPath, "i", "", "Local already-downloaded WordNet LMF XML dump file (.xml.gz or .xml)")
	fs.StringVar(&inputPath, "input", "", "Local already-downloaded WordNet LMF XML dump file (.xml.gz or .xml)")
	fs.StringVar(&sourceURL, "u", "", "Remote WordNet downloads page or direct dump URL (default: "+DefaultDownloadsURL+")")
	fs.StringVar(&sourceURL, "url", "", "Remote WordNet downloads page or direct dump URL (default: "+DefaultDownloadsURL+")")
	fs.StringVar(&cfg.outputPath, "o", "", "Output .wld path (or .txt with --txt-only; defaults to <dump-basename>.wld)")
	fs.StringVar(&cfg.outputPath, "output", "", "Output .wld path (or .txt with --txt-only; defaults to <dump-basename>.wld)")
	fs.StringVar(&cfg.workDir, "work-dir", "", "Directory for downloaded dump file and temporary staging files")
	fs.StringVar(&cfg.freqPath, "freq", "", "Optional TSV/whitespace frequency table to overlay onto WordNet entries")
	fs.BoolVar(&cfg.keepDump, "keep-dump", false, "Preserve downloaded dump file after processing instead of deleting")
	fs.BoolVar(&cfg.noDefs, "no-defs", false, "Omit WordNet synset definitions from the compiled .wld dictionary")
	fs.IntVar(&cfg.minLen, "min-len", 1, "Minimum canonical letter length")
	fs.IntVar(&cfg.maxLen, "max-len", wld.MaxWordLength, "Maximum canonical letter length")
	fs.StringVar(&cfg.description, "desc", "", "Dictionary description stored in the .wld header")
	fs.BoolVar(&cfg.keepTxt, "keep-txt", false, "Keep intermediate .txt word list alongside the .wld output")
	fs.BoolVar(&cfg.txtOnly, "txt-only", false, "Write only the .txt word list without compiling a .wld dictionary")

	fs.Usage = func() {
		fmt.Fprintf(stderr, "Wordlawn Open English WordNet Dictionary Generator\n\n")
		fmt.Fprintf(stderr, "Extracts lemmas, inflected forms, and synset definitions from Open English\n")
		fmt.Fprintf(stderr, "WordNet LMF XML dumps and compiles a Wordlawn .wld dictionary.\n\n")
		fmt.Fprintf(stderr, "Usage:\n")
		fmt.Fprintf(stderr, "  wordlawn-wordnet [options] [local-dump-file | remote-url]\n\n")
		fmt.Fprintf(stderr, "Examples:\n")
		fmt.Fprintf(stderr, "  wordlawn-wordnet                                       # Download latest OEWN (preferring plus) and build .wld\n")
		fmt.Fprintf(stderr, "  wordlawn-wordnet english-wordnet-2025-plus.xml.gz      # Build from a local dump with embedded definitions\n")
		fmt.Fprintf(stderr, "  wordlawn-wordnet --freq wiki.tsv english-wordnet-2025-plus.xml.gz\n\n")
		fmt.Fprintf(stderr, "Options:\n")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	for _, arg := range fs.Args() {
		if strings.HasPrefix(arg, "http://") || strings.HasPrefix(arg, "https://") {
			if sourceURL != "" {
				fmt.Fprintln(stderr, "wordlawn-wordnet: multiple URLs specified")
				return 2
			}
			sourceURL = arg
		} else {
			if inputPath != "" {
				fmt.Fprintln(stderr, "wordlawn-wordnet: multiple input files specified")
				return 2
			}
			inputPath = arg
		}
	}

	if inputPath != "" && sourceURL != "" {
		fmt.Fprintln(stderr, "wordlawn-wordnet: specify either a local dump file or a remote URL, not both")
		return 2
	}

	if inputPath != "" {
		return runLocal(ctx, inputPath, cfg, stdout, stderr)
	}

	if sourceURL == "" {
		sourceURL = DefaultDownloadsURL
	}
	return runRemote(ctx, sourceURL, cfg, stdout, stderr)
}

func runLocal(ctx context.Context, inputPath string, cfg wordnetConfig, stdout, stderr io.Writer) int {
	info, err := os.Stat(inputPath)
	if err != nil {
		fmt.Fprintf(stderr, "wordlawn-wordnet: cannot access %q: %v\n", inputPath, err)
		return 1
	}
	if info.IsDir() {
		fmt.Fprintf(stderr, "wordlawn-wordnet: %q is a directory, expected a dump file\n", inputPath)
		return 1
	}

	dumpBase := DeriveDumpBase(inputPath)
	finalOut := DeriveOutputFilename(inputPath, cfg.outputPath, cfg.txtOnly)
	return extractAndBuild(ctx, inputPath, dumpBase, finalOut, cfg, stdout, stderr)
}

func runRemote(ctx context.Context, sourceURL string, cfg wordnetConfig, stdout, stderr io.Writer) int {
	client := NewWordnetClient()
	fmt.Fprintf(stdout, "Checking %s for latest Open English WordNet dump...\n", sourceURL)
	cand, err := client.ResolveDumpURL(ctx, sourceURL)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return 130
		}
		fmt.Fprintf(stderr, "wordlawn-wordnet: %v\n", err)
		return 1
	}

	dumpBase := DeriveDumpBase(cand.Filename)
	finalOut := DeriveOutputFilename(cand.Filename, cfg.outputPath, cfg.txtOnly)

	dlDir := cfg.workDir
	createdTemp := false
	if dlDir == "" {
		if cfg.keepDump {
			dlDir = "."
		} else {
			dlDir, err = os.MkdirTemp("", "wordlawn-wordnet-*")
			if err != nil {
				fmt.Fprintf(stderr, "wordlawn-wordnet: failed creating temp directory: %v\n", err)
				return 1
			}
			createdTemp = true
		}
	}
	if createdTemp {
		defer os.RemoveAll(dlDir)
	}

	destPath := filepath.Join(dlDir, cand.Filename)
	fmt.Fprintf(stdout, "Downloading %s...\n", cand.URL)
	if err := client.DownloadFile(ctx, cand.URL, destPath); err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return 130
		}
		fmt.Fprintf(stderr, "wordlawn-wordnet: %v\n", err)
		return 1
	}
	if !cfg.keepDump && !createdTemp {
		defer os.Remove(destPath)
	}

	return extractAndBuild(ctx, destPath, dumpBase, finalOut, cfg, stdout, stderr)
}

func extractAndBuild(
	ctx context.Context,
	inputPath, dumpBase, finalOut string,
	cfg wordnetConfig,
	stdout, stderr io.Writer,
) int {
	includeDefs := !cfg.noDefs
	extractStart := time.Now()
	fmt.Fprintf(stdout, "Extracting words and definitions from %s...\n", inputPath)
	entries, err := ExtractEntriesFromFile(ctx, inputPath, includeDefs)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return 130
		}
		fmt.Fprintf(stderr, "wordlawn-wordnet: %v\n", err)
		return 1
	}

	defCount := 0
	for _, e := range entries {
		defCount += len(e.Definitions)
	}
	fmt.Fprintf(stdout, "Extracted %d unique entries (%d definitions in %s)\n",
		len(entries), defCount, time.Since(extractStart).Round(time.Millisecond))

	if cfg.txtOnly || cfg.keepTxt {
		txtPath := finalOut
		if !cfg.txtOnly {
			txtPath = strings.TrimSuffix(finalOut, filepath.Ext(finalOut)) + ".txt"
		}
		if err := writeWordListTxt(txtPath, entries); err != nil {
			fmt.Fprintf(stderr, "wordlawn-wordnet: write word list: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Wrote %d words to %s\n", len(entries), txtPath)
		if cfg.txtOnly {
			return 0
		}
	}

	hasFreqs := false
	if strings.TrimSpace(cfg.freqPath) != "" {
		freqs, err := wld.ReadFreqMapFile(cfg.freqPath)
		if err != nil {
			fmt.Fprintf(stderr, "wordlawn-wordnet: read --freq %q: %v\n", cfg.freqPath, err)
			return 1
		}
		hasFreqs = wld.ApplyFrequencies(entries, freqs)
	}

	desc := strings.TrimSpace(cfg.description)
	if desc == "" {
		desc = defaultDescription(dumpBase)
	}

	buildOpts := wld.BuildOptions{
		Description: desc,
		MinLen:      cfg.minLen,
		MaxLen:      cfg.maxLen,
		HasFreqs:    hasFreqs,
	}

	buildStart := time.Now()
	if err := wld.BuildFile(finalOut, entries, buildOpts); err != nil {
		fmt.Fprintf(stderr, "wordlawn-wordnet: dictionary build failed: %v\n", err)
		return 1
	}

	info, _ := os.Stat(finalOut)
	var size int64
	if info != nil {
		size = info.Size()
	}
	fmt.Fprintf(stdout, "Built %s (%d bytes, %d entries, hasFreqs=%v, defs=%v in %s)\n",
		finalOut, size, len(entries), hasFreqs, includeDefs && defCount > 0, time.Since(buildStart).Round(time.Millisecond))
	return 0
}

func writeWordListTxt(path string, entries []wld.EntryInput) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	bw := bufio.NewWriterSize(f, 256*1024)
	for _, e := range entries {
		if _, err := bw.WriteString(e.Display); err != nil {
			_ = f.Close()
			return err
		}
		if err := bw.WriteByte('\n'); err != nil {
			_ = f.Close()
			return err
		}
	}
	if err := bw.Flush(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

var wordnetVersionRe = regexp.MustCompile(`(?:^|[^0-9])([0-9]{4}(?:\.[0-9]+)*)(?:[^0-9]|$)`)

func extractWordnetVersion(dumpBase string) string {
	if m := wordnetVersionRe.FindStringSubmatch(dumpBase); m != nil {
		return m[1]
	}
	return dumpBase
}

func defaultDescription(dumpBase string) string {
	return fmt.Sprintf("English WordNet %s\nUsed under the terms of the CC-BY 4.0 license https://creativecommons.org/licenses/by/4.0/", extractWordnetVersion(dumpBase))
}
