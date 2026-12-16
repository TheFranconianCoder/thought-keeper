package interfaces

import (
	"context"
	"time"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
)

// ReaderStore reads and writes the vault's Ask seen watermark. It is a RECORD, not a cache: reindex
// leaves it alone, because a reader's view of what is unseen cannot be derived from the answers.
type ReaderStore interface {
	// Read returns the Ask watermark. A zero value means the batch has not been acknowledged yet;
	// a missing record is a vault no client has opened, not an error.
	Read(ctx context.Context) (entities.ReaderState, error)
	// WriteAsksSeen stores the acknowledged Ask instant atomically.
	WriteAsksSeen(ctx context.Context, at time.Time) error
}
