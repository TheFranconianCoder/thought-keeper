package app

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/interfaces"
	"github.com/TheFranconianCoder/thought-keeper/internal/registry"
	"github.com/TheFranconianCoder/thought-keeper/internal/types"
)

// fixedClock is a clock that stands still: the scheduler's arithmetic is tested by its own suite, and
// this file only cares about the order of two writes.
type fixedClock struct{ at time.Time }

func (c fixedClock) Now() time.Time { return c.at }

// automationStore is an in-memory AutomationStore. The delay on the "running" write widens the
// window in which an unguarded outcome write could land first, so the test is deterministic about
// the ordering it checks instead of hoping for a schedule.
type automationStore struct {
	mu      sync.Mutex
	rule    entities.Automation
	runWait time.Duration
}

func (s *automationStore) List(context.Context) ([]entities.Automation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return []entities.Automation{s.rule}, nil
}

func (s *automationStore) Get(_ context.Context, slug string) (entities.Automation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slug != s.rule.Slug {
		return entities.Automation{}, types.New("not_found", "the automation does not exist", types.ErrNotFound)
	}
	return s.rule, nil
}

func (s *automationStore) Save(_ context.Context, rule entities.Automation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rule = rule
	return nil
}

func (s *automationStore) Delete(_ context.Context, slug string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slug != s.rule.Slug {
		return types.New("not_found", "the automation does not exist", types.ErrNotFound)
	}
	return nil
}

func (s *automationStore) RecordRun(_ context.Context, slug string, state interfaces.AutomationRunState) error {
	if state.LastStatus == entities.AutomationRunning && s.runWait > 0 {
		time.Sleep(s.runWait)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if slug != s.rule.Slug {
		return types.New("not_found", "the automation does not exist", types.ErrNotFound)
	}
	s.rule.LastDueAt = state.LastDueAt
	s.rule.LastRunAt = state.LastRunAt
	s.rule.LastRunID = state.LastRunID
	s.rule.LastStatus = state.LastStatus
	s.rule.LastError = state.LastError
	s.rule.LastOKAt = state.LastOKAt
	return nil
}

// runRepo is the run audit the attempt creates its row in.
type runRepo struct{ mu sync.Mutex }

func (r *runRepo) CreateRun(context.Context, entities.Run) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return nil
}

func (r *runRepo) FinishRun(context.Context, entities.Run) error   { return nil }
func (r *runRepo) AddStep(context.Context, entities.RunStep) error { return nil }
func (r *runRepo) GetRun(context.Context, ulid.ULID) (entities.Run, error) {
	return entities.Run{}, nil
}

func (r *runRepo) ListSteps(context.Context, ulid.ULID) ([]entities.RunStep, error) { return nil, nil }

func (r *runRepo) AbandonRunningRuns(context.Context, string, time.Time) (int64, error) {
	return 0, nil
}

// TestAutomationAttemptSettlesBeforeTheOutcome: a run that ends before its attempt write has landed
// must still leave its outcome on the rule. The enqueue and the attempt form one critical section,
// and the outcome write waits for it, so `last_status` names what happened (ADR 0016) instead of
// being overwritten by the "running" record of the attempt that started it.
func TestAutomationAttemptSettlesBeforeTheOutcome(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	rule := entities.Automation{
		Slug: "daily-briefing", Name: "Daily briefing", Question: "What is new?",
		Schedule: entities.AutomationSchedule{Kind: "daily", Time: "09:00"},
		Zone:     "UTC", Enabled: true,
		Created: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
	}
	store := &automationStore{rule: rule, runWait: 5 * time.Millisecond}
	clock := fixedClock{at: now}
	a := &App{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	// One buffered slot: the enqueue must not depend on the worker already being parked on the
	// receive. The outcome still races the attempt write, which is what this test exercises.
	a.queryQueue = make(chan runJob, 1)
	a.depsPtr.Store(&registry.Deps{
		StartRun:       usecases.Runs{Store: &runRepo{}, Clock: clock},
		Automations:    usecases.Automations{Store: store, Clock: clock},
		AgentAvailable: true,
	})

	done := make(chan struct{})
	go func() {
		job := <-a.queryQueue
		// The worker's deferred outcome write, taken the instant the job leaves the queue.
		a.finishAutomation(job.automation.Slug, "failed", "the gateway refused", job.automation.To)
		close(done)
	}()

	due := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	runID, err := a.startAutomationRun(rule, due, now)
	if err != nil {
		t.Fatalf("startAutomationRun: %v", err)
	}
	<-done

	stored, err := store.Get(context.Background(), rule.Slug)
	if err != nil {
		t.Fatalf("get the rule: %v", err)
	}
	if stored.LastStatus != entities.AutomationFailed {
		t.Fatalf("last_status = %q, want failed: the attempt overwrote its own outcome", stored.LastStatus)
	}
	if stored.LastError != "the gateway refused" {
		t.Fatalf("last_error = %q, want the run's failure", stored.LastError)
	}
	if stored.LastRunID != runID {
		t.Fatalf("last_run_id = %q, want %q", stored.LastRunID, runID)
	}
	if !stored.LastDueAt.Equal(due) {
		t.Fatalf("last_due_at = %s, want %s", stored.LastDueAt, due)
	}
	if !stored.LastOKAt.IsZero() {
		t.Fatalf("a failed run moved the window baseline to %s", stored.LastOKAt)
	}
}
