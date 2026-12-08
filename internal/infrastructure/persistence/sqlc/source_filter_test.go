package sqlc

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/infrastructure/persistence"
)

// TestSourceListWindowFiltersTheCount: the Sources lens asks for a WINDOW, but the count it gets
// back is the count of the FILTERED list. A filter must therefore be part of both statements, not
// applied to a page after the fact.
func TestSourceListWindowFiltersTheCount(t *testing.T) {
	ctx := context.Background()
	db, err := persistence.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := persistence.Migrate(db); err != nil {
		t.Fatal(err)
	}
	repo := NewSourceRepository(db)
	now := time.UnixMilli(1_700_000_000_000).UTC()
	insert := func(hash, kind, title, meta string) {
		t.Helper()
		if err := repo.UpsertSource(ctx, entities.Source{
			ID: ulid.Make(), Hash: hash, Kind: entities.SourceKind(kind), Ext: "." + kind,
			Path: hash + "." + kind, Title: title, Bytes: 1, TreeState: entities.TreeNone,
			ImportedAt: now, Meta: meta,
		}); err != nil {
			t.Fatalf("source %s: %v", title, err)
		}
	}

	hashRust := strings.Repeat("11", 32)
	hashGo := strings.Repeat("22", 32)
	hashPDF := strings.Repeat("33", 32)
	hashAttached := strings.Repeat("44", 32)
	hashBookmark := strings.Repeat("55", 32)
	hashFailed := strings.Repeat("66", 32)
	insert(hashRust, "md", "Rust ownership", `{"language":"en"}`)
	insert(hashGo, "md", "Go interfaces", `{"language":"en"}`)
	insert(hashPDF, "pdf", "Rust in practice", `{"language":"en"}`)
	insert(hashAttached, "url", "A walled page", `{"url":"https://example.com","attached":true}`)
	insert(hashFailed, "md", "A failed capture", `{"language":"en"}`)
	// A bookmark is captured but never outlined/distilled; the failed source records a red light.
	if err := repo.UpsertSource(ctx, entities.Source{
		ID: ulid.Make(), Hash: hashBookmark, Kind: entities.SourceKindURL, Ext: ".url",
		Path: hashBookmark + ".url", Title: "A saved link", Bytes: 1, TreeState: entities.TreeNone,
		Bookmark: true, ImportedAt: now, Meta: `{"url":"https://example.org"}`,
	}); err != nil {
		t.Fatalf("bookmark: %v", err)
	}
	if err := repo.SetSourceAutoTags(ctx, hashBookmark, []string{"reading"}, now); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetSourceSteps(ctx, hashFailed, entities.StepSet{
		entities.StepCapture: {State: entities.StepFailed, Error: "endpoint timeout"},
	}); err != nil {
		t.Fatalf("failed steps: %v", err)
	}

	if err := repo.SetSourceTags(ctx, hashRust, []string{"rust", "systems"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SetSourceTags(ctx, hashGo, []string{"go"}); err != nil {
		t.Fatal(err)
	}

	check := func(name string, filter entities.SourceFilter, want int) {
		t.Helper()
		rows, err := repo.ListSources(ctx, filter, 100, 0)
		if err != nil {
			t.Fatalf("%s: list: %v", name, err)
		}
		if len(rows) != want {
			t.Errorf("%s: rows = %d, want %d", name, len(rows), want)
		}
		n, err := repo.CountSources(ctx, filter)
		if err != nil {
			t.Fatalf("%s: count: %v", name, err)
		}
		if n != want {
			t.Errorf("%s: count = %d, want %d", name, n, want)
		}
	}

	check("all", entities.SourceFilter{}, 6)
	check("kind", entities.SourceFilter{Kind: "pdf"}, 1)
	check("query title", entities.SourceFilter{Query: "rust"}, 2)
	check("query tag", entities.SourceFilter{Query: "systems"}, 1)
	check("tag", entities.SourceFilter{Tag: "go"}, 1)
	check("attached", entities.SourceFilter{AttachedOnly: true}, 1)
	check("bookmarks", entities.SourceFilter{BookmarksOnly: true}, 1)
	check("failed", entities.SourceFilter{FailedOnly: true}, 1)
	check("bookmark + query", entities.SourceFilter{BookmarksOnly: true, Query: "saved"}, 1)
	check("no match", entities.SourceFilter{Query: "no-such-source"}, 0)

	// The arrival window is part of the FILTER, in both the list and the count. An older source is
	// added after the checks above so the "all" count stays the baseline.
	hashOld := strings.Repeat("77", 32)
	if err := repo.UpsertSource(ctx, entities.Source{
		ID: ulid.Make(), Hash: hashOld, Kind: entities.SourceKindMD, Ext: ".md",
		Path: hashOld + ".md", Title: "An older source", Bytes: 1, TreeState: entities.TreeNone,
		ImportedAt: now.Add(-48 * time.Hour), Meta: `{"language":"en"}`,
	}); err != nil {
		t.Fatalf("old source: %v", err)
	}
	check("since 24h", entities.SourceFilter{Since: now.Add(-24 * time.Hour)}, 6)
	check("since 48h", entities.SourceFilter{Since: now.Add(-48 * time.Hour)}, 7)
	check("until 24h", entities.SourceFilter{Until: now.Add(-24 * time.Hour)}, 1)

	// A page's count is the filtered total even when only one row was asked for.
	list, err := repo.ListSources(ctx, entities.SourceFilter{Query: "rust"}, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("window = %d rows, want 1", len(list))
	}
	if n, err := repo.CountSources(ctx, entities.SourceFilter{Query: "rust"}); err != nil || n != 2 {
		t.Fatalf("filtered total = %d (%v), want 2", n, err)
	}

	attached, err := repo.CountAttachedSources(ctx)
	if err != nil || attached != 1 {
		t.Fatalf("attached = %d (%v), want 1", attached, err)
	}
}

// TestSourceListRoots: roots=1 asks for the sources nothing declared. A page a sitemap declared is a
// child of that addition, not an addition of its own — otherwise one crawl floods a list. The queue
// applies the same filter, so the two statements cannot disagree.
func TestSourceListRoots(t *testing.T) {
	ctx := context.Background()
	db, err := persistence.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := persistence.Migrate(db); err != nil {
		t.Fatal(err)
	}
	repo := NewSourceRepository(db)
	now := time.UnixMilli(1_700_000_000_000).UTC()
	insert := func(hash, title, meta string) {
		t.Helper()
		if err := repo.UpsertSource(ctx, entities.Source{
			ID: ulid.Make(), Hash: hash, Kind: entities.SourceKindURL, Ext: ".url",
			Path: hash + ".url", Title: title, Bytes: 1, TreeState: entities.TreeNone,
			ImportedAt: now, Meta: meta,
		}); err != nil {
			t.Fatalf("source %s: %v", title, err)
		}
	}

	sitemap := strings.Repeat("a1", 32)
	child := strings.Repeat("a2", 32)
	hand := strings.Repeat("a3", 32)
	insert(sitemap, "A sitemap", `{"url":"https://example.com","sitemap":true}`)
	insert(child, "A declared page", `{"url":"https://example.com/a","parent_hash":"`+sitemap+`"}`)
	insert(hand, "A dropped note", `{"url":"https://example.org"}`)
	// The queue filters identically: a child in the queue is still not an arrival.
	if err := repo.SetSourceReadLater(ctx, child, now, time.Time{}, true, nil); err != nil {
		t.Fatal(err)
	}

	check := func(name string, filter entities.SourceFilter, want int) {
		t.Helper()
		rows, err := repo.ListSources(ctx, filter, 100, 0)
		if err != nil {
			t.Fatalf("%s: list: %v", name, err)
		}
		if len(rows) != want {
			t.Errorf("%s: rows = %d, want %d", name, len(rows), want)
		}
		n, err := repo.CountSources(ctx, filter)
		if err != nil {
			t.Fatalf("%s: count: %v", name, err)
		}
		if n != want {
			t.Errorf("%s: count = %d, want %d", name, n, want)
		}
	}

	check("all", entities.SourceFilter{}, 3)
	check("roots", entities.SourceFilter{RootsOnly: true}, 2)
	check("roots in the queue", entities.SourceFilter{RootsOnly: true, ReadLaterOnly: true}, 0)
	check("child in the queue", entities.SourceFilter{ReadLaterOnly: true}, 1)
}

// TestSourceActivityWindows: the Start statistic's two halves are separate filters, in both the
// list and the count. "Arrived" is strictly later than the watermark, and "changed" is a source
// that already existed whose content changed after it — a source that also just arrived is new,
// never updated, and the instant of the last visit itself belongs to neither half.
func TestSourceActivityWindows(t *testing.T) {
	ctx := context.Background()
	db, err := persistence.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := persistence.Migrate(db); err != nil {
		t.Fatal(err)
	}
	repo := NewSourceRepository(db)
	base := time.UnixMilli(1_700_000_000_000).UTC()
	insert := func(hash, title string, arrived time.Time) {
		t.Helper()
		if err := repo.UpsertSource(ctx, entities.Source{
			ID: ulid.Make(), Hash: hash, Kind: entities.SourceKindURL, Ext: ".url",
			Path: hash + ".url", Title: title, Bytes: 1, TreeState: entities.TreeNone,
			ImportedAt: arrived, Meta: `{"url":"https://example.com"}`,
		}); err != nil {
			t.Fatalf("source %s: %v", title, err)
		}
	}

	hashOld := strings.Repeat("a1", 32)
	hashBoundary := strings.Repeat("a2", 32)
	hashNew := strings.Repeat("a3", 32)
	hashChanged := strings.Repeat("a4", 32)
	hashChangedNew := strings.Repeat("a5", 32)
	hashChangedBoundary := strings.Repeat("a6", 32)
	insert(hashOld, "old", base.Add(-72*time.Hour))
	insert(hashBoundary, "at the baseline", base)
	insert(hashNew, "new", base.Add(time.Hour))
	insert(hashChanged, "changed later", base.Add(-72*time.Hour))
	insert(hashChangedNew, "arrived and changed", base.Add(time.Hour))
	insert(hashChangedBoundary, "changed at the baseline", base.Add(-72*time.Hour))
	for hash, changed := range map[string]time.Time{
		hashChanged:         base.Add(time.Hour),
		hashChangedNew:      base.Add(time.Hour),
		hashChangedBoundary: base,
	} {
		if err := repo.SetSourceURLChanged(ctx, hash, changed); err != nil {
			t.Fatalf("changed %s: %v", hash, err)
		}
	}

	check := func(name string, filter entities.SourceFilter, want int) {
		t.Helper()
		rows, err := repo.ListSources(ctx, filter, 100, 0)
		if err != nil {
			t.Fatalf("%s: list: %v", name, err)
		}
		if len(rows) != want {
			t.Errorf("%s: rows = %d, want %d", name, len(rows), want)
		}
		n, err := repo.CountSources(ctx, filter)
		if err != nil {
			t.Fatalf("%s: count: %v", name, err)
		}
		if n != want {
			t.Errorf("%s: count = %d, want %d", name, n, want)
		}
	}

	check("arrived since", entities.SourceFilter{ArrivedSince: base}, 2)
	check("changed since", entities.SourceFilter{ChangedSince: base}, 1)
	check("arrived since later", entities.SourceFilter{ArrivedSince: base.Add(2 * time.Hour)}, 0)
	check("changed since later", entities.SourceFilter{ChangedSince: base.Add(2 * time.Hour)}, 0)
	check("no window", entities.SourceFilter{}, 6)
}

// TestSourceListActivityWindows: the Sources list and its count use one window over one timestamp.
// `updated` keeps sources whose stored body changed inside the window and did not also arrive there;
// `any` unions the two without overlap; `until` stays exclusive.
func TestSourceListActivityWindows(t *testing.T) {
	ctx := context.Background()
	db, err := persistence.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := persistence.Migrate(db); err != nil {
		t.Fatal(err)
	}
	repo := NewSourceRepository(db)
	base := time.UnixMilli(1_700_000_000_000).UTC()
	insert := func(hash, title string, arrived time.Time) {
		t.Helper()
		if err := repo.UpsertSource(ctx, entities.Source{
			ID: ulid.Make(), Hash: hash, Kind: entities.SourceKindURL, Ext: ".url",
			Path: hash + ".url", Title: title, Bytes: 1, TreeState: entities.TreeNone,
			ImportedAt: arrived, Meta: `{"url":"https://example.com"}`,
		}); err != nil {
			t.Fatalf("source %s: %v", title, err)
		}
	}
	hashOldChanged := strings.Repeat("b1", 32)
	hashNewChanged := strings.Repeat("b2", 32)
	hashOld := strings.Repeat("b3", 32)
	hashAtUntil := strings.Repeat("b4", 32)
	hashNew := strings.Repeat("b5", 32)
	insert(hashOldChanged, "old but changed", base.Add(-72*time.Hour))
	insert(hashNewChanged, "arrived and changed", base.Add(-time.Hour))
	insert(hashOld, "old and unchanged", base.Add(-72*time.Hour))
	insert(hashAtUntil, "changed at until", base.Add(-72*time.Hour))
	insert(hashNew, "plain arrival", base.Add(-2*time.Hour))
	for hash, at := range map[string]time.Time{
		hashOldChanged: base.Add(-2 * time.Hour),
		hashNewChanged: base.Add(-30 * time.Minute),
		hashAtUntil:    base,
	} {
		if err := repo.SetSourceURLChanged(ctx, hash, at); err != nil {
			t.Fatalf("changed %s: %v", hash, err)
		}
	}

	check := func(name string, filter entities.SourceFilter, want int) {
		t.Helper()
		rows, err := repo.ListSources(ctx, filter, 100, 0)
		if err != nil {
			t.Fatalf("%s: list: %v", name, err)
		}
		if len(rows) != want {
			t.Errorf("%s: rows = %d, want %d", name, len(rows), want)
		}
		n, err := repo.CountSources(ctx, filter)
		if err != nil {
			t.Fatalf("%s: count: %v", name, err)
		}
		if n != want {
			t.Errorf("%s: count = %d, want %d", name, n, want)
		}
	}

	since, until := base.Add(-24*time.Hour), base
	check("added", entities.SourceFilter{Activity: entities.SourceActivityAdded, Since: since, Until: until}, 2)
	check("updated", entities.SourceFilter{Activity: entities.SourceActivityUpdated, Since: since, Until: until}, 1)
	check("any", entities.SourceFilter{Activity: entities.SourceActivityAny, Since: since, Until: until}, 3)
	// The combination `updated` + `until`: the changed source at base-2h is before base-1h and stays,
	// the one changed at base-30m is inside and is excluded by `until`.
	check("updated until", entities.SourceFilter{
		Activity: entities.SourceActivityUpdated, Since: since, Until: base.Add(-time.Hour),
	}, 1)
	check("updated until too early", entities.SourceFilter{
		Activity: entities.SourceActivityUpdated, Since: since, Until: base.Add(-3 * time.Hour),
	}, 0)

	// The order follows the window's own instant: the freshly changed page leads `any`.
	rows, err := repo.ListSources(ctx, entities.SourceFilter{
		Activity: entities.SourceActivityAny, Since: since, Until: until,
	}, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) == 0 || rows[0].Hash != hashNewChanged {
		t.Fatalf("any first = %v, want the most recently changed source", func() string {
			if len(rows) == 0 {
				return "none"
			}
			return rows[0].Hash
		}())
	}
}
