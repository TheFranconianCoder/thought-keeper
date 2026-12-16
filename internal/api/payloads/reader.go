package payloads

import (
	"time"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
)

// ReaderState is GET /api/v1/reader: the vault's Ask seen watermark. An empty value means the
// answer batch has not been acknowledged, not that nothing has happened.
type ReaderState struct {
	AsksSeenAt string `json:"asks_seen_at,omitempty"`
}

// ReaderActivation is POST /api/v1/reader/active. Since is the baseline the Ask list marks from —
// the watermark before the call — and SeenAt is the watermark after it; an empty Since means the
// first acknowledgment, when nothing is unseen.
type ReaderActivation struct {
	Since  string `json:"since,omitempty"`
	SeenAt string `json:"seen_at"`
	First  bool   `json:"first,omitempty"`
}

// ReaderStateFromUseCase maps the watermark to its wire shape.
func ReaderStateFromUseCase(st entities.ReaderState) ReaderState {
	return ReaderState{AsksSeenAt: readerInstant(st.AsksSeenAt)}
}

// ReaderActivationFromUseCase maps one acknowledgment to its wire shape.
func ReaderActivationFromUseCase(act entities.ReaderActivation) ReaderActivation {
	out := ReaderActivation{
		SeenAt: readerInstant(act.SeenAt),
		First:  act.First,
	}
	if !act.First {
		out.Since = readerInstant(act.Since)
	}
	return out
}

// readerInstant formats a watermark instant, or empty for the zero time.
func readerInstant(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}
