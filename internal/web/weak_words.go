package web

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"git.nite07.com/nite/engram/internal/api"
	"git.nite07.com/nite/engram/internal/auth"
	"git.nite07.com/nite/engram/internal/notetype"
	"git.nite07.com/nite/engram/internal/reviewday"
	"git.nite07.com/nite/engram/internal/store"
)

// Weak words: a list of the words the caller rated below Easy, for reading only.
//
// The endpoints only read. Looking at a word is not a recall attempt, so the list neither grades a card nor moves its
// schedule.

// weakWordsPerPage is the fixed page size of the list.
const weakWordsPerPage = 100

// registerWeakWordsRoutes mounts the page and its JSON endpoint, each for all visible decks and for one deck.
//
// Skipped when a dependency is not wired, so a Server can be constructed without them.
func (s *Server) registerWeakWordsRoutes(router *gin.Engine) {
	if s.sessions == nil || s.decks == nil || s.notes == nil || s.db == nil {
		return
	}
	router.GET("/weak-words", s.weakWordsRoute)
	router.GET("/decks/:id/weak-words", s.deckPreviewPageRoute)
	router.GET("/api/v1/weak-words", s.weakWordsAll)
	router.GET("/api/v1/decks/:id/weak-words", s.weakWordsDeck)
}

// weakWord is one row of the list, as plain text.
type weakWord struct {
	NoteID       string `json:"note_id"`
	Word         string `json:"word"`
	PartOfSpeech string `json:"part_of_speech"`
	Meaning      string `json:"meaning"`
	Rating       int    `json:"rating"`
}

// weakWordsResponse is one page. Counts covers the whole period, whatever ratings are selected; Total counts only the
// selected ratings.
type weakWordsResponse struct {
	Words   []weakWord  `json:"words"`
	Counts  map[int]int `json:"counts"`
	Total   int         `json:"total"`
	Page    int         `json:"page"`
	PerPage int         `json:"per_page"`
}

// weakWordsRoute serves GET /weak-words: the app shell for a signed-in user.
func (s *Server) weakWordsRoute(c *gin.Context) {
	if _, ok := s.requireUser(c); !ok {
		return
	}
	s.shell.ServeIndex(c)
}

// weakWordsAll serves GET /api/v1/weak-words over every deck visible to the caller.
func (s *Server) weakWordsAll(c *gin.Context) {
	user, ok := auth.CurrentUser(c)
	if !ok || user.Status != store.StatusActive {
		writeRenderError(c, http.StatusUnauthorized, api.CodeUnauthorized)
		return
	}
	s.writeWeakWords(c, user, 0)
}

// weakWordsDeck serves GET /api/v1/decks/:id/weak-words for a reader of the deck.
func (s *Server) weakWordsDeck(c *gin.Context) {
	deck, user, ok := s.previewDeck(c)
	if !ok {
		return
	}
	s.writeWeakWords(c, user, deck.ID)
}

// writeWeakWords answers ?period=today|all&rating=1&rating=2&page=N. A zero deckID means all visible decks.
func (s *Server) writeWeakWords(c *gin.Context, user *store.User, deckID uint64) {
	today, ratings, page, ok := weakWordsOptions(c)
	if !ok {
		writeRenderError(c, http.StatusBadRequest, api.CodeInvalidRequest)
		return
	}
	fail := func(err error) {
		s.logger.Error("list weak words failed", "user_id", user.ID, "deck_id", deckID, "error", err)
		writeRenderError(c, http.StatusInternalServerError, api.CodeInternal)
	}
	day := ""
	if today {
		day = reviewday.Day(time.Now(), reviewday.Location(user.Timezone), reviewday.ResolveCutoff(user.DayCutoffHour))
	}
	ctx := c.Request.Context()
	refs, err := store.NewReviewStore(s.db).ListWeakNotes(ctx, user.ID, deckID, day)
	if err != nil {
		fail(err)
		return
	}
	out := weakWordsResponse{Words: []weakWord{}, Counts: map[int]int{1: 0, 2: 0, 3: 0}, Page: page, PerPage: weakWordsPerPage}
	selected := make([]store.WeakNoteRef, 0, len(refs))
	for _, ref := range refs {
		out.Counts[ref.Rating]++
		if slices.Contains(ratings, ref.Rating) {
			selected = append(selected, ref)
		}
	}
	out.Total = len(selected)
	// Comparing before multiplying keeps an absurd page number from overflowing the offset.
	if page > (len(selected)+weakWordsPerPage-1)/weakWordsPerPage {
		c.JSON(http.StatusOK, out)
		return
	}
	start := (page - 1) * weakWordsPerPage
	selected = selected[start:min(start+weakWordsPerPage, len(selected))]

	ids := make([]uint64, len(selected))
	for i, ref := range selected {
		ids[i] = ref.NoteID
	}
	notes, err := s.notes.QuizNotes(ctx, ids)
	if err != nil {
		fail(err)
		return
	}
	typeIDs := []uint64{}
	for i := range notes {
		if id := notes[i].NoteTypeID; id != nil && !slices.Contains(typeIDs, *id) {
			typeIDs = append(typeIDs, *id)
		}
	}
	types, err := store.NewNoteTypeStore(s.db).ByIDs(ctx, typeIDs)
	if err != nil {
		fail(err)
		return
	}
	configs := make(map[uint64]notetype.Config, len(types))
	for id, noteType := range types {
		cfg, err := noteType.Config()
		if err != nil {
			fail(err)
			return
		}
		configs[id] = cfg
	}
	words := make(map[uint64]weakWord, len(notes))
	for i := range notes {
		word, err := weakWordOf(&notes[i], configs)
		if err != nil {
			fail(err)
			return
		}
		words[notes[i].ID] = word
	}
	for _, ref := range selected {
		// A note deleted between the two reads has no row.
		if word, found := words[ref.NoteID]; found {
			word.Rating = ref.Rating
			out.Words = append(out.Words, word)
		}
	}
	c.JSON(http.StatusOK, out)
}

// weakWordOf reads one note as plain text. A vocabulary note gives its word, part of speech and translation. Any other
// note gives its first two fields that hold text, in the note type's field order.
func weakWordOf(note *store.Note, configs map[uint64]notetype.Config) (weakWord, error) {
	word := weakWord{NoteID: note.PublicID}
	if note.NoteTypeID == nil {
		return word, nil
	}
	cfg := configs[*note.NoteTypeID]
	if fields, ok := quizFieldsOf(cfg); ok {
		entry, err := quizWord(note, map[uint64]quizFields{*note.NoteTypeID: fields}, "")
		if err != nil {
			return word, err
		}
		word.Word, word.PartOfSpeech, word.Meaning = entry.Word, entry.PartOfSpeech, entry.Meaning
		return word, nil
	}
	values := map[string]string{}
	if err := json.Unmarshal([]byte(note.FieldsJSON), &values); err != nil {
		return word, err
	}
	for _, field := range cfg.Fields {
		text := notetype.PlainText(values[field.ID])
		if text == "" {
			continue
		}
		if word.Word != "" {
			word.Meaning = text
			break
		}
		word.Word = text
	}
	return word, nil
}

// weakWordsOptions parses the query. A missing parameter takes its default (today, every rating, page 1); a malformed one
// is a request error rather than a silent fallback, so a client never shows a list the learner did not ask for.
func weakWordsOptions(c *gin.Context) (today bool, ratings []int, page int, ok bool) {
	switch c.DefaultQuery("period", "today") {
	case "today":
		today = true
	case "all":
	default:
		return false, nil, 0, false
	}
	for _, raw := range c.QueryArray("rating") {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 3 {
			return false, nil, 0, false
		}
		ratings = append(ratings, value)
	}
	if len(ratings) == 0 {
		ratings = []int{1, 2, 3}
	}
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 {
		return false, nil, 0, false
	}
	return today, ratings, page, true
}
