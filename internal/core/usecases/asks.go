package usecases

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/interfaces"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/partialentities"
)

// Asks is the use case of the saved Ask conversations: a record of what was asked, read and deleted,
// never edited.
type Asks struct {
	Store interfaces.AskStore
	Atoms interfaces.AtomRepository
	// Automations resolves a scheduled answer's rule name at read time. Nil leaves the slug.
	Automations interfaces.AutomationStore
	Sources     SourceTagReader
	// Gateway and Model derive a title for an older answer that has none. Nil leaves the question
	// as the displayed title.
	Gateway interfaces.AgentGateway
	Model   string
	Log     *slog.Logger
}

// AskLister lists the persisted conversations, newest first. A handler holds this value; nil means the
// feature is not wired.
type AskLister func(ctx context.Context, limit, offset int) ([]partialentities.PartialAsk, error)

// List returns the bounded list (the Ask view never loads the whole history at once).
func (uc Asks) List(ctx context.Context, limit, offset int) ([]partialentities.PartialAsk, error) {
	asks, err := uc.Store.List(ctx, limit, offset)
	if err != nil {
		return nil, err
	}
	out := make([]partialentities.PartialAsk, 0, len(asks))
	for _, a := range asks {
		out = append(out, uc.toPartial(ctx, a))
	}
	return out, nil
}

// AskGetter returns one saved Ask.
type AskGetter func(ctx context.Context, id ulid.ULID) (partialentities.PartialAsk, error)

// Get returns one ask with its answer.
func (uc Asks) Get(ctx context.Context, id ulid.ULID) (partialentities.PartialAsk, error) {
	a, err := uc.Store.Get(ctx, id)
	if err != nil {
		return partialentities.PartialAsk{}, err
	}
	return uc.toPartial(ctx, a), nil
}

// AskTitleEnsurer derives and stores the title of an Ask that has none yet. It is idempotent: an
// Ask that already has a title is returned unchanged.
type AskTitleEnsurer func(ctx context.Context, id ulid.ULID) (partialentities.PartialAsk, error)

// EnsureTitle backfills a missing title from the stored answer. The answer stays readable while
// the title is generated; a failed call returns the Ask without a title and may be retried on the
// next open.
func (uc Asks) EnsureTitle(ctx context.Context, id ulid.ULID) (partialentities.PartialAsk, error) {
	a, err := uc.Store.Get(ctx, id)
	if err != nil {
		return partialentities.PartialAsk{}, err
	}
	if strings.TrimSpace(a.Title) != "" || strings.TrimSpace(a.Answer) == "" {
		return uc.toPartial(ctx, a), nil
	}
	usage := deriveAskTitle(ctx, uc.Gateway, uc.Model, a.Question, a.Answer, uc.Log)
	if usage.Title == "" {
		return uc.toPartial(ctx, a), nil
	}
	updated, err := uc.Store.SetTitle(ctx, id, usage.Title)
	if err != nil {
		return partialentities.PartialAsk{}, err
	}
	return uc.toPartial(ctx, updated), nil
}

// AskDeleter deletes one saved Ask.
type AskDeleter func(ctx context.Context, id ulid.ULID) error

// Delete removes one saved conversation (to the vault trash).
func (uc Asks) Delete(ctx context.Context, id ulid.ULID) error {
	return uc.Store.Delete(ctx, id)
}

// AskUnseen is the Start card's batch: how many finished answers the Ask list has not been opened
// on, the newest page of them and the oldest creation that makes the count concrete.
type AskUnseen struct {
	Count    int
	Asks     []partialentities.PartialUnseenAsk
	OldestAt time.Time
}

// AskUnseenLister answers the unseen batch. A handler holds this value; nil means the feature is
// not wired.
type AskUnseenLister func(ctx context.Context, since time.Time, limit int) (AskUnseen, error)

// Unseen returns the answers created strictly after since.
func (uc Asks) Unseen(ctx context.Context, since time.Time, limit int) (AskUnseen, error) {
	batch, err := uc.Store.CreatedSince(ctx, since, limit)
	if err != nil {
		return AskUnseen{}, err
	}
	out := AskUnseen{
		Count:    batch.Count,
		Asks:     make([]partialentities.PartialUnseenAsk, 0, len(batch.Asks)),
		OldestAt: batch.Oldest,
	}
	for _, a := range batch.Asks {
		item := partialentities.PartialUnseenAsk{
			ID: a.ID, Title: a.Title, Question: a.Question, CreatedAt: a.CreatedAt,
		}
		if a.Automation != nil {
			item.Automation = uc.automation(ctx, *a.Automation)
		}
		out.Asks = append(out.Asks, item)
	}
	return out, nil
}

// toPartial maps one record to its DTO, resolving the automation name and deriving tags if needed.
func (uc Asks) toPartial(ctx context.Context, a entities.Ask) partialentities.PartialAsk {
	tags := a.Tags
	if len(tags) == 0 {
		tags = AskTags(ctx, a.Question, a.Answer, uc.Atoms, uc.Sources)
	}
	out := partialentities.PartialAsk{
		ID: a.ID, Title: a.Title, Question: a.Question, Answer: a.Answer, Tags: tags,
		Source: a.Source, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
	if a.Automation != nil {
		out.Automation = uc.automation(ctx, *a.Automation)
	}
	return out
}

// automation resolves the rule's current name. A missing rule falls back to the slug: the answer
// outlives the rule that produced it.
func (uc Asks) automation(ctx context.Context, a entities.AskAutomation) *partialentities.PartialAskAutomation {
	name := a.Slug
	if uc.Automations != nil {
		if rule, err := uc.Automations.Get(ctx, a.Slug); err == nil && rule.Name != "" {
			name = rule.Name
		}
	}
	return &partialentities.PartialAskAutomation{Slug: a.Slug, Name: name, From: a.From, To: a.To}
}
