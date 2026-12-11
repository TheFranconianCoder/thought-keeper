package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/TheFranconianCoder/thought-keeper/internal/api/payloads"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases"
	"github.com/TheFranconianCoder/thought-keeper/internal/types"
)

// AutomationLister lists the reader's standing questions with their next run.
type AutomationLister func(ctx context.Context) ([]usecases.AutomationView, error)

// AutomationSaver writes one rule's definition; an empty slug creates.
type AutomationSaver func(ctx context.Context, slug string, in usecases.AutomationInput) (usecases.AutomationView, error)

// AutomationDeleter removes one rule and keeps its answers.
type AutomationDeleter func(ctx context.Context, slug string) error

// AutomationRunner starts one rule now and returns the run id.
type AutomationRunner interface {
	ScheduleAutomationRun(ctx context.Context, slug string) (string, error)
}

// AutomationHandler serves the automations manager and its "run now" action.
type AutomationHandler struct {
	Lister  AutomationLister
	Saver   AutomationSaver
	Deleter AutomationDeleter
	Runner  AutomationRunner
	// Notifier publishes the `automation` state frame after a successful write. The handler
	// announces itself, so the route is exempt from the coarse publish net.
	Notifier interface {
		Publish(typ string, data any)
	}
}

// List serves GET /api/v1/automations.
func (h AutomationHandler) List(w http.ResponseWriter, r *http.Request) {
	if h.Lister == nil {
		payloads.WriteError(w, types.ErrNotFound)
		return
	}
	views, err := h.Lister(r.Context())
	if err != nil {
		payloads.WriteError(w, err)
		return
	}
	payloads.WriteJSON(w, http.StatusOK, payloads.AutomationListFromUseCase(views))
}

// Post serves POST /api/v1/automations.
func (h AutomationHandler) Post(w http.ResponseWriter, r *http.Request) {
	in, ok := decodeAutomation(w, r)
	if !ok {
		return
	}
	if h.Saver == nil {
		payloads.WriteError(w, types.ErrNotFound)
		return
	}
	view, err := h.Saver(r.Context(), "", in)
	if err != nil {
		payloads.WriteError(w, err)
		return
	}
	h.announce(view.Rule.Slug)
	payloads.WriteJSON(w, http.StatusCreated, payloads.AutomationFromUseCase(view))
}

// Put serves PUT /api/v1/automations/{slug}.
func (h AutomationHandler) Put(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(chi.URLParam(r, "slug"))
	if slug == "" {
		payloads.WriteError(w, types.New("invalid_automation", "an automation slug is required", nil))
		return
	}
	in, ok := decodeAutomation(w, r)
	if !ok {
		return
	}
	if h.Saver == nil {
		payloads.WriteError(w, types.ErrNotFound)
		return
	}
	view, err := h.Saver(r.Context(), slug, in)
	if err != nil {
		payloads.WriteError(w, err)
		return
	}
	h.announce(view.Rule.Slug)
	payloads.WriteJSON(w, http.StatusOK, payloads.AutomationFromUseCase(view))
}

// Delete serves DELETE /api/v1/automations/{slug}.
func (h AutomationHandler) Delete(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(chi.URLParam(r, "slug"))
	if h.Deleter == nil {
		payloads.WriteError(w, types.ErrNotFound)
		return
	}
	if err := h.Deleter(r.Context(), slug); err != nil {
		payloads.WriteError(w, err)
		return
	}
	h.announce(slug)
	payloads.WriteJSON(w, http.StatusOK, map[string]string{"slug": slug})
}

// RunNow serves POST /api/v1/automations/{slug}/run. The occurrence is served now, whatever the
// schedule says; the answer is an ordinary saved Ask.
func (h AutomationHandler) RunNow(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(chi.URLParam(r, "slug"))
	if h.Runner == nil {
		payloads.WriteError(w, types.ErrNotFound)
		return
	}
	runID, err := h.Runner.ScheduleAutomationRun(r.Context(), slug)
	if err != nil {
		payloads.WriteError(w, err)
		return
	}
	h.announce(slug)
	payloads.WriteJSON(w, http.StatusAccepted, map[string]string{"run_id": runID})
}

func (h AutomationHandler) announce(slug string) {
	if h.Notifier == nil {
		return
	}
	h.Notifier.Publish("automation", map[string]any{"slug": slug})
}

// decodeAutomation reads the editor's body. A rule is enabled unless it says otherwise.
func decodeAutomation(w http.ResponseWriter, r *http.Request) (usecases.AutomationInput, bool) {
	var req payloads.AutomationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		payloads.WriteError(w, types.New("invalid_body", "invalid JSON body", err))
		return usecases.AutomationInput{}, false
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	return usecases.AutomationInput{
		Name: req.Name, Question: req.Question, Source: req.Source,
		Schedule: entities.AutomationSchedule{
			Kind: req.Schedule.Kind, Time: req.Schedule.Time,
			Weekday: req.Schedule.Weekday, Day: req.Schedule.Day,
		},
		Zone:    req.Zone,
		Enabled: enabled,
	}, true
}
