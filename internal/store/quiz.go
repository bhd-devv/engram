package store

import (
	"context"
	"fmt"
)

// QuizNoteRef is one note a quiz can ask about, without its content.
type QuizNoteRef struct {
	ID uint64
	// Studied reports that the user has rated at least one card of the note.
	Studied bool
}

// ListQuizRefs returns the deck's notes of the given note types together with the user's own
// studied flag. It reads no content, so the caller can sample a large deck before loading fields.
func (s *NoteStore) ListQuizRefs(ctx context.Context, deckID, userID uint64, noteTypeIDs []uint64) ([]QuizNoteRef, error) {
	refs := []QuizNoteRef{}
	if len(noteTypeIDs) == 0 {
		return refs, nil
	}
	studied := s.db.Table("cards").
		Select("cards.note_id").
		Joins("JOIN card_states ON card_states.card_id = cards.id").
		Joins("JOIN notes ON notes.id = cards.note_id").
		Where("notes.deck_id = ? AND card_states.user_id = ? AND card_states.state <> ? AND cards.deleted_at IS NULL",
			deckID, userID, CardStateNew)
	err := s.db.WithContext(ctx).Model(&Note{}).
		Select("notes.id AS id, CASE WHEN notes.id IN (?) THEN 1 ELSE 0 END AS studied", studied).
		Where("notes.deck_id = ? AND notes.note_type_id IN ?", deckID, noteTypeIDs).
		Order("notes.id").
		Scan(&refs).Error
	if err != nil {
		return nil, fmt.Errorf("list quiz notes of deck %d: %w", deckID, err)
	}
	return refs, nil
}

// QuizNotes loads the fields of the given notes, in no particular order.
func (s *NoteStore) QuizNotes(ctx context.Context, ids []uint64) ([]Note, error) {
	notes := []Note{}
	if len(ids) == 0 {
		return notes, nil
	}
	err := s.db.WithContext(ctx).
		Select("id", "public_id", "note_type_id", "fields_json").
		Where("id IN ?", ids).
		Find(&notes).Error
	if err != nil {
		return nil, fmt.Errorf("load quiz notes: %w", err)
	}
	return notes, nil
}
