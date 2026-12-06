package sourcemeta_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/TheFranconianCoder/thought-keeper/internal/infrastructure/sourcemeta"
)

// TestImportedAtIsARecord: the arrival lives in the .meta file, survives a later write and is read
// back by Records(), which is what a reindex uses to rebuild the index after a restore.
func TestImportedAtIsARecord(t *testing.T) {
	dir := t.TempDir()
	meta := sourcemeta.New(dir)
	tracker := sourcemeta.NewTracker(meta, nil, nil)
	ctx := context.Background()
	at := time.Date(2026, 11, 21, 16, 4, 50, 0, time.UTC)

	if err := tracker.SetImported(ctx, hash, at); err != nil {
		t.Fatalf("set imported: %v", err)
	}
	rec, err := meta.Read(hash)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if rec.ImportedAt != at.UnixMilli() {
		t.Fatalf("record imported_at = %d, want %d", rec.ImportedAt, at.UnixMilli())
	}

	// A later write must never move the arrival.
	if err := tracker.SetImported(ctx, hash, at.Add(24*time.Hour)); err != nil {
		t.Fatalf("second set imported: %v", err)
	}
	again, err := meta.Read(hash)
	if err != nil {
		t.Fatalf("read again: %v", err)
	}
	if again.ImportedAt != at.UnixMilli() {
		t.Fatalf("the arrival moved to %d", again.ImportedAt)
	}

	records, err := tracker.Records()
	if err != nil {
		t.Fatalf("records: %v", err)
	}
	if got := records[hash].ImportedAt; !got.Equal(at) {
		t.Fatalf("Records() arrival = %v, want %v", got, at)
	}

	raw, err := os.ReadFile(meta.Path(hash))
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if !strings.Contains(string(raw), `"imported_at":`) {
		t.Fatalf("the record does not carry imported_at: %s", raw)
	}
}
