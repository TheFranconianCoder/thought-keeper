package reader

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// stored reports whether the record carries a top-level key. It reads the file, not the store, so a
// write the reader never asked for is visible.
func stored(t *testing.T, store *Store, key string) bool {
	t.Helper()
	raw, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		if strings.HasPrefix(line, key+":") {
			return true
		}
	}
	return false
}

// writeRecord puts a raw record on disk, as an older version of the app left it.
func writeRecord(t *testing.T, store *Store, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(store.Path()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path(), []byte("---\n"+body+"---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestStoreRoundTripsTheWatermark keeps the Ask instant and only writes its key.
func TestStoreRoundTripsTheWatermark(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "reader")
	store := New(dir)
	seen := time.Date(2026, 11, 8, 9, 0, 0, 456_000_000, time.UTC)

	if err := store.WriteAsksSeen(context.Background(), seen); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, File)); statErr != nil {
		t.Fatalf("record not written: %v", statErr)
	}
	got, err := store.Read(context.Background())
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !got.AsksSeenAt.Equal(seen) {
		t.Fatalf("read = %v, want %v", got.AsksSeenAt, seen)
	}
	if !stored(t, store, "asks_seen_at") {
		t.Fatal("the record does not carry the watermark")
	}
}

// TestStoreReadsARecordFromTheSplitEra: a record that still holds both watermarks answers with the
// Ask one and ignores the retired source batch.
func TestStoreReadsARecordFromTheSplitEra(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "reader"))
	asks := time.Date(2026, 11, 8, 9, 0, 0, 0, time.UTC)
	writeRecord(t, store, "start_seen_at: 2026-11-09T10:00:00Z\nsources_seen_at: 2026-11-07T08:00:00Z\n"+
		"asks_seen_at: "+asks.Format(time.RFC3339Nano)+"\n")

	got, err := store.Read(context.Background())
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !got.AsksSeenAt.Equal(asks) {
		t.Fatalf("read = %v, want the ask watermark %v", got.AsksSeenAt, asks)
	}
}

// TestStoreIgnoresALegacySourceOnlyRecord: a record with only the retired source keys has no Ask
// baseline.
func TestStoreIgnoresALegacySourceOnlyRecord(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "reader"))
	writeRecord(t, store, "seen_at: 2026-11-07T08:00:00Z\nsources_seen_at: 2026-11-07T08:00:00Z\n")

	got, err := store.Read(context.Background())
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !got.AsksSeenAt.IsZero() {
		t.Fatalf("asks = %v, want zero", got.AsksSeenAt)
	}
}

// TestStoreDropsTheRetiredKeysOnWrite: one watermark, one key. The legacy lines must not outlive
// the acknowledgment that replaces them.
func TestStoreDropsTheRetiredKeysOnWrite(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "reader"))
	writeRecord(t, store, "seen_at: 2026-11-07T08:00:00Z\nstart_seen_at: 2026-11-09T10:00:00Z\n"+
		"sources_seen_at: 2026-11-07T08:00:00Z\n")

	seen := time.Date(2026, 11, 10, 11, 0, 0, 0, time.UTC)
	if err := store.WriteAsksSeen(context.Background(), seen); err != nil {
		t.Fatalf("write: %v", err)
	}
	for _, key := range []string{"seen_at", "start_seen_at", "sources_seen_at"} {
		if stored(t, store, key) {
			t.Fatalf("the retired key %s outlived the write", key)
		}
	}
	got, err := store.Read(context.Background())
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !got.AsksSeenAt.Equal(seen) {
		t.Fatalf("read = %v, want %v", got.AsksSeenAt, seen)
	}
}

// TestStoreTreatsAMissingRecordAsAFreshVault: no client has opened the vault yet, which is not an
// error and must not initialize a watermark by itself.
func TestStoreTreatsAMissingRecordAsAFreshVault(t *testing.T) {
	got, err := New(filepath.Join(t.TempDir(), "reader")).Read(context.Background())
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !got.AsksSeenAt.IsZero() {
		t.Fatalf("read = %v, want zero", got.AsksSeenAt)
	}
}

// TestStoreTreatsAMalformedRecordAsAbsent: one damaged line of app state must not hide the vault.
func TestStoreTreatsAMalformedRecordAsAbsent(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "reader"))
	writeRecord(t, store, "asks_seen_at: also-bad\nsources_seen_at: also-bad\n")

	got, err := store.Read(context.Background())
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !got.AsksSeenAt.IsZero() {
		t.Fatalf("read = %v, want zero", got.AsksSeenAt)
	}
}

// TestStoreRefusesAnEmptyWrite keeps an acknowledgment from inventing an instant.
func TestStoreRefusesAnEmptyWrite(t *testing.T) {
	store := New(filepath.Join(t.TempDir(), "reader"))
	if err := store.WriteAsksSeen(context.Background(), time.Time{}); err == nil {
		t.Fatal("write of an empty instant succeeded")
	}
}
