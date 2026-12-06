package usecases

import (
	"context"
	"time"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/listing"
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

// recordListingCandidates keeps the detected article cards in the record so the reader's listing
// confirmation never has to fetch and render the same URL a second time.
func recordListingCandidates(ctx context.Context, steps interfaces.StepTracker, hash string, items []listing.Item, next string) {
	if steps == nil {
		return
	}
	candidates := make([]entities.ListingCandidate, 0, len(items))
	for _, it := range items {
		candidates = append(candidates, entities.ListingCandidate{URL: it.URL, Title: it.Title, Date: it.Date})
	}
	_ = steps.SetListingCandidates(ctx, hash, candidates, next) //nolint:errcheck // the record is a light; a lost offer only costs one extra read
}
