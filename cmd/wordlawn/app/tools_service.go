package app

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"wordlawn/internal/fsutil"
	"wordlawn/pkg/wld"
)

// BuildDictionaryRequest configures compiling a .txt, .tsv, or .tsd source into a .wld dictionary.
type BuildDictionaryRequest struct {
	InputPath   string `json:"inputPath"`
	OutputPath  string `json:"outputPath"`
	FreqPath    string `json:"freqPath"`
	Description string `json:"description"`
	MinLen      int    `json:"minLen"`
	MaxLen      int    `json:"maxLen"`
	TSV         bool   `json:"tsv"`
	AddToList   bool   `json:"addToList"`
}

// BuildDictionaryResult summarizes a completed .wld compilation.
type BuildDictionaryResult struct {
	OutputPath     string `json:"outputPath"`
	WordCount      uint32 `json:"wordCount"`
	FileSize       int64  `json:"fileSize"`
	HasFrequencies bool   `json:"hasFrequencies"`
	HasDefinitions bool   `json:"hasDefinitions"`
}

// ToolsService provides GUI dictionary building utilities (.txt/.tsv/.tsd -> .wld).
type ToolsService struct {
	state *State
}

// NewToolsService creates a ToolsService backed by state.
func NewToolsService(state *State) *ToolsService {
	return &ToolsService{state: state}
}

// BrowseInputDictionarySource opens a native file picker for .txt, .tsv, or .tsd sources.
func (ts *ToolsService) BrowseInputDictionarySource(ctx context.Context) (string, error) {
	if err := ts.state.checkHostIOAllowed("browsing host files"); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return ts.state.Bridge().PickInputSourceFile()
}

// BrowseFrequencyFile opens a native file picker for an optional TSV frequency overlay.
func (ts *ToolsService) BrowseFrequencyFile(ctx context.Context) (string, error) {
	if err := ts.state.checkHostIOAllowed("browsing host files"); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return ts.state.Bridge().PickFrequencyFile()
}

// BrowseSaveWLDFile opens a native save dialog for the compiled .wld output file.
func (ts *ToolsService) BrowseSaveWLDFile(ctx context.Context, defaultPath string) (string, error) {
	if err := ts.state.checkHostIOAllowed("choosing host save paths"); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	dir, name := "", "dictionary.wld"
	if strings.TrimSpace(defaultPath) != "" {
		dir = filepath.Dir(defaultPath)
		base := strings.TrimSuffix(filepath.Base(defaultPath), filepath.Ext(defaultPath))
		if base != "" {
			name = base + ".wld"
		}
	}
	return ts.state.Bridge().PickSaveDictionaryFile(dir, name)
}

// BuildDictionary compiles req.InputPath into req.OutputPath atomically and optionally registers it.
func (ts *ToolsService) BuildDictionary(ctx context.Context, req BuildDictionaryRequest) (*BuildDictionaryResult, error) {
	if err := ts.state.checkHostIOAllowed("building dictionary files on the host"); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	inPath := strings.TrimSpace(req.InputPath)
	outPath := strings.TrimSpace(req.OutputPath)
	if inPath == "" || outPath == "" {
		return nil, fmt.Errorf("inputPath and outputPath are required")
	}
	if fsutil.SameFileOrClean(inPath, outPath) {
		return nil, fmt.Errorf("input and output paths must differ")
	}

	ts.state.Bridge().EmitEvent(EventBuildProgress, "Reading source dictionary...")
	var (
		entries []wld.EntryInput
		hasFreq bool
		desc    = req.Description
		err     error
	)
	if strings.EqualFold(filepath.Ext(inPath), ".tsd") {
		res, tsdErr := wld.ImportTSDFile(inPath)
		if tsdErr != nil {
			return nil, fmt.Errorf("import .tsd: %w", tsdErr)
		}
		entries = res.Entries
		if desc == "" {
			desc = res.Description
		}
	} else {
		entries, hasFreq, err = wld.ReadWordListFile(inPath, wld.TextImportOptions{TSV: req.TSV})
		if err != nil {
			return nil, fmt.Errorf("read word list: %w", err)
		}
	}

	if fp := strings.TrimSpace(req.FreqPath); fp != "" {
		ts.state.Bridge().EmitEvent(EventBuildProgress, "Applying frequency table...")
		fmap, fErr := wld.ReadFreqMapFile(fp)
		if fErr != nil {
			return nil, fmt.Errorf("read frequency file: %w", fErr)
		}
		if wld.ApplyFrequencies(entries, fmap) {
			hasFreq = true
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ts.state.Bridge().EmitEvent(EventBuildProgress, "Compiling .wld DAFSA and CSR indexes...")
	if err := wld.BuildFile(outPath, entries, wld.BuildOptions{
		Description: desc,
		MinLen:      req.MinLen,
		MaxLen:      req.MaxLen,
		HasFreqs:    hasFreq,
	}); err != nil {
		return nil, err
	}

	d, err := wld.Open(outPath)
	if err != nil {
		return nil, err
	}
	res := &BuildDictionaryResult{
		OutputPath:     outPath,
		WordCount:      d.WordCount(),
		FileSize:       d.FileSize(),
		HasFrequencies: d.HasFrequencies(),
		HasDefinitions: d.HasDefinitions(),
	}
	_ = d.Close()

	if req.AddToList {
		ds := NewDictionaryService(ts.state)
		_, _ = ds.addDictionaryPaths([]string{outPath})
	}
	ts.state.Bridge().EmitEvent(EventBuildProgress, "Done")
	return res, nil
}
