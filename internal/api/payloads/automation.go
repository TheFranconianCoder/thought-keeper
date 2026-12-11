package payloads

import (
	"time"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases"
)

// AutomationSchedule is a rule's cadence on the wire.
type AutomationSchedule struct {
	Kind    string `json:"kind"`
	Time    string `json:"time"`
	Weekday int    `json:"weekday"`
	Day     int    `json:"day,omitempty"`
}

// Automation is one rule as the manager shows it: its definition, its run state and its computed
// next run. `running` says an attempt is in flight.
type Automation struct {
	Slug     string             `json:"slug"`
	Name     string             `json:"name"`
	Question string             `json:"question"`
	Source   string             `json:"source,omitempty"`
	Schedule AutomationSchedule `json:"schedule"`
	Zone     string             `json:"zone"`
	Enabled  bool               `json:"enabled"`
	Created  string             `json:"created,omitempty"`
	Updated  string             `json:"updated,omitempty"`

	NextRunAt string `json:"next_run_at,omitempty"`
	Running   bool   `json:"running,omitempty"`

	LastDueAt  string `json:"last_due_at,omitempty"`
	LastRunAt  string `json:"last_run_at,omitempty"`
	LastRunID  string `json:"last_run_id,omitempty"`
	LastStatus string `json:"last_status,omitempty"`
	LastError  string `json:"last_error,omitempty"`
	LastOKAt   string `json:"last_ok_at,omitempty"`
}

// AutomationList is the answer of GET /api/v1/automations.
type AutomationList struct {
	Automations []Automation `json:"automations"`
	Count       int          `json:"count"`
}

// AutomationRequest is the definition body a save sends. The run block is never part of it. `enabled`
// is a pointer so a create that omits it means "on" while an update can turn a rule off.
type AutomationRequest struct {
	Name     string             `json:"name"`
	Question string             `json:"question"`
	Source   string             `json:"source,omitempty"`
	Schedule AutomationSchedule `json:"schedule"`
	Zone     string             `json:"zone"`
	Enabled  *bool              `json:"enabled,omitempty"`
}

// AutomationListFromUseCase maps the rules to their wire shape.
func AutomationListFromUseCase(in []usecases.AutomationView) AutomationList {
	out := make([]Automation, 0, len(in))
	for _, view := range in {
		out = append(out, AutomationFromUseCase(view))
	}
	return AutomationList{Automations: out, Count: len(out)}
}

// AutomationFromUseCase maps one rule.
func AutomationFromUseCase(view usecases.AutomationView) Automation {
	rule := view.Rule
	return Automation{
		Slug: rule.Slug, Name: rule.Name, Question: rule.Question, Source: rule.Source,
		Schedule: AutomationSchedule{
			Kind: rule.Schedule.Kind, Time: rule.Schedule.Time,
			Weekday: rule.Schedule.Weekday, Day: rule.Schedule.Day,
		},
		Zone: rule.Zone, Enabled: rule.Enabled,
		Created:    wireInstant(rule.Created),
		Updated:    wireInstant(rule.Updated),
		NextRunAt:  wireInstant(view.NextRunAt),
		Running:    view.Running,
		LastDueAt:  wireInstant(rule.LastDueAt),
		LastRunAt:  wireInstant(rule.LastRunAt),
		LastRunID:  rule.LastRunID,
		LastStatus: string(rule.LastStatus),
		LastError:  rule.LastError,
		LastOKAt:   wireInstant(rule.LastOKAt),
	}
}

// wireInstant formats an instant, or the empty string for the zero time.
func wireInstant(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
