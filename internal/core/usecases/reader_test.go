package usecases_test

import (
	"context"
	"testing"
	"time"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases"
)

type fakeReaderStore struct {
	state  entities.ReaderState
	writes []time.Time
}

func (f *fakeReaderStore) Read(context.Context) (entities.ReaderState, error) {
	return f.state, nil
}

func (f *fakeReaderStore) WriteAsksSeen(_ context.Context, at time.Time) error {
	f.state.AsksSeenAt = at
	f.writes = append(f.writes, at)
	return nil
}

type fakeReaderClock struct{ now time.Time }

func (f fakeReaderClock) Now() time.Time { return f.now }

func at(hour int) time.Time {
	return time.Date(2026, 11, 7, hour, 0, 0, 0, time.UTC)
}

// TestAsksActivationSettlesOnlyTheAnswerBatch: the Ask list moves asks_seen_at to the newest stored
// creation; a second acknowledgment with nothing newer writes nothing.
func TestAsksActivationSettlesOnlyTheAnswerBatch(t *testing.T) {
	answers := &fakeAskStore{saved: []entities.Ask{
		{CreatedAt: at(7)},
		{CreatedAt: at(9)},
	}}
	store := &fakeReaderStore{state: entities.ReaderState{AsksSeenAt: at(5)}}
	uc := usecases.Reader{Store: store, Asks: answers, Clock: fakeReaderClock{now: at(10)}}

	act, err := uc.Activate(context.Background())
	if err != nil {
		t.Fatalf("activate: %v", err)
	}
	if !act.Since.Equal(at(5)) || !act.SeenAt.Equal(at(9)) {
		t.Fatalf("since/seen = %v/%v, want 5/9", act.Since, act.SeenAt)
	}
	if !store.state.AsksSeenAt.Equal(at(9)) {
		t.Fatalf("asks = %v, want the newest creation", store.state.AsksSeenAt)
	}

	act, err = uc.Activate(context.Background())
	if err != nil {
		t.Fatalf("second activate: %v", err)
	}
	if !act.Since.Equal(at(9)) || !act.SeenAt.Equal(at(9)) {
		t.Fatalf("second since/seen = %v/%v, want 9/9", act.Since, act.SeenAt)
	}
	if len(store.writes) != 1 {
		t.Fatalf("writes = %v, want one", store.writes)
	}
}

// TestFirstAsksActivationInitializesToNow: a fresh vault's first Ask visit settles at the clock and
// does not flag the whole history.
func TestFirstAsksActivationInitializesToNow(t *testing.T) {
	store := &fakeReaderStore{}
	uc := usecases.Reader{Store: store, Asks: &fakeAskStore{}, Clock: fakeReaderClock{now: at(10)}}

	act, err := uc.Activate(context.Background())
	if err != nil {
		t.Fatalf("activate: %v", err)
	}
	if !act.First || !act.Since.IsZero() || !act.SeenAt.Equal(at(10)) {
		t.Fatalf("first/since/seen = %v/%v/%v, want true/zero/10", act.First, act.Since, act.SeenAt)
	}
	if !store.state.AsksSeenAt.Equal(at(10)) {
		t.Fatalf("asks = %v, want now", store.state.AsksSeenAt)
	}
}

// TestFirstVisitNeverStartsBeforeTheNewestAnswer: a watermark ahead of the clock still settles on
// the newest stored creation, so nothing is lost behind it.
func TestFirstVisitNeverStartsBeforeTheNewestAnswer(t *testing.T) {
	store := &fakeReaderStore{}
	answers := &fakeAskStore{saved: []entities.Ask{{CreatedAt: at(9)}}}
	uc := usecases.Reader{Store: store, Asks: answers, Clock: fakeReaderClock{now: at(8)}}

	act, err := uc.Activate(context.Background())
	if err != nil {
		t.Fatalf("activate: %v", err)
	}
	if !act.SeenAt.Equal(at(9)) {
		t.Fatalf("seen_at = %v, want the newest answer", act.SeenAt)
	}
}

// TestStateReadsWithoutAcknowledging keeps a resync a pure read.
func TestStateReadsWithoutAcknowledging(t *testing.T) {
	store := &fakeReaderStore{state: entities.ReaderState{AsksSeenAt: at(7)}}
	uc := usecases.Reader{Store: store, Asks: &fakeAskStore{}, Clock: fakeReaderClock{now: at(10)}}

	st, err := uc.State(context.Background())
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if !st.AsksSeenAt.Equal(at(7)) {
		t.Fatalf("state = %v, want 7", st.AsksSeenAt)
	}
	if len(store.writes) != 0 {
		t.Fatalf("state wrote: %v", store.writes)
	}
}
