package usecases

import (
	"context"
	"sync"
	"time"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/interfaces"
)

// Reader is the use case of the vault's seen watermarks: one instant per batch, the arrivals and
// page content changes in SourcesSeenAt, the finished answers in AsksSeenAt.
//
// The Sources list owns the source acknowledgment and the Ask list owns the answer acknowledgment;
// the Start lens only summarizes the batches the lists still mark, so a view and its statistic can
// never disagree. Each watermark is ONE per vault, never per client: the first client that opens a
// list acknowledges that batch for every client. A client's active phase only decides WHEN to
// acknowledge; no identity and no per-client state are stored.
type Reader struct {
	Store interfaces.ReaderStore
	Index interfaces.ReaderIndex
	// Asks answers the newest stored creation for the answer batch. Nil leaves the batch empty
	// (a unit test without a vault).
	Asks  interfaces.AskStore
	Clock interfaces.Clock

	// mu serializes the read-modify-write: two clients opening at the same moment must not both
	// claim the same batch.
	mu sync.Mutex
}

// State returns both watermarks as they are, without acknowledging anything.
func (uc *Reader) State(ctx context.Context) (entities.ReaderState, error) {
	return uc.Store.Read(ctx)
}

// Activate answers the lens that just became active with the baseline it marks from, and lets the
// list acknowledge everything that happened in ITS batch up to now.
//
// The watermark only moves FORWARD, and only when there is something later: an acknowledgment that
// finds nothing newer writes nothing, so no other client is reloaded for nothing. The first
// acknowledgment initializes it to "now": the whole batch is the baseline, never "all of it is new"
// — a reader who opens a fresh vault does not want every item flagged.
//
// The two batches never borrow each other's instant: a Sources acknowledgment leaves AsksSeenAt
// alone, and an Ask acknowledgment leaves SourcesSeenAt alone (ADR 0018).
func (uc *Reader) Activate(ctx context.Context, scope entities.ReaderScope) (entities.ReaderActivation, error) {
	uc.mu.Lock()
	defer uc.mu.Unlock()

	state, err := uc.Store.Read(ctx)
	if err != nil {
		return entities.ReaderActivation{}, err
	}
	// `start` is a summary, not a settling lens, so it answers the SOURCE batch's baseline (the
	// default case below). No client sends it any more — the front door reads GET /reader for both
	// instants — but the scope stays a valid request.
	previous := state.SourcesSeenAt
	if scope == entities.ReaderScopeAsks {
		previous = state.AsksSeenAt
	}
	// The answer is the batch as it stands: its baseline is the watermark itself. A lens that
	// settles nothing (the front door) gets exactly that.
	act := entities.ReaderActivation{
		Scope:  scope,
		Since:  previous,
		SeenAt: previous,
		First:  previous.IsZero(),
	}
	switch scope {
	case entities.ReaderScopeSources:
		return uc.activateSources(ctx, act, previous)
	case entities.ReaderScopeAsks:
		return uc.activateAsks(ctx, act, previous)
	default:
		return act, nil
	}
}

// activateSources acknowledges the arrival and change batch from the index.
func (uc *Reader) activateSources(ctx context.Context, act entities.ReaderActivation, previous time.Time) (entities.ReaderActivation, error) {
	newest, err := uc.Index.MaxSourceActivityAt(ctx)
	if err != nil {
		return entities.ReaderActivation{}, err
	}
	// The index stores the activity instants in milliseconds; keep the baseline on the same clock
	// so a later comparison is never off by a fraction the store cannot represent.
	now := uc.Clock.Now().UTC().Truncate(time.Millisecond)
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
	if err := uc.Store.WriteSeen(ctx, target); err != nil {
		return entities.ReaderActivation{}, err
	}
	act.SeenAt = target
	return act, nil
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
