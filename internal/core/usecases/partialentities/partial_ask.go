package partialentities

import (
	"time"

	"github.com/oklog/ulid/v2"
)

// PartialAsk is the DTO for one persisted question/answer.
type PartialAsk struct {
	ID         ulid.ULID
	Title      string
	Question   string
	Answer     string
	Tags       []string
	Source     string
	Automation *PartialAskAutomation
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// PartialAskAutomation is the provenance of a scheduled answer. Name is the rule's CURRENT name
// (or its slug when the rule is gone), resolved at read time and never stored.
type PartialAskAutomation struct {
	Slug string
	Name string
	From time.Time
	To   time.Time
}

// PartialUnseenAsk is one answer in the Start card's unseen batch.
type PartialUnseenAsk struct {
	ID         ulid.ULID
	Title      string
	Question   string
	Automation *PartialAskAutomation
	CreatedAt  time.Time
}
