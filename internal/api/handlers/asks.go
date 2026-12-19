package handlers

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/oklog/ulid/v2"

	"github.com/TheFranconianCoder/thought-keeper/internal/api/payloads"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases"
	"github.com/TheFranconianCoder/thought-keeper/internal/types"
)

// AskNotifier broadcasts a changed Ask row so every other window clears its unread dot.
type AskNotifier interface {
	Publish(typ string, data any)
}

// AskHandler serves the saved Ask area. Answers are written automatically by the query use case;
// this handler lists, reads, marks read and deletes them.
type AskHandler struct {
	Lister       usecases.AskLister
	Getter       usecases.AskGetter
	Deleter      usecases.AskDeleter
	TitleEnsurer usecases.AskTitleEnsurer
	ReadMarker   usecases.AskReadMarker
	Notifier     AskNotifier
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

// MarkRead serves POST /api/v1/asks/{id}/read: the reader opened this answer, so its unread flag
// drops. It is idempotent, answers the current Ask, and publishes one targeted frame only when a
// flag was actually removed.
func (h AskHandler) MarkRead(w http.ResponseWriter, r *http.Request) {
	if h.ReadMarker == nil {
		payloads.WriteError(w, types.ErrNotFound)
		return
	}
	id, err := ulid.ParseStrict(chi.URLParam(r, "id"))
	if err != nil {
		payloads.WriteError(w, types.New("invalid_id", "id must be a 26-character ULID", types.ErrInvalidID))
		return
	}
	a, changed, err := h.ReadMarker(r.Context(), id)
	if err != nil {
		payloads.WriteError(w, err)
		return
	}
	if changed && h.Notifier != nil {
		h.Notifier.Publish("ask", map[string]any{"id": id.String(), "unread": false})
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
