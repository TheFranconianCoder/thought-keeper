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

// TestAskEnsureTitleReturnsTheUpdatedAsk: the endpoint derives a missing title and answers the
// current record with the title and the original question.
func TestAskEnsureTitleReturnsTheUpdatedAsk(t *testing.T) {
	id := ulid.Make()
	h := handlers.AskHandler{
		TitleEnsurer: func(_ context.Context, got ulid.ULID) (partialentities.PartialAsk, error) {
			if got != id {
				t.Fatalf("id = %s, want %s", got, id)
			}
			return partialentities.PartialAsk{
				ID: got, Title: "Caching stores computed results", Question: "What is caching?",
				Answer: "Caching stores a computed result.",
			}, nil
		},
	}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/asks/"+id.String()+"/title", nil)
	route := chi.NewRouteContext()
	route.URLParams.Add("id", id.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, route))
	rec := httptest.NewRecorder()
	h.EnsureTitle(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body struct {
		Title    string `json:"title"`
		Question string `json:"question"`
		Answer   string `json:"answer"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Title != "Caching stores computed results" || body.Question != "What is caching?" {
		t.Fatalf("body = %+v", body)
	}
}

// TestAskEnsureTitleRejectsAnInvalidID keeps a malformed id from reaching the use case.
func TestAskEnsureTitleRejectsAnInvalidID(t *testing.T) {
	h := handlers.AskHandler{
		TitleEnsurer: func(context.Context, ulid.ULID) (partialentities.PartialAsk, error) {
			t.Fatal("ensurer called for an invalid id")
			return partialentities.PartialAsk{}, nil
		},
	}
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/asks/bad/title", nil)
	route := chi.NewRouteContext()
	route.URLParams.Add("id", "bad")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, route))
	rec := httptest.NewRecorder()
	h.EnsureTitle(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}
