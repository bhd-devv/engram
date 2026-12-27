// Package quiz builds multiple-choice and typed vocabulary questions from a deck's words.
//
// The package is pure: it receives words that are already loaded and a random source, and it
// returns questions. It reads no database and writes no progress, because a quiz checks what the
// learner knows and must not move the review schedule: one option in four is right by guessing, and
// the learner may overrule the verdict on a typed answer.
package quiz

import (
	"math/rand/v2"
	"regexp"
	"strings"
)

// OptionCount is the number of options a question offers, the correct one included.
const OptionCount = 4

// Direction says which side of a word the question shows.
type Direction string

const (
	// DirectionWord shows the word and offers translations.
	DirectionWord Direction = "word"
	// DirectionMeaning shows the translation and offers words.
	DirectionMeaning Direction = "meaning"
	// DirectionTyped shows the translation and the definition, and the learner types the word.
	DirectionTyped Direction = "typed"
	// DirectionMixed picks DirectionWord or DirectionMeaning at random for every question.
	DirectionMixed Direction = "mixed"
)

// Word is one vocabulary entry as plain text.
type Word struct {
	// Word may list inflected forms after the headword, separated by " - " ("go - went - gone").
	Word         string
	PartOfSpeech string
	// Meaning may hold several senses separated by ";" and several synonyms separated by ",".
	Meaning string
	// Definition explains the word in its own language, or is "" when the entry has none.
	Definition string
	// Audio is the URL of the pronunciation, or "" when the word has none.
	Audio string
}

// Question is one question. Answer is the index of the correct option. A typed question has no
// options: Accepted lists the spellings that count as right, the headword first, and Definition is
// the explanation shown with the prompt. Both are empty for a multiple-choice question.
type Question struct {
	Direction    Direction `json:"direction"`
	Prompt       string    `json:"prompt"`
	PartOfSpeech string    `json:"part_of_speech"`
	Options      []string  `json:"options"`
	Answer       int       `json:"answer"`
	Accepted     []string  `json:"accepted"`
	Definition   string    `json:"definition"`
	// Forms and Meaning are the full entry, shown after the learner answers.
	Forms   string `json:"forms"`
	Meaning string `json:"meaning"`
	Audio   string `json:"audio"`
}

// entry is a Word with the values derived from it once, because every question compares its word
// with the whole pool.
type entry struct {
	Word
	head    string
	sense   string
	glosses map[string]struct{}
}

func newEntry(w Word) entry {
	return entry{Word: w, head: headword(w.Word), sense: firstSense(w.Meaning), glosses: glosses(w.Meaning)}
}

func (e entry) usable() bool { return e.head != "" && e.sense != "" }

// Build returns at most count questions about the targets, in the targets' order. Wrong options
// come from the pool. A target without enough distinct wrong options yields no question, so the
// result can be shorter than count.
func Build(targets, pool []Word, count int, direction Direction, rng *rand.Rand) []Question {
	candidates := make([]entry, 0, len(pool))
	for _, w := range pool {
		if e := newEntry(w); e.usable() {
			candidates = append(candidates, e)
		}
	}
	questions := make([]Question, 0, count)
	for _, w := range targets {
		if len(questions) >= count {
			break
		}
		target := newEntry(w)
		if !target.usable() {
			continue
		}
		asked := direction
		if asked == DirectionMixed {
			asked = DirectionWord
			if rng.IntN(2) == 1 {
				asked = DirectionMeaning
			}
		}
		if asked == DirectionTyped {
			questions = append(questions, typed(target))
			continue
		}
		if q, ok := build(target, candidates, asked, rng); ok {
			questions = append(questions, q)
		}
	}
	return questions
}

// typed makes a question that is answered by typing the headword. It needs no other word.
func typed(target entry) Question {
	return Question{
		Direction:    DirectionTyped,
		Prompt:       target.sense,
		PartOfSpeech: target.PartOfSpeech,
		Options:      []string{},
		Accepted:     accepted(target.head),
		Definition:   hideWord(clean(target.Definition), target.Word.Word),
		Forms:        target.Word.Word,
		Meaning:      target.Meaning,
		Audio:        target.Audio,
	}
}

// accepted lists the spellings of a headword. "am/are" names two words, so each of them is right
// as well as the whole text.
func accepted(head string) []string {
	list := []string{head}
	if strings.Contains(head, "/") {
		for _, part := range strings.Split(head, "/") {
			if part = strings.TrimSpace(part); part != "" {
				list = append(list, part)
			}
		}
	}
	return list
}

// hideWord replaces the word, its listed forms and their regular endings with a blank, because a
// definition such as "if you nod, you move your head" would give the answer away.
func hideWord(definition, word string) string {
	patterns := []string{}
	for _, form := range strings.Split(clean(word), " - ") {
		for _, spelling := range accepted(strings.TrimSpace(form)) {
			if spelling != "" {
				patterns = append(patterns, wordPattern(spelling))
			}
		}
	}
	if definition == "" || len(patterns) == 0 {
		return definition
	}
	// The neighbours are captured instead of using \b, which knows ASCII letters only.
	pattern := regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}])(?:` + strings.Join(patterns, "|") + `)($|[^\p{L}\p{N}])`)
	// Two passes: a separator shared by two neighbouring matches is consumed by the first one.
	for range 2 {
		definition = pattern.ReplaceAllString(definition, "${1}___${2}")
	}
	return definition
}

// wordPattern matches a spelling with its regular English endings. Short words take fewer endings,
// because "a" plus "s" or "he" plus "r" is another word. A final "e" may be replaced by the ending,
// as in "bite" and "biting".
func wordPattern(spelling string) string {
	quoted := regexp.QuoteMeta(spelling)
	switch n := len([]rune(spelling)); {
	case n < 3:
		return quoted
	case n == 3:
		return quoted + `(?:s|es|ed|ing)?`
	}
	if stem, ok := strings.CutSuffix(quoted, "e"); ok {
		return stem + `(?:e|es|ed|er|ers|est|ely|ing|ings|y)`
	}
	return quoted + `(?:s|es|ed|er|ers|est|ing|ings|ly|y)?`
}

// build makes one multiple-choice question, or reports false when the pool has too few distinct wrong options.
func build(target entry, candidates []entry, direction Direction, rng *rand.Rand) (Question, bool) {
	prompt, correct := target.head, target.sense
	if direction == DirectionMeaning {
		prompt, correct = target.sense, target.head
	}
	options := []string{correct}
	used := map[string]struct{}{strings.ToLower(correct): {}}
	order := rng.Perm(len(candidates))
	// Two passes: words of the same part of speech first, because a noun among verbs is an obvious
	// wrong answer, then any other word when the deck has too few of them.
	for _, samePart := range []bool{true, false} {
		for _, i := range order {
			if len(options) == OptionCount {
				break
			}
			c := candidates[i]
			if strings.EqualFold(c.PartOfSpeech, target.PartOfSpeech) != samePart || ambiguous(target, c) {
				continue
			}
			text := c.sense
			if direction == DirectionMeaning {
				text = c.head
			}
			key := strings.ToLower(text)
			if _, taken := used[key]; taken {
				continue
			}
			used[key] = struct{}{}
			options = append(options, text)
		}
	}
	if len(options) < OptionCount {
		return Question{}, false
	}
	answer := 0
	rng.Shuffle(len(options), func(i, j int) {
		options[i], options[j] = options[j], options[i]
		switch answer {
		case i:
			answer = j
		case j:
			answer = i
		}
	})
	return Question{
		Direction:    direction,
		Prompt:       prompt,
		PartOfSpeech: target.PartOfSpeech,
		Options:      options,
		Answer:       answer,
		Accepted:     []string{},
		Forms:        target.Word.Word,
		Meaning:      target.Meaning,
		Audio:        target.Audio,
	}, true
}

// ambiguous reports whether the candidate would also be a right answer: it is the same word, or it
// shares one translation with the target.
func ambiguous(target, candidate entry) bool {
	if strings.EqualFold(target.head, candidate.head) {
		return true
	}
	for gloss := range candidate.glosses {
		if _, shared := target.glosses[gloss]; shared {
			return true
		}
	}
	return false
}

// headword drops the inflected forms: "go - went - gone" reads "go". The forms would give the
// answer away among options that have none.
func headword(word string) string {
	head, _, _ := strings.Cut(clean(word), " - ")
	return strings.TrimSpace(head)
}

// firstSense keeps the first non-empty sense, because a full entry can run to hundreds of
// characters. A separator inside parentheses belongs to a remark and does not end the sense.
func firstSense(meaning string) string {
	for _, sense := range split(clean(meaning), ";") {
		if sense != "" {
			return sense
		}
	}
	return ""
}

// glosses is the set of single translations of an entry, lowercased and without parenthesised
// remarks, so that "print (of a newspaper)" and "print" compare equal.
func glosses(meaning string) map[string]struct{} {
	set := map[string]struct{}{}
	for _, part := range split(clean(meaning), ";,") {
		if gloss := strings.ToLower(withoutRemarks(part)); gloss != "" {
			set[gloss] = struct{}{}
		}
	}
	return set
}

// split cuts text at any of the separators outside parentheses and trims every part.
func split(text, separators string) []string {
	var parts []string
	depth, start := 0, 0
	for i, r := range text {
		switch {
		case r == '(':
			depth++
		case r == ')' && depth > 0:
			depth--
		case depth == 0 && strings.ContainsRune(separators, r):
			parts = append(parts, strings.TrimSpace(text[start:i]))
			start = i + len(string(r))
		}
	}
	return append(parts, strings.TrimSpace(text[start:]))
}

// withoutRemarks removes parenthesised text.
func withoutRemarks(text string) string {
	var b strings.Builder
	depth := 0
	for _, r := range text {
		switch {
		case r == '(':
			depth++
		case r == ')' && depth > 0:
			depth--
		case depth == 0:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// clean removes zero-width spaces, which imported decks carry inside words, and collapses the rest.
func clean(text string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(text, "\u200b", "")), " ")
}
