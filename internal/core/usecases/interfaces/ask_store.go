package interfaces

import (
	"context"

	"github.com/oklog/ulid/v2"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
)

// AskStore persists questions and answers in the vault's asks/ area.
type AskStore interface {
	Write(ctx context.Context, ask entities.Ask) error
	Get(ctx context.Context, id ulid.ULID) (entities.Ask, error)
	// SetTitle stores a derived title only while the ask still exists and has none. It returns the
	// current record and never touches UpdatedAt or recreates a deleted ask.
	SetTitle(ctx context.Context, id ulid.ULID, title string) (entities.Ask, error)
	List(ctx context.Context, limit, offset int) ([]entities.Ask, error)
	Delete(ctx context.Context, id ulid.ULID) error
	// MarkRead clears Unread if the ask still exists and has it set. It reports whether a write
	// happened, never touches UpdatedAt, and never recreates a deleted ask.
	MarkRead(ctx context.Context, id ulid.ULID) (entities.Ask, bool, error)
	// Normalize rewrites legacy [[claim:...]] citations in saved answers to ordinary Markdown links.
	// It returns the number of files it changed.
	Normalize(ctx context.Context) (int, error)
}
