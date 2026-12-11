package entities

import "time"

// ReaderScope names the lens a client became active on. Only the Sources list acknowledges the
// source batch, and only the Ask list acknowledges the answer batch; the Start lens summarizes both
// and settles neither.
type ReaderScope string

const (
	// ReaderScopeStart is the Start lens, the front door.
	ReaderScopeStart ReaderScope = "start"
	// ReaderScopeSources is the Sources lens, which owns the source batch.
	ReaderScopeSources ReaderScope = "sources"
	// ReaderScopeAsks is the Ask lens, which owns the answer batch.
	ReaderScopeAsks ReaderScope = "asks"
)

// Valid reports whether the scope names a lens.
func (s ReaderScope) Valid() bool {
	return s == ReaderScopeStart || s == ReaderScopeSources || s == ReaderScopeAsks
}

// ReaderState is the reader's view of the vault's activity: ONE instant per batch. SourcesSeenAt
// bounds arrivals and page content changes; AsksSeenAt bounds finished answers. Neither batch
// borrows the other's instant, and no client keeps one. It is one record per vault, not per client,
// so a source the phone has seen is not new on the desktop. A zero value means that batch has not
// been acknowledged yet; it is not "everything is new".
type ReaderState struct {
	SourcesSeenAt time.Time
	AsksSeenAt    time.Time
}

// ReaderActivation is the answer to a client that became active on a lens. Scope echoes the lens.
// Since is the watermark of that lens's batch before the visit — the baseline it marks from — and
// SeenAt is the watermark after it. First is true when the vault had none yet: nothing is new then,
// and the first acknowledgment initializes the record instead of flagging the whole corpus.
//
// Opening the Sources list moves the source instant; opening the Ask list moves the answer instant.
// The front door answers the current baselines and moves nothing, because it only summarizes the
// batches the lists still mark.
type ReaderActivation struct {
	Scope  ReaderScope
	Since  time.Time
	SeenAt time.Time
	First  bool
}
