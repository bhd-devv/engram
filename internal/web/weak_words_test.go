package web

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"git.nite07.com/nite/engram/internal/reviewday"
	"git.nite07.com/nite/engram/internal/store"
)

// rateNote appends one review of the note's first card, ago before now, on the review day that instant falls on.
func rateNote(t *testing.T, db *gorm.DB, user *store.User, noteID uint64, rating int, ago time.Duration) {
	t.Helper()
	var card store.Card
	if err := db.Where("note_id = ?", noteID).Order("id").First(&card).Error; err != nil {
		t.Fatalf("load card: %v", err)
	}
	at := time.Now().UTC().Add(-ago)
	day := reviewday.Day(at, reviewday.Location(user.Timezone), reviewday.ResolveCutoff(user.DayCutoffHour))
	if err := db.Create(&store.Review{CardID: card.ID, UserID: user.ID, Rating: rating, GradeSource: "self",
		ReviewedAt: at, ReviewDay: day}).Error; err != nil {
		t.Fatalf("create review: %v", err)
	}
}

func loadUser(t *testing.T, db *gorm.DB, id uint64) *store.User {
	t.Helper()
	var user store.User
	if err := db.First(&user, id).Error; err != nil {
		t.Fatalf("load user: %v", err)
	}
	return &user
}

func weakWordList(body weakWordsResponse) []string {
	out := []string{}
	for _, word := range body.Words {
		out = append(out, fmt.Sprintf("%s:%d", word.Word, word.Rating))
	}
	return out
}

func TestWeakWordsPeriodsAndRatings(t *testing.T) {
	srv, db, ownerID, cookies, _ := newNotesServer(t)
	user := loadUser(t, db, ownerID)
	deck := seedReviewDeck(t, db, ownerID, "Words")
	notes := seedVocabulary(t, db, deck.ID, 7)
	const day = 24 * time.Hour
	rateNote(t, db, user, notes[0].ID, 1, 3*time.Millisecond) // failed, then Easy, both today
	rateNote(t, db, user, notes[0].ID, 4, 0)
	rateNote(t, db, user, notes[1].ID, 3, 0)     // Good today
	rateNote(t, db, user, notes[2].ID, 4, 0)     // only Easy
	rateNote(t, db, user, notes[3].ID, 2, 3*day) // Hard some days ago
	rateNote(t, db, user, notes[4].ID, 1, 5*day) // Again, then Easy, both some days ago
	rateNote(t, db, user, notes[4].ID, 4, 3*day)
	rateNote(t, db, user, notes[5].ID, 1, 2*day) // Again some days ago
	other := seedReviewDeck(t, db, ownerID, "Other")
	basic := seedBasic(t, db, other.ID, "<b>front</b>", "back")
	rateNote(t, db, user, basic.ID, 2, 2*day)

	all := "/api/v1/weak-words"
	one := "/api/v1/decks/" + deck.PublicID + "/weak-words"
	for _, tc := range []struct {
		path string
		want []string
	}{
		{all, []string{"word0:1", "word1:3"}},
		{all + "?period=today&rating=3", []string{"word1:3"}},
		{all + "?period=all", []string{"word5:1", "front:2", "word3:2", "word1:3"}},
		{all + "?period=all&rating=1&rating=2", []string{"word5:1", "front:2", "word3:2"}},
		{all + "?period=all&page=2", []string{}},
		{all + "?period=all&page=9223372036854775807", []string{}},
		{one + "?period=all", []string{"word5:1", "word3:2", "word1:3"}},
	} {
		body := quizJSON[weakWordsResponse](t, previewGet(t, srv, tc.path, cookies, false))
		if got := weakWordList(body); !slices.Equal(got, tc.want) {
			t.Errorf("GET %s = %v, want %v", tc.path, got, tc.want)
		}
	}

	body := quizJSON[weakWordsResponse](t, previewGet(t, srv, all+"?period=all&rating=2", cookies, false))
	if body.Counts[1] != 1 || body.Counts[2] != 2 || body.Counts[3] != 1 || body.Total != 2 {
		t.Errorf("counts = %v total = %d, want every rating counted and only the selected ones in total", body.Counts, body.Total)
	}
	if w := body.Words[0]; w.Word != "front" || w.Meaning != "back" || w.NoteID != basic.PublicID {
		t.Errorf("basic note = %+v, want its first two fields as plain text", w)
	}
	if w := body.Words[1]; w.Meaning != "meaning3; other3" || w.PartOfSpeech != "noun" {
		t.Errorf("vocabulary note = %+v, want its translation and part of speech", w)
	}

	for _, query := range []string{"period=week", "rating=4", "rating=x", "page=0", "page=x"} {
		if rec := previewGet(t, srv, all+"?"+query, cookies, false); rec.Code != http.StatusBadRequest {
			t.Errorf("GET ?%s = %d, want 400", query, rec.Code)
		}
	}
}

func TestWeakWordsPaging(t *testing.T) {
	srv, db, ownerID, cookies, _ := newNotesServer(t)
	user := loadUser(t, db, ownerID)
	deck := seedReviewDeck(t, db, ownerID, "Many words")
	for _, note := range seedVocabulary(t, db, deck.ID, weakWordsPerPage+2) {
		rateNote(t, db, user, note.ID, 2, 0)
	}
	seen := map[string]bool{}
	for page, want := range map[int]int{1: weakWordsPerPage, 2: 2} {
		body := quizJSON[weakWordsResponse](t, previewGet(t, srv, fmt.Sprintf("/api/v1/weak-words?page=%d", page), cookies, false))
		if len(body.Words) != want || body.Total != weakWordsPerPage+2 {
			t.Errorf("page %d has %d words of %d, want %d", page, len(body.Words), body.Total, want)
		}
		for _, word := range body.Words {
			seen[word.NoteID] = true
		}
	}
	if len(seen) != weakWordsPerPage+2 {
		t.Errorf("the pages hold %d distinct words, want %d", len(seen), weakWordsPerPage+2)
	}
}

// TestWeakWordsAccess checks that a list holds only the caller's own ratings on decks the caller can read, and that
// reading it leaves the review log unchanged.
func TestWeakWordsAccess(t *testing.T) {
	srv, db, ownerID, cookies, csrf := newNotesServer(t)
	deck := seedReviewDeck(t, db, ownerID, "Shared words")
	notes := seedVocabulary(t, db, deck.ID, 2)
	rateNote(t, db, loadUser(t, db, ownerID), notes[0].ID, 1, 0)
	strangerID, stranger, _ := createUserAndLogin(t, srv, db, "weak-stranger")
	// A rating left over from a grant that has since been revoked.
	rateNote(t, db, loadUser(t, db, strangerID), notes[1].ID, 2, 0)

	all := "/api/v1/weak-words"
	one := "/api/v1/decks/" + deck.PublicID + "/weak-words"
	for _, tc := range []struct {
		path    string
		cookies []*http.Cookie
		want    int
	}{{all, nil, 401}, {one, nil, 401}, {one, stranger, 403}, {"/api/v1/decks/no-such-deck/weak-words", cookies, 404}} {
		if rec := previewGet(t, srv, tc.path, tc.cookies, false); rec.Code != tc.want {
			t.Errorf("GET %s = %d, want %d", tc.path, rec.Code, tc.want)
		}
	}
	if got := weakWordList(quizJSON[weakWordsResponse](t, previewGet(t, srv, all, stranger, false))); len(got) != 0 {
		t.Errorf("without a grant the stranger sees %v, want nothing", got)
	}
	grantRole(t, srv, deck.ID, strangerID, store.RoleReader, cookies, csrf)
	for _, path := range []string{all, one} {
		if got := weakWordList(quizJSON[weakWordsResponse](t, previewGet(t, srv, path, stranger, false))); !slices.Equal(got, []string{"word1:2"}) {
			t.Errorf("reader GET %s = %v, want only their own rating", path, got)
		}
	}
	var reviews int64
	if err := db.Model(&store.Review{}).Count(&reviews).Error; err != nil || reviews != 2 {
		t.Errorf("reviews = %d (error %v), want the 2 seeded rows", reviews, err)
	}
}
