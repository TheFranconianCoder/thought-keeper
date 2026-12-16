// Package reader persists the reader's Ask seen watermark in the vault: one record, not one per
// client. It holds the instant of the finished answers the Ask list has not been opened on yet.
//
// The file is app state, hidden with the rest of .thought-keeper/ and git-ignored: an acknowledgment
// rewrites it whenever a new answer arrived, and versioning that churn would bury the knowledge. It
// is NOT derived — reindex and rebuild-trees leave it alone, because no answer can tell when the
// reader last looked.
package reader

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"gopkg.in/yaml.v3"
)

// File is the record's name inside the reader-state directory.
const File = "seen.md"

// Store reads and writes the seen watermark of one vault.
type Store struct {
	root string
	mu   sync.Mutex
}

// New returns a store rooted at the vault's reader-state directory.
func New(root string) *Store { return &Store{root: root} }

// Path is the watermark record's absolute path.
func (s *Store) Path() string { return filepath.Join(s.root, File) }

type frontmatter struct {
	// AsksSeenAt is the answer batch's watermark: the instant opening the Ask list acknowledged.
	AsksSeenAt string `yaml:"asks_seen_at"`
}

// Read returns the Ask watermark. A malformed field is treated as absent: one damaged line of app
// state must not hide the vault, and the next acknowledgment rewrites it. Legacy keys such as
// sources_seen_at are ignored and disappear on the next write.
func (s *Store) Read(_ context.Context) (entities.ReaderState, error) {
	fm, err := s.readRecord()
	if err != nil {
		return entities.ReaderState{}, err
	}
	return entities.ReaderState{AsksSeenAt: parseInstant(fm.AsksSeenAt)}, nil
}

// readRecord returns the record as STORED.
func (s *Store) readRecord() (frontmatter, error) {
	var fm frontmatter
	b, err := os.ReadFile(s.Path())
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fm, nil
		}
		return fm, fmt.Errorf("reader: read seen watermark: %w", err)
	}
	text := strings.TrimPrefix(string(b), "---\n")
	before, _, ok := strings.Cut(text, "\n---")
	if !ok {
		return fm, nil
	}
	if err := yaml.Unmarshal([]byte(before), &fm); err != nil {
		//nolint:nilerr // a damaged record is a vault no client has acknowledged yet, not a failure
		return frontmatter{}, nil
	}
	return fm, nil
}

// WriteAsksSeen stores the ANSWER watermark one acknowledgment settled, atomically (temp file →
// rename). Legacy source keys are dropped.
func (s *Store) WriteAsksSeen(_ context.Context, at time.Time) error {
	if at.IsZero() {
		return fmt.Errorf("reader: a seen watermark needs an instant")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	fm := frontmatter{AsksSeenAt: instant(at)}
	return s.write(fm)
}

func (s *Store) write(fm frontmatter) error {
	if err := os.MkdirAll(s.root, 0o755); err != nil {
		return fmt.Errorf("reader: mkdir: %w", err)
	}
	b := encode(fm)
	tmp, err := os.CreateTemp(s.root, ".seen-*.tmp")
	if err != nil {
		return fmt.Errorf("reader: temp: %w", err)
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }() //nolint:errcheck // a trash move is best effort; a missing file is the goal
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close() //nolint:errcheck // a close or an unlock has nothing left to report
		return fmt.Errorf("reader: write: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("reader: close: %w", err)
	}
	if err := os.Rename(name, s.Path()); err != nil {
		return fmt.Errorf("reader: rename: %w", err)
	}
	return nil
}

func parseInstant(raw string) time.Time {
	at, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil || at.IsZero() {
		return time.Time{}
	}
	return at.UTC()
}

func instant(at time.Time) string { return at.UTC().Format(time.RFC3339Nano) }

func encode(fm frontmatter) []byte {
	var b strings.Builder
	b.WriteString("---\n")
	if fm.AsksSeenAt != "" {
		b.WriteString("asks_seen_at: " + fm.AsksSeenAt + "\n")
	}
	b.WriteString("---\n")
	return []byte(b.String())
}
