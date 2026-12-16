package handlers

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/oklog/ulid/v2"

	"github.com/TheFranconianCoder/thought-keeper/internal/api/payloads"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases"
	"github.com/TheFranconianCoder/thought-keeper/internal/types"
)

// AskHandler serves the saved Ask area. Answers are written automatically by the query use case;
// this handler only lists, reads and deletes.
type AskHandler struct {
	Lister       usecases.AskLister
	Getter       usecases.AskGetter
	Deleter      usecases.AskDeleter
	TitleEnsurer usecases.AskTitleEnsurer
	UnseenLister usecases.AskUnseenLister
}

// List serves GET /api/v1/asks.
func (h AskHandler) List(w http.ResponseWriter, r *http.Request) {
	asks, err := h.Lister(r.Context(), atoiDefault(r.URL.Query().Get("limit"), 50), atoiDefault(r.URL.Query().Get("offset"), 0))
	if err != nil {
		payloads.WriteError(w, err)
		return
	}
	out := make([]payloads.AskSummary, 0, len(asks))
	for _, a := range asks {
		out = append(out, payloads.AskSummaryFromUseCase(a))
	}
	payloads.WriteJSON(w, http.StatusOK, payloads.AskList{Asks: out, Count: len(out)})
}

// Unseen serves GET /api/v1/asks/unseen?since=<RFC3339>: the batch of finished answers created
// after that instant, with the count, the newest page and the oldest creation. A missing or
// unparsable `since` is invalid: there is no "all of it" answer.
func (h AskHandler) Unseen(w http.ResponseWriter, r *http.Request) {
	if h.UnseenLister == nil {
		payloads.WriteError(w, types.ErrNotFound)
		return
	}
	raw := strings.TrimSpace(r.URL.Query().Get("since"))
	if raw == "" {
		payloads.WriteError(w, types.New("invalid_body", "since is required", nil))
		return
	}
	since, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		payloads.WriteError(w, types.New("invalid_body", "since must be an RFC3339 timestamp", err))
		return
	}
	limit := atoiDefault(r.URL.Query().Get("limit"), 8)
	batch, err := h.UnseenLister(r.Context(), since, limit)
	if err != nil {
		payloads.WriteError(w, err)
		return
	}
	payloads.WriteJSON(w, http.StatusOK, payloads.AskUnseenFromUseCase(batch))
}

// GetOne serves GET /api/v1/asks/{id}.
func (h AskHandler) GetOne(w http.ResponseWriter, r *http.Request) {
	id, err := ulid.ParseStrict(chi.URLParam(r, "id"))
	if err != nil {
		payloads.WriteError(w, types.New("invalid_id", "id must be a 26-character ULID", types.ErrInvalidID))
		return
	}
	a, err := h.Getter(r.Context(), id)
	if err != nil {
		payloads.WriteError(w, err)
		return
	}
	payloads.WriteJSON(w, http.StatusOK, payloads.AskFromUseCase(a))
}

// EnsureTitle serves POST /api/v1/asks/{id}/title: derive and store the title of an older answer
// that has none. It is idempotent and answers the current Ask; the answer is never changed.
func (h AskHandler) EnsureTitle(w http.ResponseWriter, r *http.Request) {
	if h.TitleEnsurer == nil {
		payloads.WriteError(w, types.ErrNotFound)
		return
	}
	id, err := ulid.ParseStrict(chi.URLParam(r, "id"))
	if err != nil {
		payloads.WriteError(w, types.New("invalid_id", "id must be a 26-character ULID", types.ErrInvalidID))
		return
	}
	a, err := h.TitleEnsurer(r.Context(), id)
	if err != nil {
		payloads.WriteError(w, err)
		return
	}
	payloads.WriteJSON(w, http.StatusOK, payloads.AskFromUseCase(a))
}

// DeleteOne serves DELETE /api/v1/asks/{id}.
func (h AskHandler) DeleteOne(w http.ResponseWriter, r *http.Request) {
	id, err := ulid.ParseStrict(chi.URLParam(r, "id"))
	if err != nil {
		payloads.WriteError(w, types.New("invalid_id", "id must be a 26-character ULID", types.ErrInvalidID))
		return
	}
	if err := h.Deleter(r.Context(), id); err != nil {
		payloads.WriteError(w, err)
		return
	}
	payloads.WriteJSON(w, http.StatusOK, map[string]string{"id": id.String()})
}
