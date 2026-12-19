package asks

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
)

func TestStoreWritesReadsListsAndTrashes(t *testing.T) {
	dir := t.TempDir()
	s := New(dir + "/asks")
	now := time.Now().UTC().Truncate(time.Second)
	a := entities.Ask{ID: ulid.Make(), Question: "What is caching?", Answer: "Caching stores a result.", Source: "7f3a1c0000000000000000000000000000000000000000000000000000000000", CreatedAt: now, UpdatedAt: now}
	if err := s.Write(context.Background(), a); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := s.Get(context.Background(), a.ID)
	if err != nil || got.Question != a.Question || got.Answer != a.Answer || got.Source != a.Source {
		t.Fatalf("get = %+v, %v", got, err)
	}
	list, err := s.List(context.Background(), 10, 0)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if err := s.Delete(context.Background(), a.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.Get(context.Background(), a.ID); err == nil {
		t.Fatal("deleted ask is still readable")
	}
}

func TestStoreNormalizesLegacyCitations(t *testing.T) {
	dir := t.TempDir()
	s := New(dir + "/asks")
	now := time.Now().UTC().Truncate(time.Second)
	a := entities.Ask{ID: ulid.Make(), Question: "q", Answer: "Prose [[claim:01J8ZC5V9P0R7T2QK4W6Y8B3ND|Claim text]].", CreatedAt: now, UpdatedAt: now}
	if err := s.Write(context.Background(), a); err != nil {
		t.Fatalf("write: %v", err)
	}
	n, err := s.Normalize(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("normalize = %d, %v", n, err)
	}
	got, err := s.Get(context.Background(), a.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if strings.Contains(got.Answer, "[[claim:") || !strings.Contains(got.Answer, "](#/claims/") {
		t.Fatalf("answer was not normalised: %q", got.Answer)
	}
}

// TestStoreRoundTripsTheAutomationBlock: an answer's provenance survives the file, name resolution
// is a read-time concern and never stored.
func TestStoreRoundTripsTheAutomationBlock(t *testing.T) {
	dir := t.TempDir()
	s := New(dir + "/asks")
	now := time.Now().UTC().Truncate(time.Second)
	from := now.Add(-24 * time.Hour)
	a := entities.Ask{
		ID: ulid.Make(), Question: "What is new?", Answer: "A lot.",
		Automation: &entities.AskAutomation{Slug: "morning-digest", From: from, To: now},
		CreatedAt:  now, UpdatedAt: now,
	}
	if err := s.Write(context.Background(), a); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := s.Get(context.Background(), a.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Automation == nil || got.Automation.Slug != "morning-digest" {
		t.Fatalf("automation = %+v, want the slug", got.Automation)
	}
	if !got.Automation.From.Equal(from) || !got.Automation.To.Equal(now) {
		t.Fatalf("window = %v..%v, want %v..%v", got.Automation.From, got.Automation.To, from, now)
	}
}

// TestUnreadRoundTripsAndAnAbsentKeyMeansRead: a new answer carries the unread flag in its record,
// while an older record without the key is read.
func TestUnreadRoundTripsAndAnAbsentKeyMeansRead(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s := New(dir)
	at := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	unread := entities.Ask{ID: ulid.Make(), Question: "q", Answer: "a", Unread: true, CreatedAt: at, UpdatedAt: at}
	if err := s.Write(ctx, unread); err != nil {
		t.Fatalf("write unread: %v", err)
	}
	got, err := s.Get(ctx, unread.ID)
	if err != nil || !got.Unread {
		t.Fatalf("unread flag = %v, %v, want true", got.Unread, err)
	}
	legacy := entities.Ask{ID: ulid.Make(), Question: "q", Answer: "a", CreatedAt: at, UpdatedAt: at}
	if err := s.Write(ctx, legacy); err != nil {
		t.Fatalf("write legacy: %v", err)
	}
	old, err := s.Get(ctx, legacy.ID)
	if err != nil || old.Unread {
		t.Fatalf("legacy unread = %v, %v, want false", old.Unread, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.md"), []byte("not a record"), 0o644); err != nil {
		t.Fatalf("write broken: %v", err)
	}
	list, err := s.List(ctx, 10, 0)
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %d, %v; one malformed file must not hide the rest", len(list), err)
	}
}

// TestMarkReadPreservesUpdatedAtIsIdempotentAndNeverRecreates: opening an answer clears only the
// flag, reports the change once, and a deleted ask stays deleted.
func TestMarkReadPreservesUpdatedAtIsIdempotentAndNeverRecreates(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	created := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	updated := created.Add(2 * time.Minute)
	a := entities.Ask{ID: ulid.Make(), Question: "q", Answer: "a", Unread: true, CreatedAt: created, UpdatedAt: updated}
	if err := s.Write(ctx, a); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, changed, err := s.MarkRead(ctx, a.ID)
	if err != nil || !changed {
		t.Fatalf("mark read = %v, %v, want a change", changed, err)
	}
	if got.Unread || !got.UpdatedAt.Equal(updated) {
		t.Fatalf("after mark = %+v, want read with preserved updated", got)
	}
	if _, changed, err := s.MarkRead(ctx, a.ID); err != nil || changed {
		t.Fatalf("second mark = %v, %v, want no change", changed, err)
	}
	read, err := s.Get(ctx, a.ID)
	if err != nil || read.Unread || !read.UpdatedAt.Equal(updated) {
		t.Fatalf("stored = %+v, %v", read, err)
	}
	if err := s.Delete(ctx, a.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, _, err := s.MarkRead(ctx, a.ID); err == nil {
		t.Fatal("MarkRead recreated a deleted ask")
	}
}

// TestSetTitlePreservesUpdatedAtAndIsIdempotent: a derived title is metadata, so it never moves
// the edit instant, and the first title wins.
func TestSetTitlePreservesUpdatedAtAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	created := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	updated := created.Add(2 * time.Minute)
	a := entities.Ask{ID: ulid.Make(), Question: "What is caching?", Answer: "A cached result.", CreatedAt: created, UpdatedAt: updated}
	if err := s.Write(ctx, a); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := s.SetTitle(ctx, a.ID, "Caching stores computed results")
	if err != nil {
		t.Fatalf("set title: %v", err)
	}
	if got.Title != "Caching stores computed results" || !got.UpdatedAt.Equal(updated) {
		t.Fatalf("after set = %+v", got)
	}
	again, err := s.SetTitle(ctx, a.ID, "Another title")
	if err != nil {
		t.Fatalf("second set: %v", err)
	}
	if again.Title != "Caching stores computed results" {
		t.Fatalf("second title = %q, want the first", again.Title)
	}
	read, err := s.Get(ctx, a.ID)
	if err != nil || read.Title != got.Title || !read.UpdatedAt.Equal(updated) {
		t.Fatalf("read = %+v, %v", read, err)
	}
}

// TestSetTitleDoesNotRecreateADeletedAsk: a title generated after a delete must not bring the
// record back.
func TestSetTitleDoesNotRecreateADeletedAsk(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	a := entities.Ask{ID: ulid.Make(), Question: "q", Answer: "a", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC()}
	if err := s.Write(ctx, a); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := s.Delete(ctx, a.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := s.SetTitle(ctx, a.ID, "Title"); err == nil {
		t.Fatal("SetTitle recreated a deleted ask")
	}
	if _, err := s.Get(ctx, a.ID); err == nil {
		t.Fatal("deleted ask is readable again")
	}
}
