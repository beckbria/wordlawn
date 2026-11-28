package mmap

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenAndClose(t *testing.T) {
	t.Run("maps regular file read-only", func(t *testing.T) {
		dir := t.TempDir()
		p := filepath.Join(dir, "sample.bin")
		want := []byte("WLD1-wordlawn-mmap-test-payload")
		if err := os.WriteFile(p, want, 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		reg, err := Open(p)
		if err != nil {
			t.Fatalf("Open: %v", err)
		}
		if reg.Len() != len(want) {
			t.Fatalf("Len() = %d, want %d", reg.Len(), len(want))
		}
		if !bytes.Equal(reg.Bytes(), want) {
			t.Fatalf("Bytes() = %q, want %q", reg.Bytes(), want)
		}
		if err := reg.Close(); err != nil {
			t.Fatalf("first Close: %v", err)
		}
		if err := reg.Close(); err != nil {
			t.Fatalf("second Close: %v", err)
		}
		if reg.Len() != 0 {
			t.Fatalf("Len() after Close = %d, want 0", reg.Len())
		}
	})

	t.Run("empty file maps cleanly", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "empty.bin")
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		reg, err := Open(p)
		if err != nil {
			t.Fatalf("Open empty: %v", err)
		}
		defer reg.Close()
		if reg.Len() != 0 {
			t.Fatalf("Len() = %d, want 0", reg.Len())
		}
	})

	t.Run("rejects directory and missing file", func(t *testing.T) {
		dir := t.TempDir()
		if _, err := Open(dir); err == nil {
			t.Fatal("expected error opening directory")
		}
		if _, err := Open(filepath.Join(dir, "missing.bin")); err == nil {
			t.Fatal("expected error opening missing file")
		}
	})

	t.Run("FromBytes wraps slice safely", func(t *testing.T) {
		src := []byte{1, 2, 3, 4}
		reg := FromBytes(src)
		if !bytes.Equal(reg.Bytes(), src) {
			t.Fatalf("Bytes() = %v, want %v", reg.Bytes(), src)
		}
		if err := reg.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	})
}
