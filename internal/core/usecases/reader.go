package usecases

import (
	"context"
	"sync"
	"time"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/interfaces"
)

// Reader is the use case of the vault's Ask seen watermark: the finished answers the Ask list has
// not been opened on yet.
//
// The Ask list owns the answer acknowledgment; the Start lens only summarizes the batch the list
// still marks, so the view and its statistic can never disagree. The watermark is ONE per vault,
// never per client: the first client that opens Ask acknowledges the batch for every client. A
// client's active phase only decides WHEN to acknowledge; no identity and no per-client state are
// stored.
type Reader struct {
	Store interfaces.ReaderStore
	// Asks answers the newest stored creation for the answer batch. Nil leaves the batch empty (a
	// unit test without a vault).
	Asks  interfaces.AskStore
	Clock interfaces.Clock

	// mu serializes the read-modify-write: two clients opening Ask at the same moment must not both
	// claim the same batch.
	mu sync.Mutex
}

// State returns the Ask watermark as it is, without acknowledging anything.
func (uc *Reader) State(ctx context.Context) (entities.ReaderState, error) {
	return uc.Store.Read(ctx)
}

// Activate answers the Ask lens that just became active with the baseline it marks from, and lets
// the list acknowledge everything that happened up to now.
//
// The watermark only moves FORWARD, and only when there is something later: an acknowledgment that
// finds nothing newer writes nothing, so no other client is reloaded for nothing. The first
// acknowledgment initializes it to "now": the whole archive is the baseline, never "all of it is
// unseen" — a reader who opens a fresh vault does not want every answer flagged.
func (uc *Reader) Activate(ctx context.Context) (entities.ReaderActivation, error) {
	uc.mu.Lock()
	defer uc.mu.Unlock()

	state, err := uc.Store.Read(ctx)
	if err != nil {
		return entities.ReaderActivation{}, err
	}
	previous := state.AsksSeenAt
	act := entities.ReaderActivation{
		Since:  previous,
		SeenAt: previous,
		First:  previous.IsZero(),
	}
	return uc.activateAsks(ctx, act, previous)
}

// activateAsks acknowledges the answer batch from the newest stored creation. The answer record
// stores RFC3339 seconds, so the target is the newest creation and "now" is used only for the first
// acknowledgment.
func (uc *Reader) activateAsks(ctx context.Context, act entities.ReaderActivation, previous time.Time) (entities.ReaderActivation, error) {
	var newest time.Time
	if uc.Asks != nil {
		at, err := uc.Asks.NewestCreated(ctx)
		if err != nil {
			return entities.ReaderActivation{}, err
		}
		newest = at
	}
	now := uc.Clock.Now().UTC().Truncate(time.Second)
	target := newest
	if previous.IsZero() {
		target = now
		if newest.After(target) {
			target = newest
		}
	}
	if !previous.IsZero() && !target.After(previous) {
		return act, nil
	}
	if err := uc.Store.WriteAsksSeen(ctx, target); err != nil {
		return entities.ReaderActivation{}, err
	}
	act.SeenAt = target
	return act, nil
}
