package wld

import (
	"slices"
	"testing"

	"wordlawn/pkg/alphabet"
)

func buildIndexFixture(t *testing.T) *Dictionary {
	t.Helper()
	words := []EntryInput{
		{Display: "held", LogFreq: 50000},
		{Display: "upheld", LogFreq: 42000},
		{Display: "stairs", LogFreq: 48000},
		{Display: "upstairs", LogFreq: 46000},
		{Display: "stray", LogFreq: 44000},
		{Display: "pastry", LogFreq: 47000},
		{Display: "listen", LogFreq: 53000},
		{Display: "silent", LogFreq: 51000},
		{Display: "tinsel", LogFreq: 35000},
		{Display: "desert", LogFreq: 49000},
		{Display: "stressed", LogFreq: 47500},
		{Display: "desserts", LogFreq: 46500},
		{Display: "cheer", LogFreq: 45000},
		{Display: "jolly", LogFreq: 43000},
		{Display: "pecan", LogFreq: 40000},
		{Display: "tiger", LogFreq: 52000},
		{Display: "crossword", LogFreq: 54000},
	}
	raw, err := BuildBytes(words, BuildOptions{HasFreqs: true})
	if err != nil {
		t.Fatalf("BuildBytes: %v", err)
	}
	d, err := OpenBytes(raw, "fixture")
	if err != nil {
		t.Fatalf("OpenBytes: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestForwardAndReverseDAFSA(t *testing.T) {
	d := buildIndexFixture(t)
	fwd := d.ForwardDAFSA()
	rev := d.ReverseDAFSA()
	if fwd == nil || rev == nil {
		t.Fatal("expected both ForwardDAFSA and ReverseDAFSA to be populated")
	}

	if got := fwd.PathCount(fwd.Root()); got != d.WordCount() {
		t.Fatalf("fwd root PathCount = %d, want %d", got, d.WordCount())
	}
	if got := fwd.MaxLogFreq(fwd.Root()); got != 54000 {
		t.Fatalf("fwd root MaxLogFreq = %d, want 54000", got)
	}

	up, _ := alphabet.ASCIIToCanon("up")
	upState, ok := fwd.WalkPrefix(up)
	if !ok {
		t.Fatal("expected 'up' prefix in ForwardDAFSA")
	}
	if got := fwd.PathCount(upState); got != 2 {
		t.Fatalf("PathCount('up') = %d, want 2 (upheld, upstairs)", got)
	}
	if got := fwd.MaxLogFreq(upState); got != 46000 {
		t.Fatalf("MaxLogFreq('up') = %d, want 46000 (upstairs)", got)
	}

	var upWords []string
	fwd.WalkSubtrie(up, func(canon []byte) bool {
		upWords = append(upWords, alphabet.CanonToASCII(canon))
		return true
	})
	if !slices.Equal(upWords, []string{"upheld", "upstairs"}) {
		t.Fatalf("WalkSubtrie('up') = %v", upWords)
	}

	// Verify reverse DAFSA finds reversed words and suffixes ("st" reversed = "ts" -> desserts).
	ts, _ := alphabet.ASCIIToCanon("st")
	if st, ok := rev.WalkPrefix(ts); !ok || rev.PathCount(st) != 1 {
		t.Fatalf("rev WalkPrefix('st') = (%d, %v, count=%d), want 1 (desserts)", st, ok, rev.PathCount(st))
	}
	stressedRev, _ := alphabet.ASCIIToCanon("desserts")
	if !rev.Contains(stressedRev) {
		t.Fatal("expected ReverseDAFSA to contain reversal of stressed ('desserts')")
	}
}

func TestBitSlicePositionMasks(t *testing.T) {
	d := buildIndexFixture(t)
	if !d.HasPosBits(9) {
		t.Fatal("expected posBits for length 9")
	}

	// Pattern: c.o..w.rd
	all := uint32((1 << 26) - 1)
	masks := []uint32{
		1 << ('c' - 'a'),
		all,
		1 << ('o' - 'a'),
		all,
		all,
		1 << ('w' - 'a'),
		all,
		1 << ('r' - 'a'),
		1 << ('d' - 'a'),
	}
	bs, cnt := d.EvalPosMasks(9, masks, nil)
	if cnt != 1 {
		t.Fatalf("EvalPosMasks count = %d, want 1", cnt)
	}
	var hits []string
	d.ForEachBitSetID(9, bs, func(id WordID) bool {
		hits = append(hits, d.DisplayString(id))
		return true
	})
	if !slices.Equal(hits, []string{"crossword"}) {
		t.Fatalf("posBits hits = %v, want [crossword]", hits)
	}

	// Multi-letter choice list at pos 0: [st] + 5 wildcards -> length 6: silent, stairs, tinsel
	masks6 := []uint32{
		(1 << ('s' - 'a')) | (1 << ('t' - 'a')),
		all, all, all, all, all,
	}
	bs6, cnt6 := d.EvalPosMasks(6, masks6, nil)
	if cnt6 != 3 {
		t.Fatalf("EvalPosMasks len 6 count = %d, want 3", cnt6)
	}
	var hits6 []string
	d.ForEachBitSetID(6, bs6, func(id WordID) bool {
		hits6 = append(hits6, d.DisplayString(id))
		return true
	})
	if !slices.Equal(hits6, []string{"silent", "stairs", "tinsel"}) {
		t.Fatalf("len 6 choice hits = %v", hits6)
	}
}

func TestCSRIndexes(t *testing.T) {
	d := buildIndexFixture(t)

	displaySet := func(ids []WordID) []string {
		out := make([]string, len(ids))
		for i, id := range ids {
			out[i] = d.DisplayString(id)
		}
		slices.Sort(out)
		return out
	}

	t.Run("Anagram CSR", func(t *testing.T) {
		listen, _ := alphabet.ASCIIToCanon("listen")
		got := displaySet(d.LookupAnagramCanon(listen, nil))
		if !slices.Equal(got, []string{"listen", "silent", "tinsel"}) {
			t.Fatalf("LookupAnagramCanon(listen) = %v", got)
		}
	})

	t.Run("Bank CSR", func(t *testing.T) {
		desert, _ := alphabet.ASCIIToCanon("desert")
		got := displaySet(d.LookupBank(alphabet.AlphaMask(desert), nil))
		if !slices.Equal(got, []string{"desert", "desserts", "stressed"}) {
			t.Fatalf("LookupBank(desert) = %v", got)
		}
	})

	t.Run("Caesar Diff CSR", func(t *testing.T) {
		cheer, _ := alphabet.ASCIIToCanon("cheer")
		got := displaySet(d.LookupCaesarDiff(cheer, nil))
		if !slices.Equal(got, []string{"cheer", "jolly"}) {
			t.Fatalf("LookupCaesarDiff(cheer) = %v", got)
		}
	})
}
