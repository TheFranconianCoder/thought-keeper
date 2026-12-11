package app

import (
	"context"
	"time"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/interfaces"
	"github.com/TheFranconianCoder/thought-keeper/internal/types"
)

// The automation look. A rule is a standing question; the scheduler asks every rule whether an
// occurrence is owed and, on a full query queue, leaves the occurrence owed instead of dropping it.
// A scheduled question is an ordinary Ask: it takes no pipeline gate and no model window
// (ADR 0016).

// automationLookInterval is how often the scheduler looks. It is not the rule's precision: an
// occurrence is served once, whenever the next look finds it, so a minute of slop is invisible and a
// closed app catches up on its first look.
const automationLookInterval = 30 * time.Second

// automationJob is the provenance a scheduled query run carries from the queue to the saved answer.
type automationJob struct {
	Slug string
	Name string
	From time.Time
	To   time.Time
}

// automationWorker runs the look on its own ticker with the other workers.
func (a *App) automationWorker() {
	ticker := time.NewTicker(automationLookInterval)
	defer ticker.Stop()
	warned := map[string]bool{}
	for {
		select {
		case <-a.quit:
			return
		case <-ticker.C:
			a.automationLook(warned)
		}
	}
}

// automationLook starts one ordinary query run for every due rule. A rule whose schedule cannot be
// read is logged once; a queue that is full leaves the occurrence owed for the next look.
func (a *App) automationLook(warned map[string]bool) {
	uc := a.deps().Automations
	if uc.Store == nil || a.queryQueue == nil {
		return
	}
	ctx := context.Background()
	now := time.Now()
	views, err := uc.List(ctx)
	if err != nil {
		a.log.Warn("automation: the rules could not be listed", "err", err)
		return
	}
	for _, view := range views {
		rule := view.Rule
		if !rule.Enabled {
			continue
		}
		due, owed, owedErr := uc.Owed(rule, now)
		if owedErr != nil {
			if !warned[rule.Slug] {
				a.log.Warn("automation: the schedule cannot be read", "slug", rule.Slug, "err", owedErr)
				warned[rule.Slug] = true
			}
			continue
		}
		delete(warned, rule.Slug)
		if !owed {
			continue
		}
		key := rule.Slug + "@" + due.UTC().Format(time.RFC3339)
		if _, err := a.startAutomationRun(rule, due, now); err != nil {
			// The attempt did not settle the occurrence: the next look retries it. One line per rule
			// and due instant keeps a full queue from becoming a log flood.
			if !warned[key] {
				a.log.Warn("automation: the occurrence stays owed",
					"slug", rule.Slug, "due", due.UTC().Format(time.RFC3339), "err", err)
				warned[key] = true
			}
			continue
		}
		delete(warned, key)
	}
}

// startAutomationRun enqueues one ordinary query run and records the attempt before the next look
// can see it again. It returns the run id for the 202 of "run now". The enqueue and the record form
// one critical section under automationRunMu, so a worker that takes the job and finishes it at once
// cannot write its outcome before the attempt that names it (ADR 0016).
func (a *App) startAutomationRun(rule entities.Automation, due, now time.Time) (string, error) {
	if !a.deps().AgentAvailable {
		return "", agentNotConfigured()
	}
	ctx := context.Background()
	from, to, err := a.deps().Automations.Window(rule, now)
	if err != nil {
		return "", err
	}
	runID, err := a.deps().StartRun.StartQuery(ctx, a.conf().OpenAI.ModelReason, rule.Question, rule.Source)
	if err != nil {
		return "", err
	}
	job := runJob{
		runID: runID, op: entities.RunQuery, question: rule.Question, hash: rule.Source,
		automation: &automationJob{Slug: rule.Slug, Name: rule.Name, From: from, To: to},
	}
	a.automationRunMu.Lock()
	defer a.automationRunMu.Unlock()
	select {
	case a.queryQueue <- job:
	default:
		_ = a.deps().StartRun.Abandon(ctx, runID, "the query queue was full — the occurrence stays owed") //nolint:errcheck // the run row is an audit trail; the work already ended
		return "", types.New("conflict", "run queue is full", types.ErrConflict)
	}
	// The attempt settles the occurrence whatever its outcome: a failure is reported once and
	// retried at the next occurrence, not on every look.
	state := runStateOf(rule)
	state.LastDueAt = due
	state.LastRunAt = now
	state.LastRunID = runID.String()
	state.LastStatus = entities.AutomationRunning
	state.LastError = ""
	if recErr := a.deps().Automations.RecordRun(ctx, rule.Slug, state); recErr != nil {
		a.log.Warn("automation: the attempt could not be recorded", "slug", rule.Slug, "err", recErr)
	}
	a.publish("automation", map[string]any{"slug": rule.Slug})
	a.log.Info("automation scheduled", "slug", rule.Slug, "run", runID.String(),
		"from", from.UTC().Format(time.RFC3339), "to", to.UTC().Format(time.RFC3339))
	return runID.String(), nil
}

// ScheduleAutomationRun is the handler's "run now": the occurrence is served immediately, whatever
// the schedule says, and the attempt is recorded like a scheduled one.
func (a *App) ScheduleAutomationRun(ctx context.Context, slug string) (string, error) {
	if !a.deps().AgentAvailable {
		return "", agentNotConfigured()
	}
	view, err := a.deps().Automations.Get(ctx, slug)
	if err != nil {
		return "", err
	}
	now := time.Now()
	due, _, err := a.deps().Automations.Owed(view.Rule, now)
	if err != nil {
		return "", err
	}
	if due.IsZero() {
		due = now
	}
	return a.startAutomationRun(view.Rule, due, now)
}

// finishAutomation records the outcome of one scheduled run. Success moves the window's baseline to
// the run's own end (its `to`, the instant the window reached), so the next window starts exactly
// where this one ended and no source can fall between two answers; a failure leaves the baseline at
// the last success, so the next run covers the failed gap (ADR 0017). The read and the write are
// ordered against the attempt write by automationRunMu, so a fast run never lets its own "running"
// record overwrite the outcome (ADR 0016).
func (a *App) finishAutomation(slug, status, failure string, windowEnd time.Time) {
	if slug == "" {
		return
	}
	ctx := context.Background()
	a.automationRunMu.Lock()
	view, err := a.deps().Automations.Get(ctx, slug)
	if err != nil {
		a.automationRunMu.Unlock()
		return // the rule was deleted while its answer was in flight; the answer outlives it
	}
	state := runStateOf(view.Rule)
	switch status {
	case "succeeded":
		state.LastStatus = entities.AutomationSucceeded
		state.LastError = ""
		if !windowEnd.IsZero() {
			state.LastOKAt = windowEnd
		} else {
			state.LastOKAt = time.Now()
		}
	case "aborted":
		state.LastStatus = entities.AutomationAborted
		state.LastError = failure
	default:
		state.LastStatus = entities.AutomationFailed
		state.LastError = failure
	}
	recErr := a.deps().Automations.RecordRun(ctx, slug, state)
	a.automationRunMu.Unlock()
	if recErr != nil {
		a.log.Warn("automation: the outcome could not be recorded", "slug", slug, "err", recErr)
		return
	}
	a.publish("automation", map[string]any{"slug": slug})
}

// abortRunningAutomations rewrites a rule a crash left `running`: no run is behind it any more, and
// the next occurrence covers the lost gap.
func (a *App) abortRunningAutomations(ctx context.Context) {
	uc := a.deps().Automations
	if uc.Store == nil {
		return
	}
	rules, err := uc.Store.List(ctx)
	if err != nil {
		a.log.Warn("startup: automations not read", "err", err)
		return
	}
	for _, rule := range rules {
		if rule.LastStatus != entities.AutomationRunning {
			continue
		}
		state := runStateOf(rule)
		state.LastStatus = entities.AutomationAborted
		state.LastError = "the app stopped while the run was in flight"
		if recErr := uc.RecordRun(ctx, rule.Slug, state); recErr != nil {
			a.log.Warn("startup: running automation not closed", "slug", rule.Slug, "err", recErr)
			continue
		}
		a.log.Info("startup: closed an automation a previous process left running", "slug", rule.Slug)
	}
}

// runStateOf copies a rule's run block.
func runStateOf(rule entities.Automation) interfaces.AutomationRunState {
	return interfaces.AutomationRunState{
		LastDueAt: rule.LastDueAt, LastRunAt: rule.LastRunAt, LastRunID: rule.LastRunID,
		LastStatus: rule.LastStatus, LastError: rule.LastError, LastOKAt: rule.LastOKAt,
	}
}
