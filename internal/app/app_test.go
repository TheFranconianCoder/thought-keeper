package app

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/stream"
)

func stalledApp() *App {
	return &App{
		log:           slog.New(slog.NewTextHandler(io.Discard, nil)),
		hub:           stream.NewHub(),
		stalled:       map[string]int{},
		progress:      map[string]runProgress{},
		distillActive: map[string]bool{},
		claimedAt:     map[string]time.Time{},
		queued:        map[string]bool{},
	}
}

// TestPumpLaterMarksTheTurnOwed: while a pass waits for the update turn, the paced URL worker must
// yield the next turn to it instead of spending every turn on a scheduled refresh.
func TestPumpLaterMarksTheTurnOwed(t *testing.T) {
	a := stalledApp()
	a.pumpWake = make(chan string, 1)

	a.pumpLater(time.Hour)
	if !a.pumpOwed.Load() {
		t.Fatal("a deferred pump did not mark the turn as owed")
	}
	a.pumpOwed.Store(false)
	a.pumpPipeline("test")
	if !a.pumpOwed.Load() {
		t.Fatal("a new pipeline request did not mark the turn as owed")
	}
}

// TestRestorePendingCapturesAfterRestart: a queued link's promise lives only in memory. If the
// process restarts, the record still says capture is pending while no fetch will ever run, and that
// one source holds the whole vault's capture barrier. The startup sweep re-enqueues it from the
// record, without depending on the detail string the previous process happened to write.
func TestRestorePendingCapturesAfterRestart(t *testing.T) {
	a := stalledApp()
	a.urlPending = map[string]bool{}
	a.autoURLQueue = make(chan urlJob, 4)
	rawURL := "https://example.com/blog/a"
	record := entities.SourceRecord{
		Identity: entities.SourceIdentity{Kind: entities.SourceKindURL, URL: rawURL, Origin: entities.RSSOrigin},
		Steps: entities.NewStepSet().With(entities.StepCapture, entities.StepStatus{
			State: entities.StepPending, Detail: "snapshot changed — outline rebuilt",
		}),
	}

	a.restorePendingCaptures(map[string]entities.SourceRecord{entities.URLHash(rawURL): record})

	select {
	case job := <-a.autoURLQueue:
		if job.URL != rawURL || job.Origin != entities.RSSOrigin {
			t.Fatalf("job = %+v, want the queued link with its owner", job)
		}
	default:
		t.Fatal("the queued link was not re-enqueued")
	}
	if !a.urlFetchPending(entities.URLHash(rawURL)) {
		t.Fatal("the re-enqueued link is not marked as being fetched")
	}
}

// TestReopenClearsTheStall: a repair that re-arms a source's distill step must give it a fresh try.
// Without this, reconcile reopens the step forever while the pump keeps skipping it.
func TestReopenClearsTheStall(t *testing.T) {
	a := stalledApp()
	a.pumpWake = make(chan string, 1)
	hash := "abc"
	a.stalled[hash] = maxStalledRuns
	a.progress[hash] = runProgress{}
	if !a.needsAttention(hash) {
		t.Fatal("precondition: the source is not stalled")
	}
	a.clearReopenedStalls([]string{hash})
	if a.needsAttention(hash) {
		t.Fatal("a reopened source is still skipped by the stall guard")
	}
	if _, ok := a.progress[hash]; ok {
		t.Fatal("a reopened source kept its old progress")
	}
	select {
	case reason := <-a.pumpWake:
		if reason == "" {
			t.Fatal("the pump was woken without a reason")
		}
	default:
		t.Fatal("reopening a step did not wake the pump — the source would stay pending")
	}
}

// TestStallGuardStopsASelfRestartingSource is the guard for the observed loop: a completed run
// re-queued itself because the settle put the same claims back into the backlog, and each run
// "made progress" while the source never got further. Two runs without progress end the automatic
// re-derivation — the log says so and the user decides.
func TestStallGuardStopsASelfRestartingSource(t *testing.T) {
	a := stalledApp()
	hash := "abc"

	// First run: claims written, the same work left over.
	a.noteRunProgress(hash, 5, 3)
	if a.needsAttention(hash) {
		t.Fatal("a source that just made progress is already stalled")
	}
	// Second and third run: same numbers, no movement.
	a.noteRunProgress(hash, 0, 3)
	a.noteRunProgress(hash, 0, 3)
	if !a.needsAttention(hash) {
		t.Fatalf("the source kept restarting itself (stalled=%d)", a.stalled[hash])
	}
	// A user action clears it.
	a.clearStalled(hash)
	if a.needsAttention(hash) {
		t.Error("a reset or a pressed run must clear the stall")
	}
	// And a real improvement clears it by itself.
	a.noteRunProgress(hash, 0, 3)
	a.noteRunProgress(hash, 0, 3)
	a.noteRunProgress(hash, 0, 0) // the work is gone
	if a.needsAttention(hash) {
		t.Error("less work left is progress, not a stall")
	}
}

// TestQueuedIsNotLost: a run that waits in a queue is QUEUED, not running — and a claim with no
// queue and no worker behind it is stale and gets released. Without that distinction "running"
// in the UI was indistinguishable from a hang.
func TestQueuedIsNotLost(t *testing.T) {
	a := stalledApp()
	hash := "abc"
	if !a.claimDistill(hash) {
		t.Fatal("claim failed")
	}
	a.markQueued(hash, 3)
	if a.releaseStaleClaims(time.Now().Add(time.Hour), time.Minute) != 0 {
		t.Error("a queued run was treated as stale")
	}
	if a.RunningStep(hash) == "" {
		t.Error("a queued run must keep the claim")
	}
	// It reached a worker: no longer queued, and it is executing.
	a.markRunning(hash)
	if n := a.releaseStaleClaims(time.Now(), time.Minute); n != 0 {
		t.Errorf("a fresh run was released (%d)", n)
	}
	// The worker died without releasing: the claim is older than a whole run budget.
	if n := a.releaseStaleClaims(time.Now().Add(2*time.Hour), time.Minute); n != 1 {
		t.Fatalf("released %d stale claims, want 1", n)
	}
	if a.RunningStep(hash) != "" {
		t.Error("the stale claim was not released — the UI would say a step is running forever")
	}
}
