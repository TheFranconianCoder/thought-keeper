package handlers

import (
	"context"
	"net/http"

	"github.com/TheFranconianCoder/thought-keeper/internal/api/payloads"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/types"
)

// ReaderStateProvider returns the Ask seen watermark without acknowledging anything.
type ReaderStateProvider func(ctx context.Context) (entities.ReaderState, error)

// ReaderActivator answers the Ask list that became active with the baseline it marks from, and lets
// the list acknowledge the answer batch.
type ReaderActivator func(ctx context.Context) (entities.ReaderActivation, error)

// ReaderNotifier broadcasts a watermark change to every connected client, so answers another client
// just acknowledged stop being unseen here too.
type ReaderNotifier interface {
	Publish(typ string, data any)
}

// ReaderHandler serves the vault's Ask seen watermark.
type ReaderHandler struct {
	State     ReaderStateProvider
	Activator ReaderActivator
	Notifier  ReaderNotifier
}

// Get serves GET /api/v1/reader.
func (h ReaderHandler) Get(w http.ResponseWriter, r *http.Request) {
	if h.State == nil {
		payloads.WriteError(w, types.ErrNotFound)
		return
	}
	st, err := h.State(r.Context())
	if err != nil {
		payloads.WriteError(w, err)
		return
	}
	payloads.WriteJSON(w, http.StatusOK, payloads.ReaderStateFromUseCase(st))
}

// Activate serves POST /api/v1/reader/active. It is the Ask list saying "I am active"; the answer
// carries the baseline the list marks from and moves the answer watermark. One moved watermark
// publishes one `reader` frame carrying the new instant; a call that changed nothing publishes none.
func (h ReaderHandler) Activate(w http.ResponseWriter, r *http.Request) {
	if h.Activator == nil {
		payloads.WriteError(w, types.ErrNotFound)
		return
	}
	act, err := h.Activator(r.Context())
	if err != nil {
		payloads.WriteError(w, err)
		return
	}
	out := payloads.ReaderActivationFromUseCase(act)
	if h.Notifier != nil && act.SeenAt.After(act.Since) {
		data := map[string]any{"seen_at": out.SeenAt}
		if act.First {
			data["first"] = true
		}
		h.Notifier.Publish("reader", data)
	}
	payloads.WriteJSON(w, http.StatusOK, out)
}
