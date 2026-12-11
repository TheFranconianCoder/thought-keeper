// Package automations persists the reader's standing questions in the vault:
// <vault>/automations/<slug>.md, one YAML record per rule.
//
// The file is the truth, like the vocabulary, the interests and the wiki pages. A rule is a DECISION
// and no index can rebuild it. Two owners share the file: the editor writes the definition, the
// scheduler writes the run block. Save preserves the run block and RecordRun preserves the
// definition, both under the slug's lock, so neither can lose the other's write (ADR 0016).
package automations

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/interfaces"
	"github.com/TheFranconianCoder/thought-keeper/internal/types"
)

// Ext is the file extension of one rule (<slug>.md).
const Ext = ".md"

// Store reads and writes the automations of one vault.
type Store struct {
	root string
	mu   sync.Mutex
	// locks serialises the read-modify-write of ONE rule: an editor save and a scheduler run-state
	// write must not lose each other.
	locks map[string]*sync.Mutex
}

// New returns a store rooted at the vault's automations directory.
func New(root string) *Store { return &Store{root: root} }

// Root is the automations directory.
func (s *Store) Root() string { return s.root }

// Path is a rule's file.
func (s *Store) Path(slug string) string { return filepath.Join(s.root, slug+Ext) }

// List returns every rule, oldest first. A missing directory is a vault that has never created one,
// not an error, and a malformed rule is skipped: one bad record must not hide the others.
func (s *Store) List(_ context.Context) ([]entities.Automation, error) {
	entries, err := os.ReadDir(s.root)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("automations: list: %w", err)
	}
	out := make([]entities.Automation, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), Ext) || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		slug := strings.TrimSuffix(entry.Name(), Ext)
		rule, readErr := s.read(slug)
		if readErr != nil {
			continue
		}
		out = append(out, rule)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Created.Equal(out[j].Created) {
			return out[i].Created.Before(out[j].Created)
		}
		return out[i].Slug < out[j].Slug
	})
	return out, nil
}

// Get reads one rule by slug.
func (s *Store) Get(_ context.Context, slug string) (entities.Automation, error) {
	return s.read(slug)
}

// Save writes one rule's DEFINITION. It is a read-modify-write under the slug's lock: the run block
// and the creation instant of an existing record are preserved, so a save from the editor cannot
// clobber a run the scheduler just recorded.
func (s *Store) Save(_ context.Context, rule entities.Automation) error {
	if strings.TrimSpace(rule.Slug) == "" {
		return fmt.Errorf("automations: slug is required")
	}
	unlock := s.lock(rule.Slug)
	defer unlock()
	if existing, err := s.read(rule.Slug); err == nil {
		if rule.Created.IsZero() {
			rule.Created = existing.Created
		}
		rule.LastDueAt = existing.LastDueAt
		rule.LastRunAt = existing.LastRunAt
		rule.LastRunID = existing.LastRunID
		rule.LastStatus = existing.LastStatus
		rule.LastError = existing.LastError
		rule.LastOKAt = existing.LastOKAt
	}
	return s.write(rule)
}

// Delete removes one rule. The answers it produced stay: they name the slug and fall back to it
// when the rule is gone.
func (s *Store) Delete(_ context.Context, slug string) error {
	unlock := s.lock(slug)
	defer unlock()
	if err := os.Remove(s.Path(slug)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("automations: delete: %w", err)
	}
	return nil
}

// RecordRun rewrites the run block only, preserving the definition.
func (s *Store) RecordRun(_ context.Context, slug string, state interfaces.AutomationRunState) error {
	unlock := s.lock(slug)
	defer unlock()
	rule, err := s.read(slug)
	if err != nil {
		return err
	}
	rule.LastDueAt = state.LastDueAt
	rule.LastRunAt = state.LastRunAt
	rule.LastRunID = state.LastRunID
	rule.LastStatus = state.LastStatus
	rule.LastError = state.LastError
	rule.LastOKAt = state.LastOKAt
	return s.write(rule)
}

func (s *Store) read(slug string) (entities.Automation, error) {
	b, err := os.ReadFile(s.Path(slug))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return entities.Automation{}, types.New("not_found", "the automation does not exist", types.ErrNotFound)
		}
		return entities.Automation{}, fmt.Errorf("automations: read %s: %w", slug, err)
	}
	return decode(slug, b)
}

func (s *Store) write(rule entities.Automation) error {
	if err := os.MkdirAll(s.root, 0o755); err != nil {
		return fmt.Errorf("automations: mkdir: %w", err)
	}
	b, err := encode(rule)
	if err != nil {
		return err
	}
	dst := s.Path(rule.Slug)
	tmp, err := os.CreateTemp(s.root, "."+rule.Slug+"-*.tmp")
	if err != nil {
		return fmt.Errorf("automations: temp: %w", err)
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }() //nolint:errcheck // a trash move is best effort; a missing file is the goal
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close() //nolint:errcheck // a close or an unlock has nothing left to report
		return fmt.Errorf("automations: write: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("automations: close: %w", err)
	}
	if err := os.Rename(name, dst); err != nil {
		return fmt.Errorf("automations: rename: %w", err)
	}
	return nil
}

// lock serialises the read-modify-write of one rule.
func (s *Store) lock(slug string) func() {
	s.mu.Lock()
	if s.locks == nil {
		s.locks = make(map[string]*sync.Mutex)
	}
	l, ok := s.locks[slug]
	if !ok {
		l = &sync.Mutex{}
		s.locks[slug] = l
	}
	s.mu.Unlock()
	l.Lock()
	return l.Unlock
}

type scheduleFM struct {
	Kind    string `yaml:"kind"`
	Time    string `yaml:"time"`
	Weekday int    `yaml:"weekday,omitempty"`
	Day     int    `yaml:"day,omitempty"`
}

type frontmatter struct {
	Kind     string     `yaml:"kind"`
	Slug     string     `yaml:"slug"`
	Name     string     `yaml:"name"`
	Question string     `yaml:"question"`
	Source   string     `yaml:"source,omitempty"`
	Schedule scheduleFM `yaml:"schedule"`
	Zone     string     `yaml:"zone"`
	Enabled  bool       `yaml:"enabled"`
	Created  string     `yaml:"created,omitempty"`
	Updated  string     `yaml:"updated,omitempty"`

	// The scheduler's run block.
	LastDueAt  string `yaml:"last_due_at,omitempty"`
	LastRunAt  string `yaml:"last_run_at,omitempty"`
	LastRunID  string `yaml:"last_run_id,omitempty"`
	LastStatus string `yaml:"last_status,omitempty"`
	LastError  string `yaml:"last_error,omitempty"`
	LastOKAt   string `yaml:"last_ok_at,omitempty"`
}

func encode(rule entities.Automation) ([]byte, error) {
	fm := frontmatter{
		Kind: "automation", Slug: rule.Slug, Name: rule.Name, Question: rule.Question,
		Source: rule.Source,
		Schedule: scheduleFM{
			Kind: rule.Schedule.Kind, Time: rule.Schedule.Time,
			Weekday: rule.Schedule.Weekday, Day: rule.Schedule.Day,
		},
		Zone: rule.Zone, Enabled: rule.Enabled,
		LastRunID: rule.LastRunID, LastStatus: string(rule.LastStatus), LastError: rule.LastError,
	}
	if !rule.Created.IsZero() {
		fm.Created = rule.Created.UTC().Format(time.RFC3339)
	}
	if !rule.Updated.IsZero() {
		fm.Updated = rule.Updated.UTC().Format(time.RFC3339)
	}
	if !rule.LastDueAt.IsZero() {
		fm.LastDueAt = rule.LastDueAt.UTC().Format(time.RFC3339)
	}
	if !rule.LastRunAt.IsZero() {
		fm.LastRunAt = rule.LastRunAt.UTC().Format(time.RFC3339)
	}
	if !rule.LastOKAt.IsZero() {
		fm.LastOKAt = rule.LastOKAt.UTC().Format(time.RFC3339)
	}
	var b strings.Builder
	b.WriteString("---\n")
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(fm); err != nil {
		_ = enc.Close() //nolint:errcheck // a close or an unlock has nothing left to report
		return nil, fmt.Errorf("automations: encode: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("automations: close: %w", err)
	}
	b.WriteString("---\n")
	return []byte(b.String()), nil
}

func decode(slug string, data []byte) (entities.Automation, error) {
	text := strings.TrimPrefix(string(data), "---\n")
	before, _, ok := strings.Cut(text, "\n---")
	if !ok {
		return entities.Automation{}, fmt.Errorf("automations: %s: unterminated frontmatter", slug)
	}
	var fm frontmatter
	if err := yaml.Unmarshal([]byte(before), &fm); err != nil {
		return entities.Automation{}, fmt.Errorf("automations: %s: %w", slug, err)
	}
	if fm.Slug == "" {
		fm.Slug = slug
	}
	rule := entities.Automation{
		Slug: fm.Slug, Name: strings.TrimSpace(fm.Name), Question: strings.TrimSpace(fm.Question),
		Source: fm.Source,
		Schedule: entities.AutomationSchedule{
			Kind: fm.Schedule.Kind, Time: fm.Schedule.Time,
			Weekday: fm.Schedule.Weekday, Day: fm.Schedule.Day,
		},
		Zone: fm.Zone, Enabled: fm.Enabled,
		LastRunID: fm.LastRunID, LastStatus: entities.AutomationRunStatus(fm.LastStatus),
		LastError: fm.LastError,
	}
	if rule.Name == "" {
		rule.Name = rule.Slug
	}
	rule.Created = parseTime(fm.Created)
	rule.Updated = parseTime(fm.Updated)
	rule.LastDueAt = parseTime(fm.LastDueAt)
	rule.LastRunAt = parseTime(fm.LastRunAt)
	rule.LastOKAt = parseTime(fm.LastOKAt)
	return rule, nil
}

// parseTime reads a frontmatter timestamp. An empty or malformed value is the zero time: the record
// is still readable.
func parseTime(v string) time.Time {
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}
