package usecases

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	coremarkdown "github.com/TheFranconianCoder/thought-keeper/internal/core/markdown"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/schedule"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/interfaces"
	"github.com/TheFranconianCoder/thought-keeper/internal/types"
)

const (
	// maxAutomationName bounds a rule's name. It is a label in a list and a chip on the Start card,
	// not a sentence.
	maxAutomationName = 80
	// maxAutomationQuestion bounds the prose a rule asks. An Ask question is a paragraph at most.
	maxAutomationQuestion = 4000
)

// AutomationInput is what the editor sends: the definition and the enabled flag. The run block is
// never part of it; the scheduler owns that.
type AutomationInput struct {
	Name     string
	Question string
	Source   string
	Schedule entities.AutomationSchedule
	Zone     string
	Enabled  bool
}

// AutomationView is one rule as the manager shows it: its record, its computed next run and whether
// an attempt is in flight.
type AutomationView struct {
	Rule      entities.Automation
	NextRunAt time.Time
	Running   bool
}

// Automations is the use case of the standing questions: their definitions and the shared
// occurrence arithmetic the scheduler and the handler both use.
type Automations struct {
	Store   interfaces.AutomationStore
	Sources interfaces.IndexRepository
	Clock   interfaces.Clock
}

// List returns every rule, oldest first, each with its next computed run.
func (uc Automations) List(ctx context.Context) ([]AutomationView, error) {
	rules, err := uc.Store.List(ctx)
	if err != nil {
		return nil, err
	}
	now := uc.Clock.Now()
	out := make([]AutomationView, 0, len(rules))
	for _, rule := range rules {
		out = append(out, uc.view(rule, now))
	}
	return out, nil
}

// Get returns one rule.
func (uc Automations) Get(ctx context.Context, slug string) (AutomationView, error) {
	rule, err := uc.Store.Get(ctx, slug)
	if err != nil {
		return AutomationView{}, notFoundAutomation()
	}
	return uc.view(rule, uc.Clock.Now()), nil
}

// Save writes a rule's definition. A slug is derived from the name once and then never moves, so a
// rename does not orphan the answers whose provenance names it.
func (uc Automations) Save(ctx context.Context, slug string, in AutomationInput) (AutomationView, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return AutomationView{}, invalidAutomation("an automation needs a name")
	}
	if utf8.RuneCountInString(name) > maxAutomationName {
		return AutomationView{}, invalidAutomation(fmt.Sprintf("the name is longer than %d characters", maxAutomationName))
	}
	question := strings.TrimSpace(in.Question)
	if question == "" {
		return AutomationView{}, invalidAutomation("an automation needs a question")
	}
	if utf8.RuneCountInString(question) > maxAutomationQuestion {
		return AutomationView{}, invalidAutomation(fmt.Sprintf("the question is longer than %d characters", maxAutomationQuestion))
	}
	spec := schedule.Spec{
		Kind:    schedule.Kind(in.Schedule.Kind),
		Time:    in.Schedule.Time,
		Weekday: in.Schedule.Weekday,
		Day:     in.Schedule.Day,
	}
	if err := spec.Validate(); err != nil {
		return AutomationView{}, invalidAutomation(err.Error())
	}
	zone := strings.TrimSpace(in.Zone)
	if zone == "" {
		return AutomationView{}, invalidAutomation("an automation needs an IANA zone")
	}
	if _, err := time.LoadLocation(zone); err != nil {
		return AutomationView{}, invalidAutomation("unknown time zone " + zone)
	}
	source := strings.TrimSpace(in.Source)
	if source != "" {
		if !entities.IsSHA256Hex(source) {
			return AutomationView{}, invalidAutomation("the source must be a 64-character hex SHA-256")
		}
		if uc.Sources != nil {
			if _, err := uc.Sources.GetSourceByHash(ctx, source); err != nil {
				return AutomationView{}, invalidAutomation("the source does not exist")
			}
		}
	}

	now := uc.Clock.Now()
	rule := entities.Automation{
		Name: name, Question: question, Source: source,
		Schedule: entities.AutomationSchedule{
			Kind: string(spec.Kind), Time: spec.Time, Weekday: spec.Weekday, Day: spec.Day,
		},
		Zone: zone, Enabled: in.Enabled, Created: now, Updated: now,
	}
	creating := strings.TrimSpace(slug) == ""
	if creating {
		rule.Slug = coremarkdown.Slug(name)
		if rule.Slug == "" || rule.Slug == "untitled" {
			return AutomationView{}, invalidAutomation("the name has no usable letters")
		}
		if _, err := uc.Store.Get(ctx, rule.Slug); err == nil {
			return AutomationView{}, types.New("conflict", "an automation with this name already exists", types.ErrConflict)
		}
	} else {
		existing, err := uc.Store.Get(ctx, slug)
		if err != nil {
			return AutomationView{}, notFoundAutomation()
		}
		rule.Slug = existing.Slug
		rule.Created = existing.Created
	}
	if err := uc.Store.Save(ctx, rule); err != nil {
		return AutomationView{}, err
	}
	// Save preserves the run block; read the stored record back so the answer carries it.
	stored, err := uc.Store.Get(ctx, rule.Slug)
	if err != nil {
		return AutomationView{}, err
	}
	return uc.view(stored, now), nil
}

// Delete removes a rule and keeps every answer it produced.
func (uc Automations) Delete(ctx context.Context, slug string) error {
	if strings.TrimSpace(slug) == "" {
		return invalidAutomation("an automation slug is required")
	}
	if _, err := uc.Store.Get(ctx, slug); err != nil {
		return notFoundAutomation()
	}
	return uc.Store.Delete(ctx, slug)
}

// RecordRun writes the scheduler's run block for one rule.
func (uc Automations) RecordRun(ctx context.Context, slug string, state interfaces.AutomationRunState) error {
	return uc.Store.RecordRun(ctx, slug, state)
}

// Window is the absolute window a run of this rule covers, ending at now.
func (uc Automations) Window(rule entities.Automation, now time.Time) (from, to time.Time, err error) {
	spec, loc, err := uc.location(rule)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	from, to = schedule.Window(spec, loc, now, rule.Created, rule.LastOKAt)
	return from, to, nil
}

// Owed reports the occurrence the scheduler owes, if any.
func (uc Automations) Owed(rule entities.Automation, now time.Time) (due time.Time, ok bool, err error) {
	spec, loc, err := uc.location(rule)
	if err != nil {
		return time.Time{}, false, err
	}
	due, ok = schedule.Owed(spec, loc, now, rule.Created, rule.LastRunAt)
	return due, ok, nil
}

// NextRun computes the next occurrence after now.
func (uc Automations) NextRun(rule entities.Automation, now time.Time) (time.Time, error) {
	spec, loc, err := uc.location(rule)
	if err != nil {
		return time.Time{}, err
	}
	return schedule.Next(spec, loc, now), nil
}

// view builds the manager's answer for one stored rule.
func (uc Automations) view(rule entities.Automation, now time.Time) AutomationView {
	view := AutomationView{
		Rule:    rule,
		Running: rule.LastStatus == entities.AutomationRunning,
	}
	if next, err := uc.NextRun(rule, now); err == nil {
		view.NextRunAt = next
	}
	return view
}

// location maps the entity's schedule onto the pure spec and its zone.
func (uc Automations) location(rule entities.Automation) (schedule.Spec, *time.Location, error) {
	spec := schedule.Spec{
		Kind:    schedule.Kind(rule.Schedule.Kind),
		Time:    rule.Schedule.Time,
		Weekday: rule.Schedule.Weekday,
		Day:     rule.Schedule.Day,
	}
	if err := spec.Validate(); err != nil {
		return schedule.Spec{}, nil, err
	}
	loc, err := time.LoadLocation(rule.Zone)
	if err != nil {
		return schedule.Spec{}, nil, fmt.Errorf("automation %s: unknown zone %q: %w", rule.Slug, rule.Zone, err)
	}
	return spec, loc, nil
}

func invalidAutomation(message string) error {
	return types.New("invalid_automation", message, nil)
}

func notFoundAutomation() error {
	return types.New("not_found", "the automation does not exist", types.ErrNotFound)
}
