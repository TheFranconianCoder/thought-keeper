package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases"
)

// TestRefreshUrlsReportsTheDeferredChanges: `changed` counts every page whose text differs, and
// `deferred` the subset the vault did NOT store because the drift is below the threshold. A reader
// who sees "changed 12" must be able to see that eleven of them cost nothing.
func TestRefreshUrlsReportsTheDeferredChanges(t *testing.T) {
	h := URLHandler{
		Refresh: func(context.Context) (usecases.RefreshResult, error) {
			return usecases.RefreshResult{}, nil
		},
		RefreshAll: func(context.Context) (usecases.RefreshResult, error) {
			return usecases.RefreshResult{
				Checked: 3, Changed: 2, Material: 1, Deferred: 1,
				DeferredHashes: []string{"aa"},
			}, nil
		},
	}

	rec := httptest.NewRecorder()
	h.Post(rec, httptest.NewRequestWithContext(context.Background(), "POST", "/api/v1/refresh-urls", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got := body["deferred"]; got != float64(1) {
		t.Errorf("deferred = %v, want 1", got)
	}
	if got := body["changed"]; got != float64(2) {
		t.Errorf("changed = %v, want 2", got)
	}
}

// TestRefreshReportsARetitleWithoutAnEvent: a title correction is reported as `retitled` and handed
// to OnRetitled. It is not a change, so neither OnReplaced nor OnChanged may fire for it — an open
// window follows the `source` event the app publishes after the exclusive retitle.
func TestRefreshReportsARetitleWithoutAnEvent(t *testing.T) {
	corrections := []usecases.TitleCorrection{{Hash: strings.Repeat("a", 64), Title: "New title"}}
	result := usecases.RefreshResult{Checked: 1, Retitled: 1, TitleCorrections: corrections}

	var (
		retitledCalls []usecases.TitleCorrection
		changedCalls  []string
		replacedCalls []string
	)
	h := URLHandler{
		Refresh:    func(context.Context) (usecases.RefreshResult, error) { return result, nil },
		RefreshAll: func(context.Context) (usecases.RefreshResult, error) { return result, nil },
		RefreshOne: func(context.Context, string) (usecases.RefreshResult, error) { return result, nil },
		OnRetitled: func(in []usecases.TitleCorrection) { retitledCalls = append(retitledCalls, in...) },
		OnChanged:  func(hash string) { changedCalls = append(changedCalls, hash) },
		OnReplaced: func(hash, _ string) { replacedCalls = append(replacedCalls, hash) },
	}

	rec := httptest.NewRecorder()
	h.Post(rec, httptest.NewRequestWithContext(context.Background(), "POST", "/api/v1/refresh-urls", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got := body["retitled"]; got != float64(1) {
		t.Errorf("retitled = %v, want 1", got)
	}

	router := chi.NewRouter()
	router.Post("/sources/{hash}/refresh", h.PostOne)
	rec = httptest.NewRecorder()
	req := httptest.NewRequestWithContext(context.Background(), "POST",
		"/sources/"+strings.Repeat("a", 64)+"/refresh", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("one-source status = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode one-source: %v", err)
	}
	if got := body["retitled"]; got != float64(1) {
		t.Errorf("one-source retitled = %v, want 1", got)
	}

	if len(retitledCalls) != 2 {
		t.Fatalf("OnRetitled calls = %d, want one per endpoint", len(retitledCalls))
	}
	for _, c := range retitledCalls {
		if c.Title != "New title" {
			t.Errorf("correction title = %q", c.Title)
		}
	}
	if len(changedCalls) != 0 || len(replacedCalls) != 0 {
		t.Errorf("a correction fired OnChanged/OnReplaced: %v %v", changedCalls, replacedCalls)
	}
}
