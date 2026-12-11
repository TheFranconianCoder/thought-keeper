package automations

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/interfaces"
)

func writeRaw(root, slug, body string) error {
	return os.WriteFile(filepath.Join(root, slug+Ext), []byte(body), 0o644)
}

func testRule(slug string) entities.Automation {
	return entities.Automation{
		Slug: slug, Name: "Morning digest", Question: "What is new?", Zone: "Europe/Berlin",
		Schedule: entities.AutomationSchedule{Kind: "daily", Time: "18:00"},
		Enabled:  true, Created: time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC),
		Updated: time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC),
	}
}

// TestSavePreservesTheRunBlock: the editor owns the definition, the scheduler owns the run state.
// A definition save must not lose a run the scheduler just recorded.
func TestSavePreservesTheRunBlock(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	rule := testRule("morning-digest")
	if err := s.Save(ctx, rule); err != nil {
		t.Fatalf("save: %v", err)
	}
	state := interfaces.AutomationRunState{
		LastDueAt:  time.Date(2026, 12, 11, 18, 0, 0, 0, time.UTC),
		LastRunAt:  time.Date(2026, 12, 11, 18, 0, 5, 0, time.UTC),
		LastRunID:  "01JG0000000000000000000000",
		LastStatus: entities.AutomationSucceeded,
		LastOKAt:   time.Date(2026, 12, 11, 18, 1, 0, 0, time.UTC),
	}
	if err := s.RecordRun(ctx, rule.Slug, state); err != nil {
		t.Fatalf("record run: %v", err)
	}

	// An editor save with a new question and a new name keeps the run block.
	edited := rule
	edited.Question = "What changed?"
	edited.Name = "Evening digest"
	edited.Updated = time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	if err := s.Save(ctx, edited); err != nil {
		t.Fatalf("save definition: %v", err)
	}
	got, err := s.Get(ctx, rule.Slug)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Question != "What changed?" || got.Name != "Evening digest" {
		t.Fatalf("definition = %+v, want the edit", got)
	}
	if !got.LastRunAt.Equal(state.LastRunAt) || got.LastStatus != entities.AutomationSucceeded ||
		got.LastRunID != state.LastRunID || !got.LastOKAt.Equal(state.LastOKAt) || !got.LastDueAt.Equal(state.LastDueAt) {
		t.Fatalf("run block = %+v, want %+v", got, state)
	}
}

// TestRecordRunPreservesTheDefinition: a run-state write must not lose an editor's edit.
func TestRecordRunPreservesTheDefinition(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	rule := testRule("morning-digest")
	if err := s.Save(ctx, rule); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := s.RecordRun(ctx, rule.Slug, interfaces.AutomationRunState{LastStatus: entities.AutomationRunning}); err != nil {
		t.Fatalf("record: %v", err)
	}
	got, err := s.Get(ctx, rule.Slug)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Question != rule.Question || got.Schedule != rule.Schedule || got.Zone != rule.Zone || !got.Enabled {
		t.Fatalf("definition = %+v, want the saved definition", got)
	}
	if got.LastStatus != entities.AutomationRunning {
		t.Fatalf("status = %q, want running", got.LastStatus)
	}
}

// TestSaveAndRecordRunAreSerialized: the editor and the scheduler write one file from their own
// goroutines. They meet under the slug's lock, so neither write can lose the other's half.
func TestSaveAndRecordRunAreSerialized(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	rule := testRule("morning-digest")
	if err := s.Save(ctx, rule); err != nil {
		t.Fatalf("save: %v", err)
	}

	edited := rule
	edited.Question = "What changed?"
	edited.Updated = time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	state := interfaces.AutomationRunState{
		LastDueAt:  time.Date(2026, 12, 11, 18, 0, 0, 0, time.UTC),
		LastRunAt:  time.Date(2026, 12, 11, 18, 0, 5, 0, time.UTC),
		LastRunID:  "01JG0000000000000000000000",
		LastStatus: entities.AutomationSucceeded,
		LastOKAt:   time.Date(2026, 12, 11, 18, 1, 0, 0, time.UTC),
	}

	var wg sync.WaitGroup
	start := make(chan struct{})
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		if err := s.Save(ctx, edited); err != nil {
			t.Errorf("save definition: %v", err)
		}
	}()
	go func() {
		defer wg.Done()
		<-start
		if err := s.RecordRun(ctx, rule.Slug, state); err != nil {
			t.Errorf("record run: %v", err)
		}
	}()
	close(start)
	wg.Wait()

	got, err := s.Get(ctx, rule.Slug)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Question != "What changed?" {
		t.Fatalf("definition = %+v, want the edit preserved", got)
	}
	if got.LastStatus != entities.AutomationSucceeded || got.LastRunID != state.LastRunID ||
		!got.LastRunAt.Equal(state.LastRunAt) || !got.LastOKAt.Equal(state.LastOKAt) ||
		!got.LastDueAt.Equal(state.LastDueAt) {
		t.Fatalf("run block = %+v, want %+v", got, state)
	}
}

// TestListSkipsAMalformedRule: one bad record must not hide the others.
func TestListSkipsAMalformedRule(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	if err := s.Save(ctx, testRule("good")); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := writeRaw(s.Root(), "bad", "not frontmatter"); err != nil {
		t.Fatalf("write raw: %v", err)
	}
	list, err := s.List(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 || list[0].Slug != "good" {
		t.Fatalf("list = %+v, want only the good rule", list)
	}
}

// TestGetMissingIsNotFound keeps a deleted rule's absence a typed answer.
func TestGetMissingIsNotFound(t *testing.T) {
	s := New(t.TempDir())
	if _, err := s.Get(context.Background(), "nope"); err == nil {
		t.Fatal("a missing rule was read")
	}
}
