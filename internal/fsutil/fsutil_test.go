package fsutil

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWriteFileAtomic(t *testing.T) {
	t.Run("public write and atomic overwrite", func(t *testing.T) {
		dir := t.TempDir()
		out := filepath.Join(dir, "nested", "out.txt")

		if err := WritePublicBytes(out, []byte("first\n")); err != nil {
			t.Fatalf("WritePublicBytes initial: %v", err)
		}
		if err := WritePublicBytes(out, []byte("second\n")); err != nil {
			t.Fatalf("WritePublicBytes overwrite: %v", err)
		}
		got, err := os.ReadFile(out)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		if !bytes.Equal(got, []byte("second\n")) {
			t.Fatalf("got %q, want %q", got, "second\n")
		}
	})

	t.Run("private write sets 0600 on unix", func(t *testing.T) {
		dir := t.TempDir()
		out := filepath.Join(dir, "priv", "config.toml")
		if err := WritePrivateBytes(out, []byte("theme = \"dark\"\n")); err != nil {
			t.Fatalf("WritePrivateBytes: %v", err)
		}
		if runtime.GOOS != "windows" {
			info, err := os.Stat(out)
			if err != nil {
				t.Fatalf("Stat: %v", err)
			}
			if perm := info.Mode().Perm(); perm != 0o600 {
				t.Fatalf("file perm = %04o, want 0600", perm)
			}
		}
	})

	t.Run("write failure cleans up temp file and preserves target", func(t *testing.T) {
		dir := t.TempDir()
		out := filepath.Join(dir, "keep.txt")
		if err := WritePublicBytes(out, []byte("original")); err != nil {
			t.Fatalf("WritePublicBytes: %v", err)
		}
		wantErr := errors.New("boom")
		if err := WritePublicFile(out, func(*os.File) error { return wantErr }); !errors.Is(err, wantErr) {
			t.Fatalf("err = %v, want %v", err, wantErr)
		}
		got, err := os.ReadFile(out)
		if err != nil {
			t.Fatalf("ReadFile: %v", err)
		}
		if string(got) != "original" {
			t.Fatalf("got %q, want %q", got, "original")
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("ReadDir: %v", err)
		}
		if len(entries) != 1 {
			t.Fatalf("expected temp file cleaned up, found %d entries", len(entries))
		}
	})

	t.Run("rejects empty path and directory target", func(t *testing.T) {
		if err := WritePublicBytes("  ", []byte("x")); err == nil {
			t.Fatal("expected error for empty path")
		}
		if err := WritePublicBytes(t.TempDir(), []byte("x")); err == nil {
			t.Fatal("expected error for directory target")
		}
	})
}

func TestSameFileOrCleanAndMisplacedFlag(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("hi"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if !SameFileOrClean(p, filepath.Join(dir, ".", "a.txt")) {
		t.Fatal("expected cleaned paths to match")
	}
	if SameFileOrClean("-", "-") {
		t.Fatal("expected stdio sentinel '-' not to match")
	}

	if got := FindMisplacedFlag([]string{"q", "-n", "10"}, []string{"q", "-n", "10"}); got != "-n" {
		t.Fatalf("FindMisplacedFlag = %q, want -n", got)
	}
	if got := FindMisplacedFlag([]string{"--", "-n"}, []string{"-n"}); got != "" {
		t.Fatalf("FindMisplacedFlag after -- = %q, want empty", got)
	}
}
