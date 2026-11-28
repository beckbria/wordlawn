package alphabet

import (
	"bytes"
	"testing"
)

func TestFoldStringAndFlags(t *testing.T) {
	tests := []struct {
		name      string
		in        string
		wantCanon string
		wantFlags EntryFlags
	}{
		{"plain lower", "stray", "stray", FlagLower},
		{"capitalized", "Idaho", "idaho", FlagCapitalized | FlagNonASCII},
		{"punctuated", "don't", "dont", FlagPunct | FlagNonASCII},
		{"phrase", "New York", "newyork", FlagPhrase | FlagNonASCII},
		{"diacritics", "café", "cafe", FlagLower | FlagNonASCII},
		{"ligatures", "Æon Straße", "aeonstrasse", FlagPhrase | FlagNonASCII},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			canon, flags := FoldString(tc.in, nil)
			if got := CanonToASCII(canon); got != tc.wantCanon {
				t.Fatalf("CanonToASCII = %q, want %q", got, tc.wantCanon)
			}
			if flags != tc.wantFlags {
				t.Fatalf("flags = %08b, want %08b", flags, tc.wantFlags)
			}
		})
	}
}

func TestAlgebraicSignatures(t *testing.T) {
	t.Run("AlphaMask letter bank equality", func(t *testing.T) {
		desert, _ := ASCIIToCanon("desert")
		stressed, _ := ASCIIToCanon("stressed")
		pastry, _ := ASCIIToCanon("pastry")
		if AlphaMask(desert) != AlphaMask(stressed) {
			t.Fatal("expected desert and stressed to share AlphaMask")
		}
		if AlphaMask(desert) == AlphaMask(pastry) {
			t.Fatal("expected desert and pastry to have distinct AlphaMasks")
		}
	})

	t.Run("MultisetHash anagram equality", func(t *testing.T) {
		a, _ := ASCIIToCanon("listen")
		b, _ := ASCIIToCanon("silent")
		c, _ := ASCIIToCanon("listens")
		if MultisetHashCanon(a) != MultisetHashCanon(b) {
			t.Fatal("expected listen and silent to have identical MultisetHash")
		}
		if MultisetHashCanon(a) == MultisetHashCanon(c) {
			t.Fatal("expected listen and listens to have distinct MultisetHash")
		}
	})

	t.Run("DiffHash Caesar shift equality", func(t *testing.T) {
		cheer, _ := ASCIIToCanon("cheer")
		jolly, _ := ASCIIToCanon("jolly")
		pecan, _ := ASCIIToCanon("pecan")
		tiger, _ := ASCIIToCanon("tiger")
		if DiffHash(cheer) != DiffHash(jolly) {
			t.Fatal("expected cheer and jolly (+7) to share DiffHash")
		}
		if DiffHash(pecan) != DiffHash(tiger) {
			t.Fatal("expected pecan and tiger (+4) to share DiffHash")
		}
		if DiffHash(cheer) == DiffHash(pecan) {
			t.Fatal("expected cheer and pecan to have distinct DiffHash")
		}
	})

	t.Run("IsoSignature and IsoHash", func(t *testing.T) {
		people, _ := ASCIIToCanon("people")
		proper, _ := ASCIIToCanon("proper")
		banana, _ := ASCIIToCanon("banana")
		rococo, _ := ASCIIToCanon("rococo")
		if !bytes.Equal(IsoSignature(nil, people), IsoSignature(nil, proper)) {
			t.Fatal("expected people and proper to share IsoSignature")
		}
		if IsoHash(banana) != IsoHash(rococo) {
			t.Fatal("expected banana and rococo to share IsoHash")
		}
		if IsoHash(people) == IsoHash(banana) {
			t.Fatal("expected people and banana to have distinct IsoHash")
		}
	})

	t.Run("QuantizeFreq monotonicity", func(t *testing.T) {
		q1 := QuantizeFreq(1, 1e7)
		q2 := QuantizeFreq(100, 1e7)
		q3 := QuantizeFreq(1e7, 1e7)
		if !(q1 < q2 && q2 < q3 && q3 == 65535) {
			t.Fatalf("unexpected QuantizeFreq values: %d, %d, %d", q1, q2, q3)
		}
	})

	t.Run("DecodeCP1252", func(t *testing.T) {
		raw := []byte{'c', 'a', 'f', 0xE9, ' ', 0x97, ' ', 0x80}
		want := "café — €"
		if got := DecodeCP1252(raw); got != want {
			t.Fatalf("DecodeCP1252 = %q, want %q", got, want)
		}
	})
}
