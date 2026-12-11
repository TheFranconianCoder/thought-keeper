package entities

import "time"

// AutomationRunStatus is the scheduler's last outcome for one rule.
type AutomationRunStatus string

const (
	// AutomationRunning means an attempt was enqueued and has not reported back yet.
	AutomationRunning AutomationRunStatus = "running"
	// AutomationSucceeded means the run finished; last_ok_at is the next window's baseline.
	AutomationSucceeded AutomationRunStatus = "succeeded"
	// AutomationFailed means the run returned an error; the next run covers the failed gap.
	AutomationFailed AutomationRunStatus = "failed"
	// AutomationAborted means the process stopped while the run was in flight.
	AutomationAborted AutomationRunStatus = "aborted"
)

// AutomationSchedule is a rule's cadence in the entity's own shape. It is deliberately not
// schedule.Spec: the core entity imports nothing, and the use case maps between the two.
type AutomationSchedule struct {
	// Kind is daily, weekly or monthly.
	Kind string
	// Time is the wall clock as HH:MM in Zone.
	Time string
	// Weekday is 0=Sunday..6=Saturday for a weekly rule.
	Weekday int
	// Day is 1..31 for a monthly rule; a longer day clamps to the month's end.
	Day int
}

// Automation is one standing question: a vault RECORD (automations/<slug>.md), not an index row.
//
// Two owners share the file. The editor owns the definition (Name, Question, Source, Schedule,
// Zone, Enabled); the scheduler owns the run state (LastDueAt, LastRunAt, LastRunID, LastStatus,
// LastError, LastOKAt). A definition save preserves the run block, and a run-state write preserves
// the definition (ADR 0016).
type Automation struct {
	Slug     string
	Name     string
	Question string
	// Source is the SHA-256 hash of the one source the question is scoped to, or empty.
	Source   string
	Schedule AutomationSchedule
	// Zone is the IANA zone the wall clock lives in. The zone is a property of the rule, so a
	// desktop and a phone agree about "18:00".
	Zone    string
	Enabled bool
	Created time.Time
	Updated time.Time

	// The scheduler's run state.
	LastDueAt  time.Time
	LastRunAt  time.Time
	LastRunID  string
	LastStatus AutomationRunStatus
	LastError  string
	// LastOKAt is the end of the last SUCCESSFUL run and therefore the next window's baseline.
	LastOKAt time.Time
}
