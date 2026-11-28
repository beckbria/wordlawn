// Command wordlawn-build compiles plain text, TSV frequency, or Tisane .tsd dictionaries
// into indexed .wld files, and inspects existing .wld dictionary headers and index stats.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"wordlawn"
	"wordlawn/internal/fsutil"
	"wordlawn/pkg/wld"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("wordlawn-build", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		inputPath   string
		outputPath  string
		freqPath    string
		desc        string
		minLen      int
		maxLen      int
		tsvMode     bool
		infoMode    bool
		showVersion bool
	)

	fs.StringVar(&inputPath, "i", "", "Input dictionary file (.txt, .tsv, or .tsd)")
	fs.StringVar(&outputPath, "o", "", "Output .wld dictionary path")
	fs.StringVar(&freqPath, "freq", "", "Optional TSV/whitespace word-frequency overlay file")
	fs.StringVar(&desc, "d", "", "Dictionary description stored in header")
	fs.IntVar(&minLen, "min-len", 1, "Minimum canonical alphabetic word length (1..64)")
	fs.IntVar(&maxLen, "max-len", wld.MaxWordLength, "Maximum canonical alphabetic word length (1..64)")
	fs.BoolVar(&tsvMode, "tsv", false, "Force TSV input parsing")
	fs.BoolVar(&infoMode, "info", false, "Inspect metadata and index stats of one or more .wld files")
	fs.BoolVar(&showVersion, "version", false, "Print wordlawn-build version")

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	if showVersion {
		fmt.Fprintf(stdout, "wordlawn-build %s\n", wordlawn.Version)
		return 0
	}

	pos := fs.Args()
	if bad := fsutil.FindMisplacedFlag(args, pos); bad != "" {
		fmt.Fprintf(stderr, "error: flag %q must appear before positional arguments\n", bad)
		return 2
	}

	if infoMode {
		if len(pos) == 0 {
			fmt.Fprintln(stderr, "error: --info requires one or more .wld file paths")
			return 2
		}
		for _, p := range pos {
			if err := printInfo(p, stdout); err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
		}
		return 0
	}

	if inputPath == "" && len(pos) >= 1 {
		inputPath = pos[0]
		pos = pos[1:]
	}
	if outputPath == "" && len(pos) >= 1 {
		outputPath = pos[0]
		pos = pos[1:]
	}
	if inputPath == "" || outputPath == "" {
		fmt.Fprintln(stderr, "usage: wordlawn-build [-i input] [-o output.wld] [--freq freqs.tsv] [-d desc]")
		fmt.Fprintln(stderr, "       wordlawn-build --info file.wld [...]")
		return 2
	}
	if fsutil.SameFileOrClean(inputPath, outputPath) {
		fmt.Fprintln(stderr, "error: input and output paths must differ")
		return 2
	}

	var (
		entries []wld.EntryInput
		hasFreq bool
		err     error
	)

	if strings.EqualFold(filepath.Ext(inputPath), ".tsd") {
		res, tsdErr := wld.ImportTSDFile(inputPath)
		if tsdErr != nil {
			fmt.Fprintf(stderr, "error: import %q: %v\n", inputPath, tsdErr)
			return 1
		}
		entries = res.Entries
		if desc == "" {
			desc = res.Description
		}
	} else {
		entries, hasFreq, err = wld.ReadWordListFile(inputPath, wld.TextImportOptions{TSV: tsvMode})
		if err != nil {
			fmt.Fprintf(stderr, "error: read %q: %v\n", inputPath, err)
			return 1
		}
	}

	if freqPath != "" {
		fmap, fErr := wld.ReadFreqMapFile(freqPath)
		if fErr != nil {
			fmt.Fprintf(stderr, "error: read frequencies %q: %v\n", freqPath, fErr)
			return 1
		}
		if wld.ApplyFrequencies(entries, fmap) {
			hasFreq = true
		}
	}

	if err := wld.BuildFile(outputPath, entries, wld.BuildOptions{
		Description: desc,
		MinLen:      minLen,
		MaxLen:      maxLen,
		HasFreqs:    hasFreq,
	}); err != nil {
		fmt.Fprintf(stderr, "error: build %q: %v\n", outputPath, err)
		return 1
	}

	if err := printInfo(outputPath, stdout); err != nil {
		fmt.Fprintf(stderr, "error: inspect built %q: %v\n", outputPath, err)
		return 1
	}
	return 0
}

func printInfo(path string, w io.Writer) error {
	d, err := wld.Open(path)
	if err != nil {
		return err
	}
	defer d.Close()

	fmt.Fprintf(w, "File:        %s (%d bytes)\n", path, d.FileSize())
	fmt.Fprintf(w, "Name:        %s\n", d.Name())
	if d.Description() != "" {
		fmt.Fprintf(w, "Description: %s\n", d.Description())
	}
	fmt.Fprintf(w, "Words:       %d (max length %d)\n", d.WordCount(), d.MaxWordLength())
	fmt.Fprintf(w, "Features:    freqs=%v defs=%v\n", d.HasFrequencies(), d.HasDefinitions())
	if fwd := d.ForwardDAFSA(); fwd != nil {
		fmt.Fprintf(w, "ForwardDAWG: %d states, %d edges\n", fwd.NodeCount(), fwd.EdgeCount())
	}
	if rev := d.ReverseDAFSA(); rev != nil {
		fmt.Fprintf(w, "ReverseDAWG: %d states, %d edges\n", rev.NodeCount(), rev.EdgeCount())
	}
	return nil
}
