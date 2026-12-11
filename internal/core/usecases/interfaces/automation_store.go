package interfaces

import (
	"context"
	"time"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
)

// AutomationRunState is the RUN BLOCK of one automation: what the scheduler writes and the editor
// never touches. It is a separate value so a run-state write cannot accidentally rewrite a
// definition.
type AutomationRunState struct {
	LastDueAt  time.Time
	LastRunAt  time.Time
	LastRunID  string
	LastStatus entities.AutomationRunStatus
	LastError  string
	LastOKAt   time.Time
}

// AutomationStore persists the reader's standing questions in the vault's automations/ area. Each
// rule is one Markdown record; the file is the truth and no index table exists.
type AutomationStore interface {
	List(ctx context.Context) ([]entities.Automation, error)
	Get(ctx context.Context, slug string) (entities.Automation, error)
	// Save writes a DEFINITION. It is a read-modify-write under the slug's lock and preserves the
	// run block, so the editor cannot clobber a run.
	Save(ctx context.Context, rule entities.Automation) error
	Delete(ctx context.Context, slug string) error
	// RecordRun rewrites the RUN BLOCK only, preserving the definition.
	RecordRun(ctx context.Context, slug string, state AutomationRunState) error
}
