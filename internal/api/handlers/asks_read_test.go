package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/oklog/ulid/v2"

	"github.com/TheFranconianCoder/thought-keeper/internal/api/handlers"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/partialentities"
)

type recordingAskNotifier struct {
	types []string
	data  []map[string]any
}

func (n *recordingAskNotifier) Publish(typ string, data any) {
	n.types = append(n.types, typ)
	if m, ok := data.(map[string]any); ok {
		n.data = append(n.data, m)
	}
}

func askReadRequest(t *testing.T, h handlers.AskHandler, id string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/asks/"+id+"/read", nil)
	route := chi.NewRouteContext()
	route.URLParams.Add("id", id)
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, route))
	rec := httptest.NewRecorder()
	h.MarkRead(rec, req)
	return rec
}

// TestAskMarkReadAnnouncesOnlyAChange: opening an unread answer clears the flag and publishes one
// targeted ask frame; a second open is a quiet no-op.
func TestAskMarkReadAnnouncesOnlyAChange(t *testing.T) {
	id := ulid.Make()
	notifier := &recordingAskNotifier{}
	unread := true
	h := handlers.AskHandler{
		ReadMarker: func(_ context.Context, got ulid.ULID) (partialentities.PartialAsk, bool, error) {
			if got != id {
				t.Fatalf("id = %s, want %s", got, id)
			}
			changed := unread
			unread = false
			return partialentities.PartialAsk{ID: got, Question: "q", Answer: "a", Unread: unread}, changed, nil
		},
		Notifier: notifier,
	}

	rec := askReadRequest(t, h, id.String())
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body struct {
		Unread bool `json:"unread"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Unread {
		t.Fatalf("body = %+v, want unread false", body)
	}
	if len(notifier.types) != 1 || notifier.types[0] != "ask" {
		t.Fatalf("events = %v, want one ask frame", notifier.types)
	}
	if notifier.data[0]["id"] != id.String() || notifier.data[0]["unread"] != false {
		t.Fatalf("event data = %+v, want the answer id and unread false", notifier.data[0])
	}

	again := askReadRequest(t, h, id.String())
	if again.Code != http.StatusOK {
		t.Fatalf("second status = %d", again.Code)
	}
	if len(notifier.types) != 1 {
		t.Fatalf("events after an unchanged read = %v, want no second frame", notifier.types)
	}
}

// TestAskMarkReadRejectsAnInvalidID keeps a malformed id from reaching the use case.
func TestAskMarkReadRejectsAnInvalidID(t *testing.T) {
	h := handlers.AskHandler{
		ReadMarker: func(context.Context, ulid.ULID) (partialentities.PartialAsk, bool, error) {
			t.Fatal("marker called for an invalid id")
			return partialentities.PartialAsk{}, false, nil
		},
	}
	rec := askReadRequest(t, h, "bad")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}
