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

// TestListRecentSourcesSeparatesContentFromNavigation: a digest lists what has content (a document,
// a page, a snapshot) and only COUNTS what is navigation (a bookmark, a sitemap, a feed). A window
// that returned the containers would spend its eight slots on lists of other sources.
func TestListRecentSourcesSeparatesContentFromNavigation(t *testing.T) {
	ctx := context.Background()
	db, err := persistence.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err = persistence.Migrate(db); err != nil {
		t.Fatal(err)
	}
	repo := NewSourceRepository(db)
	now := time.UnixMilli(1_700_000_000_000).UTC()

	mk := func(hash string, at time.Time, s entities.Source) {
		t.Helper()
		s.ID = ulid.Make()
		s.Hash = hash
		s.Kind = entities.SourceKindURL
		s.Ext = ".md"
		s.Path = hash + ".md"
		s.Title = hash[:4]
		s.TreeState = entities.TreeNone
		s.ImportedAt = at
		s.Meta = "{}"
		if uErr := repo.UpsertSource(ctx, s); uErr != nil {
			t.Fatalf("source %s: %v", hash[:4], uErr)
		}
	}

	newest := strings.Repeat("a1", 32)
	second := strings.Repeat("b2", 32)
	old := strings.Repeat("c3", 32)
	bookmark := strings.Repeat("d4", 32)
	sitemap := strings.Repeat("e5", 32)
	feed := strings.Repeat("f6", 32)

	mk(newest, now.Add(-time.Hour), entities.Source{})
	mk(second, now.Add(-5*time.Hour), entities.Source{})
	mk(old, now.Add(-48*time.Hour), entities.Source{})
	mk(bookmark, now.Add(-2*time.Hour), entities.Source{Bookmark: true})
	mk(sitemap, now.Add(-3*time.Hour), entities.Source{Sitemap: true})
	mk(feed, now.Add(-4*time.Hour), entities.Source{RSS: true})

	recent, err := repo.ListRecentSources(ctx, entities.SourceActivityAdded, now.Add(-24*time.Hour), time.Time{}, 8, 0)
	if err != nil {
		t.Fatalf("recent: %v", err)
	}
	if got := hashesOf(recent.Sources); len(got) != 2 || got[0] != newest || got[1] != second {
		t.Fatalf("sources = %v, want the two content sources newest first", got)
	}
	if recent.Total != 2 || recent.Bookmarks != 1 || recent.Containers != 2 {
		t.Fatalf("counts = total %d bookmarks %d containers %d, want 2/1/2",
			recent.Total, recent.Bookmarks, recent.Containers)
	}

	// No window means the newest sources of the whole vault, still content only.
	all, err := repo.ListRecentSources(ctx, entities.SourceActivityAdded, time.Time{}, time.Time{}, 8, 0)
	if err != nil {
		t.Fatalf("all: %v", err)
	}
	if all.Total != 3 || len(all.Sources) != 3 {
		t.Fatalf("all = %d sources (total %d), want the three content sources", len(all.Sources), all.Total)
	}
	if all.Sources[2].Hash != old {
		t.Fatalf("last source = %s, want the old one", all.Sources[2].Hash)
	}

	// The limit bounds the list, never the total: a digest says "8 of 30".
	limited, err := repo.ListRecentSources(ctx, entities.SourceActivityAdded, time.Time{}, time.Time{}, 1, 0)
	if err != nil {
		t.Fatalf("limited: %v", err)
	}
	if len(limited.Sources) != 1 || limited.Total != 3 {
		t.Fatalf("limited = %d sources (total %d), want 1 of 3", len(limited.Sources), limited.Total)
	}

	// The second page continues after the first and still reports the window's total.
	pageTwo, err := repo.ListRecentSources(ctx, entities.SourceActivityAdded, time.Time{}, time.Time{}, 2, 2)
	if err != nil {
		t.Fatalf("page two: %v", err)
	}
	if len(pageTwo.Sources) != 1 || pageTwo.Sources[0].Hash != old || pageTwo.Total != 3 {
		t.Fatalf("page two = %v (total %d), want the old source and total 3", hashesOf(pageTwo.Sources), pageTwo.Total)
	}
}

// TestListRecentSourcesActivityWindows: one window bounds one timestamp. An arrival inside the
// window is new even when its page also changed, so the two halves are disjoint and add to the
// total; only a URL page can be updated, and `until` is exclusive.
func TestListRecentSourcesActivityWindows(t *testing.T) {
	ctx := context.Background()
	db, err := persistence.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err = persistence.Migrate(db); err != nil {
		t.Fatal(err)
	}
	repo := NewSourceRepository(db)
	base := time.UnixMilli(1_700_000_000_000).UTC()

	mk := func(hash string, at time.Time, s entities.Source) {
		t.Helper()
		s.ID = ulid.Make()
		s.Hash = hash
		if s.Kind == "" {
			s.Kind = entities.SourceKindURL
		}
		s.Ext = ".md"
		s.Path = hash + ".md"
		s.Title = hash[:4]
		s.TreeState = entities.TreeNone
		s.ImportedAt = at
		s.Meta = "{}"
		if uErr := repo.UpsertSource(ctx, s); uErr != nil {
			t.Fatalf("source %s: %v", hash[:4], uErr)
		}
	}
	change := func(hash string, at time.Time) {
		t.Helper()
		if cErr := repo.SetSourceURLChanged(ctx, hash, at); cErr != nil {
			t.Fatalf("change %s: %v", hash[:4], cErr)
		}
	}

	arrived := strings.Repeat("a1", 32)
	updated := strings.Repeat("b2", 32)
	arrivedAndChanged := strings.Repeat("c3", 32)
	changedOutside := strings.Repeat("d4", 32)
	bookmark := strings.Repeat("e5", 32)
	sitemap := strings.Repeat("f6", 32)
	nonURL := strings.Repeat("17", 32)
	atUntil := strings.Repeat("28", 32)

	mk(arrived, base.Add(-2*time.Hour), entities.Source{})
	mk(updated, base.Add(-72*time.Hour), entities.Source{})
	mk(arrivedAndChanged, base.Add(-2*time.Hour), entities.Source{})
	mk(changedOutside, base.Add(-72*time.Hour), entities.Source{})
	mk(bookmark, base.Add(-72*time.Hour), entities.Source{Bookmark: true})
	mk(sitemap, base.Add(-72*time.Hour), entities.Source{Sitemap: true})
	mk(nonURL, base.Add(-3*time.Hour), entities.Source{Kind: entities.SourceKindMD, Ext: ".md"})
	mk(atUntil, base, entities.Source{})
	change(updated, base.Add(-time.Hour))
	change(arrivedAndChanged, base.Add(-time.Hour))
	change(changedOutside, base.Add(-72*time.Hour))
	change(bookmark, base.Add(-time.Hour))
	change(sitemap, base.Add(-time.Hour))

	since, until := base.Add(-24*time.Hour), base

	added, err := repo.ListRecentSources(ctx, entities.SourceActivityAdded, since, until, 20, 0)
	if err != nil {
		t.Fatalf("added: %v", err)
	}
	if got := hashesOf(added.Sources); len(got) != 3 {
		t.Fatalf("added = %v, want the three arrivals before until", got)
	}
	if added.Total != 3 || added.Added != 3 || added.Updated != 0 {
		t.Fatalf("added counts = total %d added %d updated %d, want 3/3/0",
			added.Total, added.Added, added.Updated)
	}
	for _, h := range hashesOf(added.Sources) {
		if h == atUntil {
			t.Fatal("until is not exclusive: a source at until was listed")
		}
	}

	upd, err := repo.ListRecentSources(ctx, entities.SourceActivityUpdated, since, until, 20, 0)
	if err != nil {
		t.Fatalf("updated: %v", err)
	}
	if got := hashesOf(upd.Sources); len(got) != 1 || got[0] != updated {
		t.Fatalf("updated = %v, want only the already-present changed source", got)
	}
	if upd.Total != 1 || upd.Added != 0 || upd.Updated != 1 {
		t.Fatalf("updated counts = total %d added %d updated %d, want 1/0/1",
			upd.Total, upd.Added, upd.Updated)
	}
	if upd.Bookmarks != 1 || upd.Containers != 1 {
		t.Fatalf("excluded = bookmarks %d containers %d, want 1/1", upd.Bookmarks, upd.Containers)
	}

	anyMode, err := repo.ListRecentSources(ctx, entities.SourceActivityAny, since, until, 20, 0)
	if err != nil {
		t.Fatalf("any: %v", err)
	}
	if anyMode.Total != 4 || anyMode.Added != 3 || anyMode.Updated != 1 {
		t.Fatalf("any counts = total %d added %d updated %d, want 4/3/1",
			anyMode.Total, anyMode.Added, anyMode.Updated)
	}
	if len(anyMode.Sources) != 4 {
		t.Fatalf("any = %v, want the four content sources", hashesOf(anyMode.Sources))
	}
	// The order follows the window's own instant: a page rewritten last hour belongs above a source
	// that merely arrived two hours ago.
	if first := anyMode.Sources[0].Hash; first != updated && first != arrivedAndChanged {
		t.Fatalf("any first = %s, want a freshly changed source", first)
	}

	// With no lower bound an updated window is the established "changed" filter: it includes a
	// source that both arrived and changed, because no arrival is "inside" a window with no start.
	windowless, err := repo.ListRecentSources(ctx, entities.SourceActivityUpdated, time.Time{}, time.Time{}, 20, 0)
	if err != nil {
		t.Fatalf("windowless updated: %v", err)
	}
	if windowless.Total != 3 {
		t.Fatalf("windowless updated total = %d, want the three content sources that changed", windowless.Total)
	}

	// An `any` without a lower bound has no already-present side: every row is an arrival, so the
	// two halves stay disjoint and add up to the total instead of double-counting a changed source.
	anyNoBounds, err := repo.ListRecentSources(ctx, entities.SourceActivityAny, time.Time{}, time.Time{}, 20, 0)
	if err != nil {
		t.Fatalf("any without bounds: %v", err)
	}
	if anyNoBounds.Total != 6 || anyNoBounds.Added != anyNoBounds.Total || anyNoBounds.Updated != 0 {
		t.Fatalf("any without bounds counts = total %d added %d updated %d, want 6/6/0",
			anyNoBounds.Total, anyNoBounds.Added, anyNoBounds.Updated)
	}
	if anyNoBounds.Added+anyNoBounds.Updated != anyNoBounds.Total {
		t.Fatalf("any without bounds halves do not add up: %d + %d != %d",
			anyNoBounds.Added, anyNoBounds.Updated, anyNoBounds.Total)
	}

	// The same holds when only `until` bounds the window: its lower end stays open, so its rows are
	// arrivals and nothing is counted as updated twice.
	anyUntil, err := repo.ListRecentSources(ctx, entities.SourceActivityAny, time.Time{}, base, 20, 0)
	if err != nil {
		t.Fatalf("any with until only: %v", err)
	}
	if anyUntil.Total != 5 || anyUntil.Added != anyUntil.Total || anyUntil.Updated != 0 {
		t.Fatalf("any with until only counts = total %d added %d updated %d, want 5/5/0",
			anyUntil.Total, anyUntil.Added, anyUntil.Updated)
	}
	if anyUntil.Added+anyUntil.Updated != anyUntil.Total {
		t.Fatalf("any with until only halves do not add up: %d + %d != %d",
			anyUntil.Added, anyUntil.Updated, anyUntil.Total)
	}
}
