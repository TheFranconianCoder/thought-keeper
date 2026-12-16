package payloads

import (
	"time"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/partialentities"
)

// AskAutomation is the provenance of a scheduled answer: the rule, its current name (or the slug
// when the rule is gone) and the absolute window the run covered.
type AskAutomation struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

// AskSummary is one saved Ask in the list (the answer is read when it is opened).
type AskSummary struct {
	ID         string         `json:"id"`
	Title      string         `json:"title,omitempty"`
	Question   string         `json:"question"`
	Tags       []string       `json:"tags,omitempty"`
	Source     string         `json:"source,omitempty"`
	Automation *AskAutomation `json:"automation,omitempty"`
	CreatedAt  string         `json:"created_at"`
	UpdatedAt  string         `json:"updated_at"`
}

// Ask is one saved question and its answer.
type Ask struct {
	ID         string         `json:"id"`
	Title      string         `json:"title,omitempty"`
	Question   string         `json:"question"`
	Answer     string         `json:"answer"`
	Tags       []string       `json:"tags,omitempty"`
	Source     string         `json:"source,omitempty"`
	Automation *AskAutomation `json:"automation,omitempty"`
	CreatedAt  string         `json:"created_at"`
	UpdatedAt  string         `json:"updated_at"`
}

// AskList is the response of GET /api/v1/asks.
type AskList struct {
	Asks  []AskSummary `json:"asks"`
	Count int          `json:"count"`
}

// AskUnseen is the response of GET /api/v1/asks/unseen: the batch the Ask list has not been opened
// on. `count` is the whole batch; `asks` is the newest page of it; `oldest_at` is the oldest
// creation that makes the count concrete.
type AskUnseen struct {
	Count    int          `json:"count"`
	Asks     []AskSummary `json:"asks"`
	OldestAt string       `json:"oldest_at,omitempty"`
}

// AskAutomationFrom maps the provenance. A nil stays nil: a person-asked answer carries none.
func AskAutomationFrom(in *partialentities.PartialAskAutomation) *AskAutomation {
	if in == nil {
		return nil
	}
	return &AskAutomation{
		Slug: in.Slug, Name: in.Name,
		From: askInstant(in.From), To: askInstant(in.To),
	}
}

// AskSummaryFromUseCase maps one saved query's row.
func AskSummaryFromUseCase(a partialentities.PartialAsk) AskSummary {
	return AskSummary{
		ID: a.ID.String(), Title: a.Title, Question: a.Question, Tags: a.Tags, Source: a.Source,
		Automation: AskAutomationFrom(a.Automation),
		CreatedAt:  askInstant(a.CreatedAt), UpdatedAt: askInstant(a.UpdatedAt),
	}
}

// AskFromUseCase maps one saved query and its answer.
func AskFromUseCase(a partialentities.PartialAsk) Ask {
	return Ask{
		ID: a.ID.String(), Title: a.Title, Question: a.Question, Answer: a.Answer, Tags: a.Tags,
		Source: a.Source, Automation: AskAutomationFrom(a.Automation),
		CreatedAt: askInstant(a.CreatedAt), UpdatedAt: askInstant(a.UpdatedAt),
	}
}

// AskUnseenFromUseCase maps the unseen batch.
func AskUnseenFromUseCase(in usecases.AskUnseen) AskUnseen {
	out := AskUnseen{
		Count:    in.Count,
		Asks:     make([]AskSummary, 0, len(in.Asks)),
		OldestAt: askInstant(in.OldestAt),
	}
	for _, a := range in.Asks {
		out.Asks = append(out.Asks, AskSummary{
			ID: a.ID.String(), Title: a.Title, Question: a.Question,
			Automation: AskAutomationFrom(a.Automation),
			// The unseen row carries no edit instant; its creation is its last write, so the wire
			// contract's required updated_at is never empty.
			CreatedAt: askInstant(a.CreatedAt),
			UpdatedAt: askInstant(a.CreatedAt),
		})
	}
	return out
}

// askInstant formats an instant as the asks' RFC3339 seconds, or empty for the zero time.
func askInstant(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
