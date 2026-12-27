package store

import (
	"context"
	"slices"
	"testing"
	"time"
)

// TestListWeakNotes covers the rules that depend on the database engine: the last rating of a card, a tie between two
// ratings of the same instant, and one row for a note with several cards.
func TestListWeakNotes(t *testing.T) {
	for name, db := range gateDatabases(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			create := func(row any) {
				t.Helper()
				if err := db.Create(row).Error; err != nil {
					t.Fatalf("create %T: %v", row, err)
				}
			}
			now := time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC)
			user := gateUser("weak", RoleUser)
			create(user)
			deck := &Deck{OwnerUserID: user.ID, Name: "Words", CreatedAt: now}
			create(deck)
			noteType := &NoteType{DeckID: deck.ID, Name: "Type", ConfigJSON: "{}", CreatedAt: now, UpdatedAt: now}
			create(noteType)
			rate := func(card *Card, rating int, at time.Time) {
				create(&Review{CardID: card.ID, UserID: user.ID, Rating: rating, GradeSource: "self",
					ReviewedAt: at, ReviewDay: at.Format("2006-01-02")})
			}
			note := func(cards int) (uint64, []*Card) {
				n := &Note{DeckID: deck.ID, NoteTypeID: &noteType.ID, FieldsJSON: "{}", TagsJSON: "[]", CreatedAt: now, UpdatedAt: now}
				create(n)
				out := make([]*Card, cards)
				for i := range out {
					out[i] = &Card{NoteID: n.ID, Template: string(rune('a' + i)), Ordinal: i, CreatedAt: now}
					create(out[i])
				}
				return n.ID, out
			}
			yesterday := now.AddDate(0, 0, -1)

			recovered, cards := note(1)
			rate(cards[0], 1, now)
			rate(cards[0], 4, now) // the same instant: the later row is the last rating
			twoCards, cards := note(2)
			rate(cards[0], 3, now)
			rate(cards[1], 2, yesterday)
			old, cards := note(1)
			rate(cards[0], 2, yesterday.Add(time.Hour))

			for _, tc := range []struct {
				day  string
				want []WeakNoteRef
			}{
				{"2026-05-02", []WeakNoteRef{{recovered, 1}, {twoCards, 3}}},
				{"", []WeakNoteRef{{twoCards, 2}, {old, 2}}},
			} {
				got, err := NewReviewStore(db).ListWeakNotes(ctx, user.ID, deck.ID, tc.day)
				if err != nil {
					t.Fatalf("ListWeakNotes(%q): %v", tc.day, err)
				}
				if !slices.Equal(got, tc.want) {
					t.Errorf("ListWeakNotes(%q) = %v, want %v", tc.day, got, tc.want)
				}
			}
		})
	}
}
