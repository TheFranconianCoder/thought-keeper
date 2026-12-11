package usecases_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/interfaces"
)

type fakeAutomationStore struct {
	rules map[string]entities.Automation
}

func newFakeAutomationStore() *fakeAutomationStore {
	return &fakeAutomationStore{rules: map[string]entities.Automation{}}
}

func (f *fakeAutomationStore) List(context.Context) ([]entities.Automation, error) {
	out := make([]entities.Automation, 0, len(f.rules))
	for _, rule := range f.rules {
		out = append(out, rule)
	}
	return out, nil
}

func (f *fakeAutomationStore) Get(_ context.Context, slug string) (entities.Automation, error) {
	rule, ok := f.rules[slug]
	if !ok {
		return entities.Automation{}, errors.New("not found")
	}
	return rule, nil
}

func (f *fakeAutomationStore) Save(_ context.Context, rule entities.Automation) error {
	if existing, ok := f.rules[rule.Slug]; ok {
		rule.LastDueAt = existing.LastDueAt
		rule.LastRunAt = existing.LastRunAt
		rule.LastRunID = existing.LastRunID
		rule.LastStatus = existing.LastStatus
		rule.LastError = existing.LastError
		rule.LastOKAt = existing.LastOKAt
		if rule.Created.IsZero() {
			rule.Created = existing.Created
		}
	}
	f.rules[rule.Slug] = rule
	return nil
}

func (f *fakeAutomationStore) Delete(_ context.Context, slug string) error {
	delete(f.rules, slug)
	return nil
}

func (f *fakeAutomationStore) RecordRun(_ context.Context, slug string, state interfaces.AutomationRunState) error {
	rule, ok := f.rules[slug]
	if !ok {
		return errors.New("not found")
	}
	rule.LastDueAt = state.LastDueAt
	rule.LastRunAt = state.LastRunAt
	rule.LastRunID = state.LastRunID
	rule.LastStatus = state.LastStatus
	rule.LastError = state.LastError
	rule.LastOKAt = state.LastOKAt
	f.rules[slug] = rule
	return nil
}

type automationClock struct{ now time.Time }

func (c automationClock) Now() time.Time { return c.now }

func validAutomationInput() usecases.AutomationInput {
	return usecases.AutomationInput{
		Name: "Morning digest", Question: "What is new?",
		Zone: "Europe/Berlin",
		Schedule: entities.AutomationSchedule{
			Kind: "daily", Time: "18:00",
		},
		Enabled: true,
	}
}

func newAutomations() (usecases.Automations, *fakeAutomationStore) {
	store := newFakeAutomationStore()
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	return usecases.Automations{Store: store, Clock: automationClock{now: now}}, store
}

// TestAutomationSaveValidates: a rejected definition names what is wrong instead of writing a rule
// that can never fire.
func TestAutomationSaveValidates(t *testing.T) {
	uc, store := newAutomations()
	cases := map[string]func(*usecases.AutomationInput){
		"empty question":  func(in *usecases.AutomationInput) { in.Question = "  " },
		"over-long name":  func(in *usecases.AutomationInput) { in.Name = string(make([]rune, 81)) },
		"impossible time": func(in *usecases.AutomationInput) { in.Schedule.Time = "25:00" },
		"unknown zone":    func(in *usecases.AutomationInput) { in.Zone = "Mars/Olympus" },
		"non-hex source":  func(in *usecases.AutomationInput) { in.Source = "not-a-hash" },
	}
	for name, mutate := range cases {
		in := validAutomationInput()
		mutate(&in)
		if _, err := uc.Save(context.Background(), "", in); err == nil {
			t.Fatalf("%s: the definition was accepted", name)
		}
	}
	if len(store.rules) != 0 {
		t.Fatalf("a rejected definition wrote %d rules", len(store.rules))
	}
}

// TestAutomationSlugIsStable: the slug comes from the first name and a rename keeps it, so the
// answers that name it are not orphaned. A second rule on the same slug is refused.
func TestAutomationSlugIsStable(t *testing.T) {
	uc, _ := newAutomations()
	ctx := context.Background()
	created, err := uc.Save(ctx, "", validAutomationInput())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Rule.Slug != "morning-digest" {
		t.Fatalf("slug = %q, want morning-digest", created.Rule.Slug)
	}
	renamed := validAutomationInput()
	renamed.Name = "Evening digest"
	updated, err := uc.Save(ctx, created.Rule.Slug, renamed)
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if updated.Rule.Slug != created.Rule.Slug {
		t.Fatalf("slug moved on rename: %q → %q", created.Rule.Slug, updated.Rule.Slug)
	}
	if !updated.Rule.Created.Equal(created.Rule.Created) {
		t.Fatalf("creation instant moved: %v → %v", created.Rule.Created, updated.Rule.Created)
	}
	if _, err := uc.Save(ctx, "", validAutomationInput()); err == nil {
		t.Fatal("a second rule on the same slug was accepted")
	}
}

// TestAutomationWindowAndOwedShareTheDefinition: the scheduler and the handler ask the same use
// case for the window and the owed occurrence.
func TestAutomationWindowAndOwedShareTheDefinition(t *testing.T) {
	uc, store := newAutomations()
	ctx := context.Background()
	view, err := uc.Save(ctx, "", validAutomationInput())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	rule := view.Rule
	rule.Created = time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	store.rules[rule.Slug] = rule

	now := time.Date(2026, 12, 11, 20, 0, 0, 0, time.UTC)
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skipf("no zoneinfo for Europe/Berlin: %v", err)
	}
	from, to, err := uc.Window(rule, now)
	if err != nil {
		t.Fatalf("window: %v", err)
	}
	if !to.Equal(now) || from.After(to) || !from.Equal(now.Add(-24*time.Hour)) {
		t.Fatalf("window = %v..%v, want one day back to now", from, to)
	}
	due, owed, err := uc.Owed(rule, now)
	if err != nil {
		t.Fatalf("owed: %v", err)
	}
	if !owed || due.In(loc).Hour() != 18 {
		t.Fatalf("owed = %v, %v; want the 18:00 occurrence", due, owed)
	}
	// The next run is computed in the rule's zone.
	next, err := uc.NextRun(rule, now)
	if err != nil {
		t.Fatalf("next: %v", err)
	}
	if next.In(loc).Hour() != 18 {
		t.Fatalf("next = %v, want 18:00 local", next)
	}
}

// TestDeletingARuleKeepsItsAnswers: the answer names the slug, so the rule's deletion cannot remove
// it.
func TestDeletingARuleKeepsItsAnswers(t *testing.T) {
	uc, _ := newAutomations()
	ctx := context.Background()
	view, err := uc.Save(ctx, "", validAutomationInput())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	askStore := &fakeAskStore{saved: []entities.Ask{{
		Question:   "What is new?",
		Automation: &entities.AskAutomation{Slug: view.Rule.Slug},
	}}}
	asks := usecases.Asks{Store: askStore, Automations: uc.Store}
	if err := uc.Delete(ctx, view.Rule.Slug); err != nil {
		t.Fatalf("delete: %v", err)
	}
	list, err := asks.List(ctx, 10, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("answers = %d, want the kept answer", len(list))
	}
	if list[0].Automation == nil || list[0].Automation.Name != view.Rule.Slug {
		t.Fatalf("name = %+v, want the slug fallback", list[0].Automation)
	}
}

// TestARenameReachesTheSavedAnswer: the name is resolved at read time, so a saved answer shows the
// rule's CURRENT name without rewriting the answer.
func TestARenameReachesTheSavedAnswer(t *testing.T) {
	uc, _ := newAutomations()
	ctx := context.Background()
	view, err := uc.Save(ctx, "", validAutomationInput())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	askStore := &fakeAskStore{saved: []entities.Ask{{
		Question:   "What is new?",
		Automation: &entities.AskAutomation{Slug: view.Rule.Slug},
	}}}
	asks := usecases.Asks{Store: askStore, Automations: uc.Store}
	renamed := validAutomationInput()
	renamed.Name = "Evening digest"
	if _, err := uc.Save(ctx, view.Rule.Slug, renamed); err != nil {
		t.Fatalf("rename: %v", err)
	}
	list, err := asks.List(ctx, 10, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 || list[0].Automation == nil {
		t.Fatalf("answers = %+v, want the kept answer with its rule", list)
	}
	if list[0].Automation.Name != "Evening digest" {
		t.Fatalf("name = %q, want the current rule name", list[0].Automation.Name)
	}
}
