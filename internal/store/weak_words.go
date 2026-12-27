package store

import (
	"context"
	"fmt"
)

// Every rating below ratingEasy marks a word the user did not report as fully known.
const ratingEasy = 4

// WeakNoteRef is one note the user rated below Easy, without its content.
type WeakNoteRef struct {
	NoteID uint64
	// Rating is 1 (Again), 2 (Hard) or 3 (Good).
	Rating int
}

// ListWeakNotes returns the notes userID rated below Easy, the lowest rating first and the most recently rated first
// within one rating.
//
// With a non-empty reviewDay a note's rating is the lowest one given on that review day, so a word failed today stays
// listed after a later Easy. With an empty reviewDay it is the last rating of the card, so an Easy removes the word. A
// note with several cards appears once, with the lowest rating among them.
//
// Only decks visible to the user are read; a non-zero deckID narrows the result to that deck.
func (s *ReviewStore) ListWeakNotes(ctx context.Context, userID, deckID uint64, reviewDay string) ([]WeakNoteRef, error) {
	rated := s.db.Table("reviews").
		Select("card_id, rating, reviewed_at, ROW_NUMBER() OVER (PARTITION BY card_id ORDER BY reviewed_at DESC, id DESC) AS recency").
		Where("user_id = ?", userID)
	if reviewDay != "" {
		rated = rated.Where("review_day = ?", reviewDay)
	}
	query := s.db.WithContext(ctx).Table("(?) AS r", rated).
		Select("n.id AS note_id, MIN(r.rating) AS rating").
		Joins("JOIN cards AS c ON c.id = r.card_id AND c.deleted_at IS NULL").
		Joins("JOIN notes AS n ON n.id = c.note_id AND n.deleted_at IS NULL").
		Where("n.deck_id IN (?)", visibleDeckIDsQuery(s.db, userID)).
		Where("r.rating BETWEEN 1 AND ?", ratingEasy-1)
	if reviewDay == "" {
		query = query.Where("r.recency = 1")
	}
	if deckID != 0 {
		query = query.Where("n.deck_id = ?", deckID)
	}
	refs := []WeakNoteRef{}
	if err := query.Group("n.id").
		Order("MIN(r.rating), MAX(r.reviewed_at) DESC, n.id").
		Scan(&refs).Error; err != nil {
		return nil, fmt.Errorf("list weak notes of user %d: %w", userID, err)
	}
	return refs, nil
}
