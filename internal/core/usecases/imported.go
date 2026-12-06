package usecases

import (
	"context"
	"time"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/interfaces"
)

// recordImported writes a new source's arrival into its record. The index row already carries the
// instant; this is the copy that survives a vault backup without index.db. SetImported only writes
// when the record has no arrival yet, so deduplicated intakes and refreshes cannot move it.
func recordImported(ctx context.Context, steps interfaces.StepTracker, hash string, at time.Time) {
	if steps == nil || at.IsZero() {
		return
	}
	_ = steps.SetImported(ctx, hash, at) //nolint:errcheck // the index and the step records are a light; the vault is the truth
}
