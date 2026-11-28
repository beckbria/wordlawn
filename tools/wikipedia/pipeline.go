package main

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// EnsureOutputFilename guarantees the output path includes the dump date and
// ends with ".wld" by default (or ".tsv" when tsvOnly is true).
func EnsureOutputFilename(requested, wikiPrefix, date string, tsvOnly bool) string {
	if wikiPrefix == "" {
		wikiPrefix = "wikipedia"
	}
	if date == "" {
		date = "unknown"
	}
	wantExt := ".wld"
	defaultName := fmt.Sprintf("%s-%s.wld", wikiPrefix, date)
	if tsvOnly {
		wantExt = ".tsv"
		defaultName = fmt.Sprintf("%s-%s.tsv", wikiPrefix, date)
	}
	if strings.TrimSpace(requested) == "" {
		return defaultName
	}

	dir := filepath.Dir(requested)
	base := filepath.Base(requested)

	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if ext == "" || !strings.EqualFold(ext, wantExt) {
		if ext != "" && !strings.EqualFold(ext, ".tsv") && !strings.EqualFold(ext, ".txt") && !strings.EqualFold(ext, ".wld") {
			stem = base
		}
		ext = wantExt
	}
	if !strings.Contains(stem, date) {
		stem = fmt.Sprintf("%s-%s", stem, date)
	}
	return filepath.Join(dir, stem+ext)
}

// RunSequentialDownloadPipeline downloads Wikimedia dump shards strictly one file at a time
// (never in parallel), processes each shard immediately, and deletes it before downloading
// the next unless keepFiles is true.
func RunSequentialDownloadPipeline(
	ctx context.Context,
	client *WikimediaClient,
	urls []string,
	workDir string,
	acc *CorpusAccumulator,
	keepFiles bool,
	logOut io.Writer,
) (int64, error) {
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return 0, err
	}

	var totalPages int64
	for i, rawURL := range urls {
		if err := ctx.Err(); err != nil {
			return totalPages, err
		}

		destPath := filepath.Join(workDir, shardFileName(i, rawURL))
		if logOut != nil {
			fmt.Fprintf(logOut, "Downloading [%d/%d]: %s\n", i+1, len(urls), rawURL)
		}
		if err := client.DownloadFile(ctx, rawURL, destPath); err != nil {
			return totalPages, err
		}

		if logOut != nil {
			fmt.Fprintf(logOut, "Processing  [%d/%d]: %s\n", i+1, len(urls), filepath.Base(destPath))
		}
		n, procErr := acc.ProcessDumpFile(ctx, destPath)

		if !keepFiles {
			if rmErr := os.Remove(destPath); rmErr != nil && !os.IsNotExist(rmErr) && procErr == nil {
				procErr = fmt.Errorf("failed deleting processed shard %s: %w", destPath, rmErr)
			}
		}
		if procErr != nil {
			return totalPages, procErr
		}
		totalPages += n
	}
	return totalPages, nil
}

func shardFileName(index int, rawURL string) string {
	u, err := url.Parse(rawURL)
	if err == nil {
		base := path.Base(u.Path)
		if base != "" && base != "/" && base != "." {
			return fmt.Sprintf("%04d-%s", index, base)
		}
	}
	return fmt.Sprintf("shard-%04d.dump", index)
}
