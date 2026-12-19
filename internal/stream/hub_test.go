package stream

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func next(t *testing.T, s *Subscriber) Event {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	msg, ok := s.Next(ctx)
	if !ok {
		t.Fatal("no event received")
	}
	var ev Event
	if err := json.Unmarshal(msg, &ev); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return ev
}

func TestHubPublishesToSubscriber(t *testing.T) {
	h := NewHub()
	s := h.Subscribe()
	defer h.Unsubscribe(s)

	h.Publish("run", map[string]any{"run_id": "01ABC", "status": "running"})

	ev := next(t, s)
	if ev.Type != "run" || ev.At == "" {
		t.Errorf("event = %+v", ev)
	}
	if h.Subscribers() != 1 {
		t.Errorf("subscribers = %d, want 1", h.Subscribers())
	}
}

func TestHubPublishNeverBlocks(t *testing.T) {
	h := NewHub()
	s := h.Subscribe()
	defer h.Unsubscribe(s)

	done := make(chan struct{})
	go func() {
		for i := range 5000 {
			h.Publish("log", map[string]any{"hash": "ab", "line": "…"})
			h.Publish("progress", map[string]any{"hash": "ab", "fields": map[string]any{"atoms": i}})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Publish blocked on a slow subscriber")
	}
}

// TestHubNeverDropsAStateEvent is the regression for a stale UI: a flood of log lines and
// progress must not push a state event out of the queue. "Drop when full" lost exactly the
// events that heal the UI, and there is no polling to recover from that.
func TestHubNeverDropsAStateEvent(t *testing.T) {
	h := NewHub()
	s := h.Subscribe()
	defer h.Unsubscribe(s)

	// Nobody reads while the flood happens: this is a browser tab that is busy rendering.
	for range 2000 {
		h.Publish("log", map[string]any{"hash": "ab", "line": "line"})
	}
	h.Publish("source", map[string]any{"hash": "ab"})
	h.Publish("clusters", map[string]any{"hash": "ab"})
	for range 2000 {
		h.Publish("log", map[string]any{"hash": "ab", "line": "line"})
	}
	h.Publish("run", map[string]any{"run_id": "01ABC", "status": "succeeded"})

	// Drain: every state event must come out, whatever the log tail did.
	seen := map[string]int{}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for s.Pending() > 0 {
		msg, ok := s.Next(ctx)
		if !ok {
			break
		}
		var ev Event
		if err := json.Unmarshal(msg, &ev); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if ev.Type != "log" {
			seen[ev.Type]++
		}
	}
	for _, typ := range []string{"source", "clusters", "run"} {
		if seen[typ] != 1 {
			t.Errorf("%s events = %d, want exactly 1 (state must never be dropped)\nseen: %v", typ, seen[typ], seen)
		}
	}
}

// TestHubCoalescesStateEvents: the client reacts to a state event by re-reading the container
// it names, so fifty "the cluster layer changed" events carry exactly the information of one.
func TestHubCoalescesStateEvents(t *testing.T) {
	h := NewHub()
	s := h.Subscribe()
	defer h.Unsubscribe(s)

	for i := range 50 {
		h.Publish("clusters", map[string]any{"hash": "ab", "pages": i})
	}
	h.Publish("progress", map[string]any{"hash": "ab", "fields": map[string]any{"atoms": 1}})
	h.Publish("progress", map[string]any{"hash": "ab", "fields": map[string]any{"atoms": 2}})

	first := next(t, s)
	if first.Type != "clusters" {
		t.Fatalf("first event = %s, want clusters", first.Type)
	}
	// The newest payload wins: coalescing keeps the latest state, not the first one.
	data, _ := first.Data.(map[string]any)
	if pages, ok := data["pages"].(float64); !ok || pages != 49 {
		t.Errorf("coalesced payload = %v, want the newest (pages=49)", first.Data)
	}
	second := next(t, s)
	if second.Type != "progress" {
		t.Fatalf("second event = %s, want progress", second.Type)
	}
	data, _ = second.Data.(map[string]any)
	fields, _ := data["fields"].(map[string]any)
	if atoms, ok := fields["atoms"].(float64); !ok || atoms != 2 {
		t.Errorf("coalesced progress = %v, want the newest (atoms=2)", second.Data)
	}
	// Nothing else follows: 50 cluster events and 2 progress events are 2 frames.
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if msg, ok := s.Next(ctx); ok {
		t.Fatalf("unexpected extra event: %s", msg)
	}
}

// TestHubKeepsEachAskReadApart: opening two answers in quick succession must reach a lagging window
// for both rows, so `ask` frames coalesce per answer id instead of by type alone.
func TestHubKeepsEachAskReadApart(t *testing.T) {
	h := NewHub()
	s := h.Subscribe()
	defer h.Unsubscribe(s)

	h.Publish("ask", map[string]any{"id": "a1", "unread": false})
	h.Publish("ask", map[string]any{"id": "a2", "unread": false})

	got := map[string]bool{}
	for range 2 {
		ev := next(t, s)
		if ev.Type != "ask" {
			t.Fatalf("event = %s, want ask", ev.Type)
		}
		data, _ := ev.Data.(map[string]any)
		id, _ := data["id"].(string)
		got[id] = true
	}
	if !got["a1"] || !got["a2"] {
		t.Errorf("ask frames = %v, want both rows delivered", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if msg, ok := s.Next(ctx); ok {
		t.Fatalf("unexpected extra event: %s", msg)
	}
}

// TestHubCoalescesOneAskRead: two frames for the SAME answer mean the same read state, so they
// share one slot.
func TestHubCoalescesOneAskRead(t *testing.T) {
	h := NewHub()
	s := h.Subscribe()
	defer h.Unsubscribe(s)

	h.Publish("ask", map[string]any{"id": "a1", "unread": false})
	h.Publish("ask", map[string]any{"id": "a1", "unread": false})

	ev := next(t, s)
	data, _ := ev.Data.(map[string]any)
	if id, _ := data["id"].(string); id != "a1" {
		t.Errorf("coalesced ask = %v, want a1", ev.Data)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if msg, ok := s.Next(ctx); ok {
		t.Fatalf("unexpected extra event for the same ask: %s", msg)
	}
}

// TestHubCoalescesAutomationFrames: an `automation` frame makes every window re-read the whole rule
// list, so only the newest one matters. It must share a slot instead of queueing up.
func TestHubCoalescesAutomationFrames(t *testing.T) {
	h := NewHub()
	s := h.Subscribe()
	defer h.Unsubscribe(s)

	h.Publish("automation", map[string]any{"slug": "weekly-digest", "action": "saved"})
	h.Publish("automation", map[string]any{"slug": "weekly-digest", "action": "run_started"})
	h.Publish("automation", map[string]any{"slug": "weekly-digest", "action": "run_finished"})

	ev := next(t, s)
	if ev.Type != "automation" {
		t.Fatalf("event = %s, want automation", ev.Type)
	}
	data, _ := ev.Data.(map[string]any)
	if action, _ := data["action"].(string); action != "run_finished" {
		t.Errorf("coalesced automation = %v, want the newest frame", ev.Data)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if msg, ok := s.Next(ctx); ok {
		t.Fatalf("unexpected extra event: %s", msg)
	}
}

// TestHubAutomationSurvivesLogPressure: `/api/v1/automations` is exempt from `publishWrites`, so the
// handler's own frame is the only notification a second window gets. It must outrank a full log tail
// like every other state event.
func TestHubAutomationSurvivesLogPressure(t *testing.T) {
	h := NewHub()
	s := h.Subscribe()
	defer h.Unsubscribe(s)

	for range maxLogLines + 50 {
		h.Publish("log", map[string]any{"hash": "ab", "line": "line"})
	}
	h.Publish("automation", map[string]any{"slug": "weekly-digest", "action": "saved"})

	var got bool
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for s.Pending() > 0 {
		msg, ok := s.Next(ctx)
		if !ok {
			break
		}
		var ev Event
		if err := json.Unmarshal(msg, &ev); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if ev.Type == "automation" {
			got = true
		}
	}
	if !got {
		t.Error("the automation state event was dropped behind the log tail")
	}
}

// TestHubKeepsTheNewestLogLines: the log is a live tail — when it is cut, it is cut at the
// front, so what the overlay shows is what the run is doing now.
func TestHubKeepsTheNewestLogLines(t *testing.T) {
	h := NewHub()
	s := h.Subscribe()
	defer h.Unsubscribe(s)

	for i := range maxLogLines + 50 {
		h.Publish("log", map[string]any{"hash": "ab", "line": string(rune('a' + i%26))})
	}
	lines := 0
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for s.Pending() > 0 {
		msg, ok := s.Next(ctx)
		if !ok {
			break
		}
		var ev Event
		if err := json.Unmarshal(msg, &ev); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if ev.Type == "log" {
			lines++
		}
	}
	if lines != maxLogLines {
		t.Errorf("log lines = %d, want the tail bounded at %d", lines, maxLogLines)
	}
}

func TestHubUnsubscribeRemovesSubscriber(t *testing.T) {
	h := NewHub()
	s := h.Subscribe()
	if h.Subscribers() != 1 {
		t.Fatalf("subscribers = %d, want 1", h.Subscribers())
	}
	s.Close()
	s.Close() // safe twice
	if h.Subscribers() != 0 {
		t.Errorf("subscribers = %d, want 0", h.Subscribers())
	}
	// A closed subscriber's Next returns immediately.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, ok := s.Next(ctx); ok {
		t.Error("Next returned an event after Close")
	}
}
