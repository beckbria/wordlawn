package buildutil

import "testing"

func TestValidateDestRelPath(t *testing.T) {
	valid := []struct{ in, want string }{
		{"wordlawn.exe", "wordlawn.exe"},
		{"dictionaries/core.wld", "dictionaries/core.wld"},
		{`dictionaries\core.wld`, "dictionaries/core.wld"},
	}
	for _, tc := range valid {
		got, err := ValidateDestRelPath(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("ValidateDestRelPath(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
	}

	invalid := []string{"", "/abs/path", "../escape", "a/b/", "CON.txt", "a:b", "bad."}
	for _, in := range invalid {
		if _, err := ValidateDestRelPath(in); err == nil {
			t.Errorf("ValidateDestRelPath(%q) succeeded, want error", in)
		}
	}
}

func TestFormatVersionQuad(t *testing.T) {
	got, err := FormatVersionQuad("0.1.0-beta.1")
	if err != nil || got != "0.1.0.0" {
		t.Fatalf("FormatVersionQuad = (%q, %v), want 0.1.0.0", got, err)
	}
	if _, err := FormatVersionQuad("1.2.3.4.5"); err == nil {
		t.Fatal("expected error for 5-part version")
	}
}
