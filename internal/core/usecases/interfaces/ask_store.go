package interfaces

import (
	"context"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
)

// AskBatch is the unseen half of the saved asks: how many were created after an instant, the
// newest page of them and the oldest matching creation. The count is the whole batch; the items
// are only what a caller shows.
type AskBatch struct {
	Count  int
	Asks   []entities.Ask
	Oldest time.Time
}

// AskStore persists questions and answers in the vault's asks/ area.
type AskStore interface {
	Write(ctx context.Context, ask entities.Ask) error
	Get(ctx context.Context, id ulid.ULID) (entities.Ask, error)
	// SetTitle stores a derived title only while the ask still exists and has none. It returns the
	// current record and never touches UpdatedAt or recreates a deleted ask.
	SetTitle(ctx context.Context, id ulid.ULID, title string) (entities.Ask, error)
	List(ctx context.Context, limit, offset int) ([]entities.Ask, error)
	Delete(ctx context.Context, id ulid.ULID) error
	// CreatedSince answers the asks whose stored creation is strictly later than since, newest
	// first and bounded. It reads no full history into the caller.
	CreatedSince(ctx context.Context, since time.Time, limit int) (AskBatch, error)
	// NewestCreated is the latest stored creation, or the zero time for an empty area. A malformed
	// file is skipped.
	NewestCreated(ctx context.Context) (time.Time, error)
	// Normalize rewrites legacy [[claim:...]] citations in saved answers to ordinary Markdown links.
	// It returns the number of files it changed.
	Normalize(ctx context.Context) (int, error)
}
