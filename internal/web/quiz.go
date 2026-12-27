package web

import (
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"git.nite07.com/nite/engram/internal/api"
	"git.nite07.com/nite/engram/internal/notetype"
	"git.nite07.com/nite/engram/internal/quiz"
	"git.nite07.com/nite/engram/internal/store"
)

// Deck quiz: a reader checks how well they know a vocabulary deck with four-option or typed questions.
//
// The endpoints only read. A quiz never submits a review, because a guessed option would push a
// word the learner does not know far into the future. The correct answer travels with the question:
// a quiz is a self-check, its result is not stored and no other user sees it.

const (
	defaultQuizCount = 10
	maxQuizCount     = 50
	// quizPoolSize bounds how many notes one request loads. A random sample of this size holds
	// enough words of each common part of speech, and it keeps a huge deck from being read whole.
	quizPoolSize = 800
)

// quizSoundTag finds the first audio file name of a field.
var quizSoundTag = regexp.MustCompile(`\[sound:([^\]]+)\]`)

// registerQuizRoutes mounts the quiz page and its JSON endpoints.
//
// Skipped when a dependency is not wired, so a Server can be constructed without them.
func (s *Server) registerQuizRoutes(router *gin.Engine) {
	if s.sessions == nil || s.decks == nil || s.notes == nil || s.db == nil {
		return
	}
	// The page has the preview page's access rule: a signed-in user with the reader role.
	router.GET("/decks/:id/quiz", s.deckPreviewPageRoute)
	router.GET("/api/v1/decks/:id/quiz", s.deckQuizInfo)
	router.GET("/api/v1/decks/:id/quiz/questions", s.deckQuizQuestions)
}

// quizFields names the note type fields a quiz reads, by field id. partOfSpeech and definition are
// "" when the note type has no such field, and audio is empty when it has no audio field.
type quizFields struct {
	word         string
	translation  string
	partOfSpeech string
	definition   string
	audio        []string
}

// quizFieldsOf finds the vocabulary fields by name, ignoring case. A note type without both a
// Word and a Translation field cannot be asked about.
func quizFieldsOf(cfg notetype.Config) (quizFields, bool) {
	var fields quizFields
	for _, f := range cfg.Fields {
		switch strings.ToLower(strings.TrimSpace(f.Name)) {
		case "word":
			fields.word = f.ID
		case "translation":
			fields.translation = f.ID
		case "part of speech":
			fields.partOfSpeech = f.ID
		case "definition":
			fields.definition = f.ID
		case "audio", "audio uk", "audio us":
			fields.audio = append(fields.audio, f.ID)
		}
	}
	return fields, fields.word != "" && fields.translation != ""
}

// quizInfoResponse tells the client whether the deck can be quizzed and how many words each scope has.
type quizInfoResponse struct {
	Available bool `json:"available"`
	Total     int  `json:"total"`
	Studied   int  `json:"studied"`
}

// quizQuestionsResponse is one generated quiz. It holds fewer questions than requested when the
// scope has fewer words.
type quizQuestionsResponse struct {
	Questions []quiz.Question `json:"questions"`
}

// deckQuizInfo serves GET /api/v1/decks/:id/quiz.
func (s *Server) deckQuizInfo(c *gin.Context) {
	deck, user, ok := s.previewDeck(c)
	if !ok {
		return
	}
	refs, _, ok := s.quizRefs(c, deck, user)
	if !ok {
		return
	}
	info := quizInfoResponse{Available: len(refs) >= quiz.OptionCount, Total: len(refs)}
	for _, ref := range refs {
		if ref.Studied {
			info.Studied++
		}
	}
	c.JSON(http.StatusOK, info)
}

// deckQuizQuestions serves GET /api/v1/decks/:id/quiz/questions?count=&scope=&direction=.
//
// Every request draws new questions. The scope limits the words that are asked about; wrong options
// always come from the whole deck, so a learner with few studied words still gets a quiz.
func (s *Server) deckQuizQuestions(c *gin.Context) {
	deck, user, ok := s.previewDeck(c)
	if !ok {
		return
	}
	count, studiedOnly, direction, ok := quizOptions(c)
	if !ok {
		return
	}
	refs, fields, ok := s.quizRefs(c, deck, user)
	if !ok {
		return
	}
	rng := rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	rng.Shuffle(len(refs), func(i, j int) { refs[i], refs[j] = refs[j], refs[i] })

	// Twice the count leaves spare targets for entries that turn out to be blank.
	targetIDs, otherIDs := []uint64{}, []uint64{}
	for _, ref := range refs {
		if (ref.Studied || !studiedOnly) && len(targetIDs) < 2*count {
			targetIDs = append(targetIDs, ref.ID)
		} else {
			otherIDs = append(otherIDs, ref.ID)
		}
	}
	ids := append(append([]uint64{}, targetIDs...), otherIDs...)
	ids = ids[:min(len(ids), quizPoolSize)]
	notes, err := s.notes.QuizNotes(c.Request.Context(), ids)
	if err != nil {
		s.logger.Error("load deck quiz notes failed", "deck_id", deck.ID, "error", err)
		writeRenderError(c, http.StatusInternalServerError, api.CodeInternal)
		return
	}

	mediaBase := s.frameMediaBase(c.Request.Context(), user.ID, deck.ID)
	words := make(map[uint64]quiz.Word, len(notes))
	pool := make([]quiz.Word, 0, len(notes))
	for i := range notes {
		word, err := quizWord(&notes[i], fields, mediaBase)
		if err != nil {
			s.logger.Error("read deck quiz note failed", "note_id", notes[i].ID, "error", err)
			writeRenderError(c, http.StatusInternalServerError, api.CodeInternal)
			return
		}
		words[notes[i].ID] = word
		pool = append(pool, word)
	}
	targets := make([]quiz.Word, 0, len(targetIDs))
	for _, id := range targetIDs {
		targets = append(targets, words[id])
	}
	c.JSON(http.StatusOK, quizQuestionsResponse{Questions: quiz.Build(targets, pool, count, direction, rng)})
}

// quizRefs lists the deck's quizzable notes and the fields to read per note type. It writes the
// error response and reports false on failure.
func (s *Server) quizRefs(c *gin.Context, deck *store.Deck, user *store.User) ([]store.QuizNoteRef, map[uint64]quizFields, bool) {
	fail := func(err error) ([]store.QuizNoteRef, map[uint64]quizFields, bool) {
		s.logger.Error("list deck quiz notes failed", "deck_id", deck.ID, "error", err)
		writeRenderError(c, http.StatusInternalServerError, api.CodeInternal)
		return nil, nil, false
	}
	ctx := c.Request.Context()
	types, err := store.NewNoteTypeStore(s.db).ListByDeck(ctx, deck.ID)
	if err != nil {
		return fail(err)
	}
	fields := map[uint64]quizFields{}
	typeIDs := []uint64{}
	for i := range types {
		cfg, err := types[i].Config()
		if err != nil {
			return fail(err)
		}
		if f, ok := quizFieldsOf(cfg); ok {
			fields[types[i].ID] = f
			typeIDs = append(typeIDs, types[i].ID)
		}
	}
	refs, err := s.notes.ListQuizRefs(ctx, deck.ID, user.ID, typeIDs)
	if err != nil {
		return fail(err)
	}
	return refs, fields, true
}

// quizWord converts one note to plain text. The audio URL stays empty when the word has no audio or
// the media route is unavailable.
func quizWord(note *store.Note, byType map[uint64]quizFields, mediaBase string) (quiz.Word, error) {
	if note.NoteTypeID == nil {
		return quiz.Word{}, nil
	}
	fields := byType[*note.NoteTypeID]
	values := map[string]string{}
	if err := json.Unmarshal([]byte(note.FieldsJSON), &values); err != nil {
		return quiz.Word{}, err
	}
	word := quiz.Word{
		Word:         notetype.PlainText(values[fields.word]),
		PartOfSpeech: notetype.PlainText(values[fields.partOfSpeech]),
		Meaning:      notetype.PlainText(values[fields.translation]),
		Definition:   notetype.PlainText(values[fields.definition]),
	}
	if mediaBase == "" {
		return word, nil
	}
	for _, id := range fields.audio {
		if m := quizSoundTag.FindStringSubmatch(values[id]); m != nil {
			word.Audio = mediaBase + url.PathEscape(m[1])
			break
		}
	}
	return word, nil
}

// quizOptions parses the query. A present but malformed parameter is a request error rather than a
// silent fallback, so a client never shows a quiz the learner did not ask for.
func quizOptions(c *gin.Context) (count int, studiedOnly bool, direction quiz.Direction, ok bool) {
	count, direction = defaultQuizCount, quiz.DirectionMixed
	if raw, present := c.GetQuery("count"); present {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > maxQuizCount {
			writeRenderError(c, http.StatusBadRequest, api.CodeInvalidRequest)
			return 0, false, "", false
		}
		count = value
	}
	switch c.DefaultQuery("scope", "all") {
	case "all":
	case "studied":
		studiedOnly = true
	default:
		writeRenderError(c, http.StatusBadRequest, api.CodeInvalidRequest)
		return 0, false, "", false
	}
	if raw, present := c.GetQuery("direction"); present {
		direction = quiz.Direction(raw)
	}
	switch direction {
	case quiz.DirectionWord, quiz.DirectionMeaning, quiz.DirectionTyped, quiz.DirectionMixed:
		return count, studiedOnly, direction, true
	}
	writeRenderError(c, http.StatusBadRequest, api.CodeInvalidRequest)
	return 0, false, "", false
}
