package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestReleasePkgZipAndTarGz(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "wordlawn")
	if err := os.WriteFile(bin, []byte("ELF"), 0o755); err != nil {
		t.Fatal(err)
	}
	zipOut := filepath.Join(dir, "out.zip")
	if err := run([]string{"-format", "zip", "-out", zipOut, "-bin", bin + "=wordlawn"}); err != nil {
		t.Fatalf("zip run: %v", err)
	}
	zr, err := zip.OpenReader(zipOut)
	if err != nil {
		t.Fatalf("zip.OpenReader: %v", err)
	}
	defer zr.Close()
	if len(zr.File) != 1 || zr.File[0].Name != "wordlawn" {
		t.Fatalf("unexpected zip entries: %+v", zr.File)
	}

	tgzOut := filepath.Join(dir, "out.tar.gz")
	if err := run([]string{"-format", "tar.gz", "-out", tgzOut, "-bin", bin + "=wordlawn"}); err != nil {
		t.Fatalf("tar.gz run: %v", err)
	}
	if info, err := os.Stat(tgzOut); err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty tar.gz: %v", err)
	}
}
