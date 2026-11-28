package main

import (
	"strings"
	"testing"
)

func TestGenerateInstallAndUninstallNSH(t *testing.T) {
	entries := []stagedEntry{
		{srcPath: "/tmp/a", dstPath: "wordlawn.exe", stageName: "stage_0000.bin"},
		{srcPath: "/tmp/b", dstPath: "dictionaries/core.wld", stageName: "stage_0001.bin"},
	}
	install := generateInstallNSH("/stage", entries, []string{"dictionaries/old.wld"})
	if !strings.Contains(install, `Delete "$INSTDIR\dictionaries\old.wld"`) {
		t.Fatalf("missing obsolete delete in install NSH:\n%s", install)
	}
	if !strings.Contains(install, `SetOutPath "$INSTDIR\dictionaries"`) {
		t.Fatalf("missing SetOutPath in install NSH:\n%s", install)
	}

	uninst := generateUninstallNSH(entries, []string{"dictionaries/old.wld"})
	if !strings.Contains(uninst, `RMDir "$INSTDIR\dictionaries"`) {
		t.Fatalf("missing RMDir in uninstall NSH:\n%s", uninst)
	}
}
