package entities

import (
	"time"

	"github.com/oklog/ulid/v2"
)

// Ask is one persisted question and its answer. It is a RECORD of a conversation with the claims,
// not a page: it lives in the vault's asks/ directory and is written automatically when a query
// succeeds. The ID is the query run's ID, so a saved answer can always be traced back to the run.
type Ask struct {
	ID ulid.ULID
	// Title is derived once from the answer and stored with the record. Empty means no title has
	// been derived yet; the UI falls back to the question. It is metadata: rewriting it never
	// moves UpdatedAt.
	Title    string
	Question string
	Answer   string
	// Tags are automatic labels derived from the answer's cited claim topics (or, without
	// citations, from the question's meaningful words). They are a label on the saved query list,
	// never a filter on retrieval.
	Tags []string
	// Source is the hash of the one source the question was scoped to, or empty for a vault-wide
	// answer. A scoped answer may only cite that source and its claims.
	Source string
	// Automation is the provenance of a scheduled answer, or nil for a person-asked question. The
	// rule's NAME is resolved at read time and never stored: a renamed rule is named by its current
	// name, and a deleted rule falls back to the slug.
	Automation *AskAutomation
	// Unread marks a finished answer the reader has not opened yet. It is metadata: opening the
	// answer clears it without moving UpdatedAt.
	Unread    bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

// AskAutomation names the rule that produced a scheduled answer and the absolute window it covered.
// The window is recorded on the answer so a reader can always tell which batch it describes
// (ADR 0017).
type AskAutomation struct {
	Slug string
	From time.Time
	To   time.Time
}
