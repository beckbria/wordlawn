package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWordlawnBuildCLI(t *testing.T) {
	dir := t.TempDir()
	inTxt := filepath.Join(dir, "words.txt")
	freqTSV := filepath.Join(dir, "freqs.tsv")
	outWLD := filepath.Join(dir, "core.wld")

	if err := os.WriteFile(inTxt, []byte("held\nupheld\nstray\npastry\n"), 0o644); err != nil {
		t.Fatalf("WriteFile words: %v", err)
	}
	if err := os.WriteFile(freqTSV, []byte("held\t500\nupheld\t200\npastry\t400\n"), 0o644); err != nil {
		t.Fatalf("WriteFile freqs: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := run([]string{"-i", inTxt, "-o", outWLD, "--freq", freqTSV, "-d", "Test Core"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("build exit=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Words:       4") || !strings.Contains(stdout.String(), "freqs=true") {
		t.Fatalf("unexpected build output:\n%s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = run([]string{"--info", outWLD}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("info exit=%d stderr=%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Test Core") {
		t.Fatalf("unexpected info output:\n%s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"--version"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "wordlawn-build") {
		t.Fatalf("version exit=%d out=%q", code, stdout.String())
	}
}
