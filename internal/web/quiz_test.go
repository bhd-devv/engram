package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"gorm.io/gorm"

	"git.nite07.com/nite/engram/internal/notetype"
	"git.nite07.com/nite/engram/internal/quiz"
	"git.nite07.com/nite/engram/internal/store"
)

// seedVocabulary adds a note type with the vocabulary fields and n notes to the deck. It returns
// the notes; note i holds the word "word<i>" and the translation "meaning<i>".
func seedVocabulary(t *testing.T, db *gorm.DB, deckID uint64, n int) []*store.Note {
	t.Helper()
	ctx := context.Background()
	stock, ok := notetype.EngramStockByKind("basic")
	if !ok {
		t.Fatal("no basic stock")
	}
	cfg := stock.Config
	cfg.Fields = []notetype.Field{
		{ID: "f1", Name: "Word"}, {ID: "f2", Name: "Translation"},
		{ID: "f3", Name: "Part of speech"}, {ID: "f4", Name: "Audio UK"},
		{ID: "f5", Name: "Definition"},
	}
	cfg.SortFieldID = "f1"
	cfg.Templates = []notetype.Template{{ID: "t1", Name: "Card 1", QFormat: "{{Word}}", AFormat: "{{Translation}}"}}
	nt := &store.NoteType{DeckID: deckID, Name: "Vocabulary"}
	if err := store.NewNoteTypeStore(db).Create(ctx, nt, cfg); err != nil {
		t.Fatalf("create vocabulary note type: %v", err)
	}
	notes := make([]*store.Note, n)
	for i := range notes {
		notes[i] = &store.Note{DeckID: deckID, NoteTypeID: &nt.ID}
		if _, err := store.NewNoteStore(db).Create(ctx, notes[i], map[string]any{
			"f1": fmt.Sprintf("<b>word%d</b>", i), "f2": fmt.Sprintf("meaning%d; other%d", i, i), "f3": "noun",
			"f5": fmt.Sprintf("<div>a word%d is a <i>thing</i></div>", i),
		}); err != nil {
			t.Fatalf("create vocabulary note: %v", err)
		}
	}
	return notes
}

func quizJSON[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var body T
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, snippet(rec.Body.String()))
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return body
}

func TestDeckQuizRequiresReaderRole(t *testing.T) {
	srv, db, ownerID, cookies, csrf := newNotesServer(t)
	deck := seedReviewDeck(t, db, ownerID, "Quiz auth deck")
	seedVocabulary(t, db, deck.ID, 5)
	strangerID, stranger, _ := createUserAndLogin(t, srv, db, "quiz-stranger")
	base := "/api/v1/decks/" + deck.PublicID + "/quiz"
	paths := []string{base, base + "/questions"}
	for _, path := range paths {
		for _, tc := range []struct {
			name    string
			cookies []*http.Cookie
			want    int
		}{{"owner", cookies, 200}, {"anonymous", nil, 401}, {"stranger", stranger, 403}} {
			if rec := previewGet(t, srv, path, tc.cookies, false); rec.Code != tc.want {
				t.Errorf("%s GET %s = %d, want %d", tc.name, path, rec.Code, tc.want)
			}
		}
	}
	grantRole(t, srv, deck.ID, strangerID, store.RoleReader, cookies, csrf)
	for _, path := range paths {
		if rec := previewGet(t, srv, path, stranger, false); rec.Code != http.StatusOK {
			t.Errorf("reader GET %s = %d, want 200", path, rec.Code)
		}
	}
	if rec := previewGet(t, srv, "/api/v1/decks/no-such-deck/quiz", cookies, false); rec.Code != http.StatusNotFound {
		t.Errorf("unknown deck = %d, want 404", rec.Code)
	}
}

func TestDeckQuizAvailability(t *testing.T) {
	srv, db, ownerID, cookies, _ := newNotesServer(t)
	basic := seedReviewDeck(t, db, ownerID, "Basic deck")
	for i := range 5 {
		seedBasic(t, db, basic.ID, fmt.Sprint("Q", i), "A")
	}
	small := seedReviewDeck(t, db, ownerID, "Small deck")
	seedVocabulary(t, db, small.ID, 3)
	for _, tc := range []struct {
		deck  *store.Deck
		total int
	}{{basic, 0}, {small, 3}} {
		base := "/api/v1/decks/" + tc.deck.PublicID + "/quiz"
		if info := quizJSON[quizInfoResponse](t, previewGet(t, srv, base, cookies, false)); info.Available || info.Total != tc.total {
			t.Errorf("%s info = %+v, want unavailable with total %d", tc.deck.Name, info, tc.total)
		}
		rec := previewGet(t, srv, base+"/questions", cookies, false)
		if got := quizJSON[quizQuestionsResponse](t, rec); got.Questions == nil || len(got.Questions) != 0 {
			t.Errorf("%s questions = %s, want an empty list", tc.deck.Name, rec.Body.String())
		}
	}
}

// TestDeckQuizStudiedScope checks that the scope follows the caller's own progress and that a quiz
// writes none.
func TestDeckQuizStudiedScope(t *testing.T) {
	srv, db, ownerID, cookies, csrf := newNotesServer(t)
	deck := seedReviewDeck(t, db, ownerID, "Quiz scope deck")
	notes := seedVocabulary(t, db, deck.ID, 8)
	readerID, reader, _ := createUserAndLogin(t, srv, db, "quiz-reader")
	grantRole(t, srv, deck.ID, readerID, store.RoleReader, cookies, csrf)
	for i, state := range []string{"review", "learning", store.CardStateNew} {
		var card store.Card
		if err := db.Where("note_id = ?", notes[i].ID).First(&card).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&store.CardState{CardID: card.ID, UserID: ownerID, State: state}).Error; err != nil {
			t.Fatal(err)
		}
	}
	base := "/api/v1/decks/" + deck.PublicID + "/quiz"
	if info := quizJSON[quizInfoResponse](t, previewGet(t, srv, base, cookies, false)); info != (quizInfoResponse{true, 8, 2}) {
		t.Errorf("owner info = %+v, want 8 words, 2 studied", info)
	}
	if info := quizJSON[quizInfoResponse](t, previewGet(t, srv, base, reader, false)); info != (quizInfoResponse{true, 8, 0}) {
		t.Errorf("reader info = %+v, want no studied words", info)
	}
	got := quizJSON[quizQuestionsResponse](t, previewGet(t, srv, base+"/questions?scope=studied&direction=word&count=10", cookies, false)).Questions
	prompts := []string{}
	for _, q := range got {
		prompts = append(prompts, q.Prompt)
		if q.Direction != quiz.DirectionWord || q.Options[q.Answer] != "meaning"+q.Prompt[len("word"):] {
			t.Errorf("question = %+v, want its own first sense as the answer", q)
		}
	}
	slices.Sort(prompts)
	if !slices.Equal(prompts, []string{"word0", "word1"}) {
		t.Errorf("studied prompts = %q, want word0 and word1", prompts)
	}
	typed := quizJSON[quizQuestionsResponse](t, previewGet(t, srv, base+"/questions?scope=studied&direction=typed", cookies, false)).Questions
	if len(typed) != 2 {
		t.Fatalf("typed questions = %+v, want the 2 studied words", typed)
	}
	for _, q := range typed {
		if q.Direction != quiz.DirectionTyped || !slices.Equal(q.Accepted, []string{"word" + q.Prompt[len("meaning"):]}) || q.Definition != "a ___ is a thing" {
			t.Errorf("typed question = %+v, want its own word accepted and hidden in the definition", q)
		}
	}
	if all := quizJSON[quizQuestionsResponse](t, previewGet(t, srv, base+"/questions?count=5", cookies, false)).Questions; len(all) != 5 {
		t.Errorf("count=5 returned %d questions", len(all))
	}
	for model, want := range map[any]int64{&store.CardState{}: 3, &store.Review{}: 0} {
		var rows int64
		if err := db.Model(model).Count(&rows).Error; err != nil || rows != want {
			t.Errorf("%T rows after quizzes = %d (%v), want %d", model, rows, err, want)
		}
	}
}

func TestDeckQuizRejectsMalformedOptions(t *testing.T) {
	srv, db, ownerID, cookies, _ := newNotesServer(t)
	deck := seedReviewDeck(t, db, ownerID, "Quiz options deck")
	for _, query := range []string{"count=0", "count=51", "count=abc", "scope=mine", "direction=up", "direction="} {
		if rec := previewGet(t, srv, "/api/v1/decks/"+deck.PublicID+"/quiz/questions?"+query, cookies, false); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", query, rec.Code)
		}
	}
}

func TestQuizWordAudio(t *testing.T) {
	typeID := uint64(1)
	fields := map[uint64]quizFields{1: {word: "w", translation: "t", audio: []string{"uk", "us"}}}
	for _, tc := range []struct{ json, base, want string }{
		{`{"w":"a","t":"b","uk":"","us":"[sound:a b.mp3] - [sound:c.mp3]"}`, "/fm/x/", "/fm/x/a%20b.mp3"},
		{`{"w":"a","t":"b","us":"[sound:a.mp3]"}`, "", ""},
		{`{"w":"a","t":"b"}`, "/fm/x/", ""},
	} {
		got, err := quizWord(&store.Note{NoteTypeID: &typeID, FieldsJSON: tc.json}, fields, tc.base)
		if err != nil || got.Audio != tc.want {
			t.Errorf("audio of %s = %q (%v), want %q", tc.json, got.Audio, err, tc.want)
		}
	}
}
