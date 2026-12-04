package app

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/interfaces"
	"github.com/TheFranconianCoder/thought-keeper/internal/registry"
	"github.com/TheFranconianCoder/thought-keeper/internal/stream"
)

// recordingLog is the source log as a test sees it.
type recordingLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *recordingLog) Append(_ context.Context, _ string, e interfaces.SourceLogEvent) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, e.Message)
}

func (l *recordingLog) Remove(context.Context, string) error { return nil }

func (l *recordingLog) Read(context.Context, string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n"), nil
}

func (l *recordingLog) has(reason string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, line := range l.lines {
		if strings.Contains(line, reason) {
			return true
		}
	}
	return false
}

// refreshApp is the smallest App applyRefreshResult needs: a maintenance ledger, a logger (so the
// exclusive write can run) and the wiring it reads.
func refreshApp(t *testing.T, deps *registry.Deps) (*App, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	a := &App{
		log:   slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})),
		maint: map[ulid.ULID]maintJob{},
		quit:  make(chan struct{}),
	}
	a.depsPtr.Store(deps)
	return a, &buf
}

// TestApplyRefreshResultAppliesACorrectionQuietly: a retitle schedules the exclusive retitle batch,
// rebuilds no outline, requests no cluster pass and publishes the corrected row.
func TestApplyRefreshResultAppliesACorrectionQuietly(t *testing.T) {
	log := &recordingLog{}
	hub := stream.NewHub()
	a, appLog := refreshApp(t, &registry.Deps{SourceLog: log})
	a.hub = hub
	sub := hub.Subscribe()
	defer sub.Close()

	hash := "abc"
	corrections := []usecases.TitleCorrection{{Hash: hash, Title: "New title"}}
	a.applyRefreshResult(usecases.RefreshResult{Retitled: 1, TitleCorrections: corrections}, "")

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	published := false
	for !published {
		msg, ok := sub.Next(ctx)
		if !ok {
			t.Fatalf("no source event was published for the corrected row")
		}
		var ev stream.Event
		if err := json.Unmarshal(msg, &ev); err != nil {
			t.Fatalf("decode event: %v", err)
		}
		if ev.Type != "source" {
			continue
		}
		data, _ := ev.Data.(map[string]any)
		if data["hash"] == hash {
			published = true
		}
	}
	if log.has("outline") {
		t.Errorf("a correction scheduled an outline rebuild")
	}
	if strings.Contains(appLog.String(), "cluster pass") {
		t.Errorf("a correction requested a cluster pass:\n%s", appLog.String())
	}
}

// TestApplyRefreshResultStillRebuildsAndClusters: a material change still schedules the outline rebuild
// and asks for the cluster pass.
func TestApplyRefreshResultStillRebuildsAndClusters(t *testing.T) {
	log := &recordingLog{}
	// A source whose capture is still pending: the cluster barrier refuses, so requestCluster returns
	// before it would need the backlog. That makes "was it reached" observable in the debug log.
	steps := barrierSteps{
		"pending": {
			Identity: entities.SourceIdentity{Kind: entities.SourceKindMD},
			Steps: entities.NewStepSet().With(entities.StepCapture,
				entities.StepStatus{State: entities.StepPending}),
		},
	}
	a, appLog := refreshApp(t, &registry.Deps{SourceLog: log, Steps: steps})
	a.applyRefreshResult(usecases.RefreshResult{
		Material: 1,
		Resets: []usecases.SnapshotReplacement{
			{Hash: "changing", Reason: "the page changed — the outline is rebuilt"},
		},
	}, "")

	deadline := time.Now().Add(3 * time.Second)
	for !log.has("the page changed — the outline is rebuilt") {
		if time.Now().After(deadline) {
			t.Fatalf("a material change did not schedule the outline rebuild")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(appLog.String(), "cluster pass waits") {
		t.Errorf("a material change did not reach requestCluster:\n%s", appLog.String())
	}
}
