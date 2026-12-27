package quiz

import (
	"math/rand/v2"
	"slices"
	"testing"
)

func testRand(seed uint64) *rand.Rand { return rand.New(rand.NewPCG(seed, 1)) }

func w(word, part, meaning string) Word {
	return Word{Word: word, PartOfSpeech: part, Meaning: meaning}
}

func TestBuildCorrectOptionAndDistinctOptions(t *testing.T) {
	pool := []Word{
		w("go - went - gone", "verb", "іти, ходити; їхати"), w("see - saw - seen", "verb", "бачити"),
		w("eat - ate - eaten", "verb", "їсти"), w("buy", "verb", "купувати"), w("sell", "verb", "продавати"),
		w("lane", "noun", "смуга руху, ряд"),
	}
	for _, direction := range []Direction{DirectionWord, DirectionMeaning} {
		for seed := range uint64(50) {
			for i, q := range Build(pool[:5], pool, 5, direction, testRand(seed)) {
				want := []string{"іти, ходити", "бачити", "їсти", "купувати", "продавати"}[i]
				if direction == DirectionMeaning {
					want = []string{"go", "see", "eat", "buy", "sell"}[i]
				}
				if len(q.Options) != OptionCount || q.Options[q.Answer] != want {
					t.Fatalf("%s seed %d: answer %d of %q, want %q", direction, seed, q.Answer, q.Options, want)
				}
				sorted := slices.Clone(q.Options)
				slices.Sort(sorted)
				if len(slices.Compact(sorted)) != OptionCount {
					t.Fatalf("%s seed %d: repeated options %q", direction, seed, q.Options)
				}
				// The pool has enough verbs, so the noun must never appear.
				if slices.Contains(q.Options, "lane") || slices.Contains(q.Options, "смуга руху, ряд") {
					t.Fatalf("%s seed %d: another part of speech in %q", direction, seed, q.Options)
				}
			}
		}
	}
}

func TestBuildNeverOffersSecondRightAnswer(t *testing.T) {
	target := w("big", "adjective", "великий; важливий (про подію)")
	pool := []Word{
		target, w("large", "adjective", "Великий, просторий"), w("major", "adjective", "головний; важливий"),
		w("big", "adverb", "масштабно"), w("red", "adjective", "червоний"), w("old", "adjective", "старий"),
		w("new", "adjective", "новий"),
	}
	for seed := range uint64(100) {
		for _, direction := range []Direction{DirectionWord, DirectionMeaning} {
			q := Build([]Word{target}, pool, 1, direction, testRand(seed))[0]
			for _, bad := range []string{"large", "Великий, просторий", "major", "головний", "масштабно"} {
				if slices.Contains(q.Options, bad) {
					t.Fatalf("seed %d: %q is also right in %q", seed, bad, q.Options)
				}
			}
		}
	}
}

func TestBuildFallsBackAndRefuses(t *testing.T) {
	target := w("and", "conjunction", "і, та")
	nouns := []Word{w("cat", "noun", "кіт"), w("dog", "noun", "собака"), w("cup", "noun", "чашка")}
	if got := Build([]Word{target}, nouns, 1, DirectionWord, testRand(1)); len(got) != 1 {
		t.Errorf("rare part of speech: %d questions, want 1 from other parts of speech", len(got))
	}
	if got := Build([]Word{target}, nouns[:2], 1, DirectionWord, testRand(1)); len(got) != 0 {
		t.Errorf("too small pool: %d questions, want none", len(got))
	}
	blank := []Word{w("", "noun", "x"), w("x", "noun", " ; ")}
	if got := Build(blank, nouns, 2, DirectionWord, testRand(1)); len(got) != 0 {
		t.Errorf("blank entries: %d questions, want none", len(got))
	}
	if got := Build(nouns, append(nouns, target), 2, DirectionWord, testRand(1)); len(got) != 2 {
		t.Errorf("count 2: %d questions", len(got))
	}
}

func TestBuildMixedUsesBothDirections(t *testing.T) {
	pool := []Word{w("a", "", "1"), w("b", "", "2"), w("c", "", "3"), w("d", "", "4")}
	seen := map[Direction]bool{}
	for seed := range uint64(20) {
		for _, q := range Build(pool, pool, 4, DirectionMixed, testRand(seed)) {
			seen[q.Direction] = true
		}
	}
	if !seen[DirectionWord] || !seen[DirectionMeaning] || len(seen) != 2 {
		t.Errorf("directions = %v, want word and meaning", seen)
	}
}

func TestTextRules(t *testing.T) {
	for in, want := range map[string]string{"go - went - gone": "go", "am/\u200bare - was": "am/are", "well-known": "well-known"} {
		if got := headword(in); got != want {
			t.Errorf("headword(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"a, b; c": "a, b", "print (book; paper); press": "print (book; paper)", "; x": "x"} {
		if got := firstSense(in); got != want {
			t.Errorf("firstSense(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildTyped(t *testing.T) {
	word := func(word, meaning, definition string) Word {
		return Word{Word: word, PartOfSpeech: "verb", Meaning: meaning, Definition: definition}
	}
	targets := []Word{
		word("nod - nodded - nodded", "кивати; дрімати", "if you nod, nod your head or it nods, you move it; a node"),
		word("am/\u200bare - was", "бути", "Are you? It was."),
		word("rely", "покладатися", ""),
		word("", "порожньо", "x"),
	}
	// The pool is the targets alone: a typed question needs no wrong options.
	got := Build(targets, targets, 10, DirectionTyped, testRand(1))
	want := []Question{
		{Prompt: "кивати", Accepted: []string{"nod"}, Definition: "if you ___, ___ your head or it ___, you move it; a node"},
		{Prompt: "бути", Accepted: []string{"am/are", "am", "are"}, Definition: "___ you? It ___."},
		{Prompt: "покладатися", Accepted: []string{"rely"}},
	}
	if len(got) != len(want) {
		t.Fatalf("%d questions, want %d", len(got), len(want))
	}
	for i, q := range got {
		if q.Direction != DirectionTyped || q.Options == nil || len(q.Options) != 0 {
			t.Errorf("question %d: direction %q, options %v, want typed without options", i, q.Direction, q.Options)
		}
		if q.Prompt != want[i].Prompt || q.Definition != want[i].Definition || !slices.Equal(q.Accepted, want[i].Accepted) {
			t.Errorf("question %d = %+v, want %+v", i, q, want[i])
		}
	}
	if got := Build(targets, targets, 2, DirectionTyped, testRand(1)); len(got) != 2 {
		t.Errorf("count 2: %d questions", len(got))
	}
}

func TestHideWord(t *testing.T) {
	for _, tc := range []struct{ word, definition, want string }{
		{"no", "no no no", "___ ___ ___"},
		{"cat", "concatenate a CAT, cats' food", "concatenate a ___, ___' food"},
		{"c++ (x)", "about c++ (x) code", "about ___ code"},
		{"a", "as a rule", "as ___ rule"},
		{"bite", "an act of biting; a bit", "an act of ___; a bit"},
		{"cool", "cool or cooler", "___ or ___"},
		{"", "text", "text"},
	} {
		if got := hideWord(tc.definition, tc.word); got != tc.want {
			t.Errorf("hideWord(%q, %q) = %q, want %q", tc.definition, tc.word, got, tc.want)
		}
	}
}
