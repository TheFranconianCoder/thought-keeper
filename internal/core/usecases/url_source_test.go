package usecases_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/interfaces"
	"github.com/TheFranconianCoder/thought-keeper/internal/infrastructure/favicons"
	"github.com/TheFranconianCoder/thought-keeper/internal/infrastructure/objects"
)

type fakeFetcher struct {
	page interfaces.FetchedPage
	err  error
	// failIcon makes the ICON request fail while the page itself answers: the transient case that used
	// to lose a source's icon on every refresh of a changed page.
	failIcon bool
	// calls counts the page requests, so a test can prove a source was NOT fetched (an attached
	// snapshot).
	calls int
}

func (f *fakeFetcher) Fetch(_ context.Context, url string) (interfaces.FetchedPage, error) {
	if strings.HasSuffix(url, ".png") {
		if f.failIcon {
			return interfaces.FetchedPage{}, errors.New("icon not reachable")
		}
		return interfaces.FetchedPage{Status: 200, Body: []byte("PNGDATA"), ContentType: "image/png"}, nil
	}
	f.calls++
	return f.page, f.err
}

type fakeConverter struct {
	title         string
	markdown      string
	favicon       string
	publishedAt   time.Time
	publishedFrom string
}

func (f *fakeConverter) Convert(context.Context, []byte, string) (interfaces.ConvertedPage, error) {
	return interfaces.ConvertedPage{
		Title: f.title, Markdown: f.markdown, Favicon: f.favicon,
		PublishedAt: f.publishedAt, PublishedFrom: f.publishedFrom,
	}, nil
}

func TestAddURLStoresLocalSnapshot(t *testing.T) {
	ctx := context.Background()
	idx := newFakeIndex()
	uc := usecases.URLs{
		Fetch:   &fakeFetcher{page: interfaces.FetchedPage{Status: 200, Body: []byte("<html>…</html>")}},
		Convert: &fakeConverter{title: "The Page", markdown: "# Heading\n\nBody text."},
		Store:   objects.New(t.TempDir()),
		Index:   idx,
		Clock:   fixedClock{},
	}

	src, err := uc.Add(ctx, "https://example.com/article", false)
	if err != nil {
		t.Fatalf("add url: %v", err)
	}
	if src.Kind != "url" || src.URL != "https://example.com/article" {
		t.Errorf("unexpected source: %+v", src)
	}
	if src.URLStatus != 200 || src.URLChecked.IsZero() {
		t.Errorf("url state not recorded: status=%d checked=%v", src.URLStatus, src.URLChecked)
	}
	if src.Title != "The Page" {
		t.Errorf("title = %q", src.Title)
	}
}

func TestAddURLPersistsFaviconAndContentHashInTheRecord(t *testing.T) {
	ctx := context.Background()
	idx := newFakeIndex()
	store := objects.New(t.TempDir())
	icons := favicons.New(t.TempDir())
	steps := &fakeSteps{}
	uc := usecases.URLs{
		Fetch:   &fakeFetcher{page: interfaces.FetchedPage{Status: 200, Body: []byte("<html>…</html>")}},
		Convert: &fakeConverter{title: "The Page", markdown: strings.Repeat("body text ", 60), favicon: "/icon.png"},
		Store:   store, Index: idx, Favicons: icons, Steps: steps, Clock: fixedClock{},
	}
	src, err := uc.Add(ctx, "https://example.com/article", false)
	if err != nil {
		t.Fatalf("add url: %v", err)
	}
	id := steps.identities[src.Hash]
	if id.ContentHash == "" || id.FaviconHash == "" || id.FaviconExt == "" {
		t.Fatalf("identity lost the url metadata: %+v", id)
	}
}

func TestRefreshURLsDetectsChange(t *testing.T) {
	ctx := context.Background()
	idx := newFakeIndex()
	store := objects.New(t.TempDir())
	fetcher := &fakeFetcher{page: interfaces.FetchedPage{Status: 200, Body: []byte("x")}}
	// long enough to be an indexed document (not a bookmark)
	conv := &fakeConverter{title: "T", markdown: strings.Repeat("same text ", 60)}

	add := usecases.URLs{Fetch: fetcher, Convert: conv, Store: store, Index: idx, Clock: fixedClock{}}
	if _, err := add.Add(ctx, "https://example.com/x", false); err != nil {
		t.Fatalf("add: %v", err)
	}

	refresh := usecases.URLs{
		Atoms: nil, Fetch: fetcher, Convert: conv, Store: store, Index: idx, Clock: fixedClock{},
	}

	res, err := refresh.RefreshAll(ctx)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if res.Checked != 1 || res.Changed != 0 {
		t.Fatalf("unchanged refresh = %+v, want checked 1 changed 0", res)
	}
	if len(res.Resets) != 0 {
		t.Fatalf("an unchanged page asked for a derivation reset: %+v", res.Resets)
	}

	// A new TITLE is a CORRECTION, not a change: the refresh reports it, the body (and therefore the
	// outline, the claims and the change time) stays. The snapshot is retitled by the app's exclusive
	// retitle job, not by the shared-gate pass.
	beforeTitleChange := readSnapshot(t, store, entities.URLHash("https://example.com/x"), ".md")
	conv.title = "Another title"
	res, err = refresh.RefreshAll(ctx)
	if err != nil {
		t.Fatalf("refresh title-only: %v", err)
	}
	if res.Retitled != 1 || res.Changed != 0 || res.Material != 0 {
		t.Fatalf("a retitled page = %+v, want retitled 1, changed 0, material 0", res)
	}
	if len(res.TitleCorrections) != 1 || res.TitleCorrections[0].Title != "Another title" {
		t.Fatalf("the correction was not reported: %+v", res.TitleCorrections)
	}
	if len(res.Resets) != 0 {
		t.Fatalf("a title-only change asked for an outline rebuild: %+v", res.Resets)
	}
	if len(res.Sources) != 0 {
		t.Fatalf("a title-only change published the source as changed: %+v", res.Sources)
	}
	if after := readSnapshot(t, store, entities.URLHash("https://example.com/x"), ".md"); after != beforeTitleChange {
		t.Errorf("the shared-gate refresh rewrote the snapshot for a title-only change")
	}
	if idx.m[entities.URLHash("https://example.com/x")].Title != "T" {
		t.Errorf("the refresh applied the title itself; the app's retitle job owns it")
	}

	conv.markdown = strings.Repeat("same text ", 60) + " but the page changed"
	res, err = refresh.RefreshAll(ctx)
	if err != nil {
		t.Fatalf("refresh 2: %v", err)
	}
	if res.Changed != 1 || len(res.Sources) != 1 {
		t.Fatalf("changed refresh = %+v, want changed 1", res)
	}
	if len(res.Resets) != 1 || res.Resets[0].Hash != entities.URLHash("https://example.com/x") {
		t.Fatalf("a changed page did not report its derivation reset: %+v", res.Resets)
	}
	if !strings.Contains(res.Sources[0].Meta, "content_hash") {
		t.Errorf("new snapshot lacks content hash meta: %s", res.Sources[0].Meta)
	}
}

// A check is not a change. The first capture and every fetch that answers the same page leave the
// change time empty; only a snapshot whose readable content differs records one. The record and the
// index mirror must agree, because the Sources list orders and filters by that column.
func TestRefreshRecordsOnlyAnActualContentChange(t *testing.T) {
	ctx := context.Background()
	idx := newFakeIndex()
	steps := &fakeSteps{index: idx}
	store := objects.New(t.TempDir())
	fetcher := &fakeFetcher{page: interfaces.FetchedPage{Status: 200, Body: []byte("x")}}
	conv := &fakeConverter{title: "T", markdown: strings.Repeat("same text ", 60)}

	add := usecases.URLs{Fetch: fetcher, Convert: conv, Store: store, Index: idx, Steps: steps, Clock: fixedClock{}}
	if _, err := add.Add(ctx, "https://example.com/x", false); err != nil {
		t.Fatalf("add: %v", err)
	}
	hash := entities.URLHash("https://example.com/x")
	if !idx.m[hash].URLChanged.IsZero() || len(steps.changed) != 0 {
		t.Fatalf("first capture recorded an update: index=%v record=%v", idx.m[hash].URLChanged, steps.changed)
	}

	refresh := usecases.URLs{Fetch: fetcher, Convert: conv, Store: store, Index: idx, Steps: steps, Clock: fixedClock{}}
	if _, err := refresh.RefreshAll(ctx); err != nil {
		t.Fatalf("unchanged refresh: %v", err)
	}
	if !idx.m[hash].URLChanged.IsZero() || len(steps.changed) != 0 {
		t.Fatalf("an unchanged fetch recorded an update: index=%v record=%v", idx.m[hash].URLChanged, steps.changed)
	}

	conv.markdown = strings.Repeat("same text ", 60) + " but the page changed"
	if _, err := refresh.RefreshAll(ctx); err != nil {
		t.Fatalf("changed refresh: %v", err)
	}
	want := fixedClock{}.Now()
	if got := idx.m[hash].URLChanged; !got.Equal(want) {
		t.Errorf("index change time = %v, want %v", got, want)
	}
	if got := steps.changed[hash]; !got.Equal(want) {
		t.Errorf("record change time = %v, want %v", got, want)
	}
}

func TestRefreshClearsAWallAndReportsTheReset(t *testing.T) {
	ctx := context.Background()
	idx := newFakeIndex()
	store := objects.New(t.TempDir())
	raw := "https://example.com/walled"
	hash := entities.URLHash(raw)
	idx.m[hash] = entities.Source{
		ID: ulid.Make(), Hash: hash, Kind: entities.SourceKindURL, Ext: ".md",
		Path: "aa/bb/" + hash + ".md", URL: raw, Title: "Old", ImportedAt: fixedClock{}.Now(),
		Meta: `{"url":"` + raw + `","wall":"login_required","last_error":"login required"}`,
	}
	conv := &fakeConverter{title: "Readable", markdown: strings.Repeat("the article is available ", 20)}
	refresh := usecases.URLs{
		Fetch:   &fakeFetcher{page: interfaces.FetchedPage{Status: 200, Body: []byte("<html>article</html>")}},
		Convert: conv, Store: store, Index: idx, Steps: &fakeSteps{}, Clock: fixedClock{},
	}
	res, err := refresh.RefreshOne(ctx, hash)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if res.Blocked != 0 || res.Changed != 1 {
		t.Fatalf("refresh = %+v, want the wall cleared and a changed page", res)
	}
	if len(res.Resets) != 1 || res.Resets[0].Hash != hash {
		t.Fatalf("a cleared wall did not report its derivation reset: %+v", res.Resets)
	}
	if one := idx.m[hash]; one.Wall != "" || strings.Contains(one.Meta, `"wall"`) {
		t.Errorf("the wall survived a readable page: %+v", one)
	}
}

func TestAddURLStoresBookmarkForUnreadablePage(t *testing.T) {
	ctx := context.Background()
	idx := newFakeIndex()
	uc := usecases.URLs{
		Fetch:   &fakeFetcher{page: interfaces.FetchedPage{Status: 200, Body: []byte("<html>video</html>")}},
		Convert: &fakeConverter{title: "A Video", markdown: "Subscribe to the channel."},
		Store:   objects.New(t.TempDir()),
		Index:   idx,
		Clock:   fixedClock{},
	}

	// Too little text to index → a collected link.
	src, err := uc.Add(ctx, "https://video.example/watch?v=abc", false)
	if err != nil {
		t.Fatalf("add bookmark: %v", err)
	}
	if !src.Bookmark {
		t.Fatalf("short page should be a bookmark, got %+v", src)
	}
	if !strings.Contains(src.Meta, `"bookmark":true`) {
		t.Errorf("meta lacks the bookmark flag: %s", src.Meta)
	}

	// Forced bookmark wins even when the page has plenty of text.
	long := &usecases.URLs{
		Fetch:   &fakeFetcher{page: interfaces.FetchedPage{Status: 200, Body: []byte("x")}},
		Convert: &fakeConverter{title: "Article", markdown: strings.Repeat("word ", 200)},
		Store:   objects.New(t.TempDir()),
		Index:   newFakeIndex(),
		Clock:   fixedClock{},
	}
	forced, err := long.Add(ctx, "https://example.com/article", true)
	if err != nil {
		t.Fatalf("forced bookmark: %v", err)
	}
	if !forced.Bookmark {
		t.Errorf("forced bookmark was indexed instead: %+v", forced)
	}
	// …and without the flag the same page is an indexed document.
	indexed, err := long.Add(ctx, "https://example.com/article2", false)
	if err != nil {
		t.Fatalf("indexed add: %v", err)
	}
	if indexed.Bookmark {
		t.Errorf("long article should be indexed, not a bookmark: %+v", indexed)
	}
}

// TestAddingAURLTwiceRefreshesItInPlace: `capture.dedupe_by_url` asks for one source per URL. Adding
// a URL that is already in the vault — or adding it again after the page changed — must write through
// the source that is there, not file a second one beside it. A duplicate is not a cosmetic problem: a
// second snapshot means a second, from-scratch derivation of the same document.
func TestAddingAURLTwiceRefreshesItInPlace(t *testing.T) {
	ctx := context.Background()
	idx := newFakeIndex()
	store := objects.New(t.TempDir())
	fetcher := &fakeFetcher{page: interfaces.FetchedPage{Status: 200, Body: []byte("x")}}
	conv := &fakeConverter{title: "T", markdown: strings.Repeat("same text ", 60)}
	steps := &fakeSteps{index: idx}
	add := usecases.URLs{Fetch: fetcher, Convert: conv, Store: store, Index: idx, Steps: steps, Clock: fixedClock{}}

	first, err := add.Add(ctx, "https://example.com/x", false)
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	// The same URL again, unchanged: still one source, and no change time.
	if _, err := add.Add(ctx, "https://example.com/x", false); err != nil {
		t.Fatalf("re-add: %v", err)
	}
	if all := sourcesByURL(t, idx, "https://example.com/x"); len(all) != 1 {
		t.Fatalf("re-adding an unchanged URL filed %d sources, want 1", len(all))
	}
	if !idx.m[first.Hash].URLChanged.IsZero() {
		t.Fatalf("an unchanged re-add recorded an update: %v", idx.m[first.Hash].URLChanged)
	}
	// And again after the page changed: the same source, the same address, the new bytes — and the
	// change time, because re-adding is a refresh like any other.
	conv.markdown = strings.Repeat("same text ", 60) + " and now it changed"
	again, err := add.Add(ctx, "https://example.com/x", false)
	if err != nil {
		t.Fatalf("re-add changed: %v", err)
	}
	if got := idx.m[first.Hash].URLChanged; !got.Equal(fixedClock{}.Now()) {
		t.Errorf("re-adding a changed page recorded %v, want %v", got, fixedClock{}.Now())
	}
	all := sourcesByURL(t, idx, "https://example.com/x")
	if len(all) != 1 {
		t.Fatalf("re-adding a changed URL filed %d sources, want 1", len(all))
	}
	if again.Hash != first.Hash {
		t.Errorf("the address changed (%s → %s): a URL source keeps the one it was created with",
			first.Hash, again.Hash)
	}
	// The snapshot really is the new one.
	rc, err := store.Open(first.Hash, ".md")
	if err != nil {
		t.Fatalf("open snapshot: %v", err)
	}
	defer func() { _ = rc.Close() }()
	b, _ := io.ReadAll(rc)
	if !strings.Contains(string(b), "and now it changed") {
		t.Errorf("the snapshot was not refreshed in place: %s", b)
	}
}

func TestRefreshRepairsAMissingFaviconOnAnUnchangedPage(t *testing.T) {
	ctx := context.Background()
	idx := newFakeIndex()
	store := objects.New(t.TempDir())
	icons := favicons.New(t.TempDir())
	steps := &fakeSteps{}
	fetcher := &fakeFetcher{page: interfaces.FetchedPage{Status: 200, Body: []byte("x")}}
	conv := &fakeConverter{title: "T", markdown: strings.Repeat("same text ", 60), favicon: "/icon.png"}
	add := usecases.URLs{Fetch: fetcher, Convert: conv, Store: store, Index: idx, Favicons: icons, Steps: steps, Clock: fixedClock{}}
	src, err := add.Add(ctx, "https://example.com/repair", false)
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	// Simulate the old bug: the index/record carry no icon, but the content hash is still known.
	row := idx.m[src.Hash]
	row.Meta = `{"content_hash":"` + contentHashForTest("T", strings.Repeat("same text ", 60)) + `","url":"https://example.com/repair"}`
	idx.m[src.Hash] = row
	delete(steps.identities, src.Hash)

	refresh := usecases.URLs{Fetch: fetcher, Convert: conv, Store: store, Index: idx, Favicons: icons, Steps: steps, Clock: fixedClock{}}
	res, err := refresh.RefreshAll(ctx)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if res.Changed != 0 {
		t.Fatalf("unchanged page was reported changed: %+v", res)
	}
	got := idx.m[src.Hash]
	if !strings.Contains(got.Meta, `"favicon"`) {
		t.Fatalf("missing favicon was not repaired: %s", got.Meta)
	}
	if id := steps.identities[src.Hash]; id.FaviconHash == "" || id.ContentHash == "" {
		t.Fatalf("identity was not repaired: %+v", id)
	}
}

func TestRefreshRepairsAMissingFaviconAndStillDetectsAChange(t *testing.T) {
	ctx := context.Background()
	idx := newFakeIndex()
	store := objects.New(t.TempDir())
	icons := favicons.New(t.TempDir())
	steps := &fakeSteps{}
	fetcher := &fakeFetcher{page: interfaces.FetchedPage{Status: 200, Body: []byte("x")}}
	oldBody := strings.Repeat("same text ", 60)
	conv := &fakeConverter{title: "T", markdown: oldBody, favicon: "/icon.png"}
	add := usecases.URLs{Fetch: fetcher, Convert: conv, Store: store, Index: idx, Favicons: icons, Steps: steps, Clock: fixedClock{}}
	src, err := add.Add(ctx, "https://example.com/repair-change", false)
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	// The old record knows the content hash but has no icon. The repair must not make the NEW body
	// look like the old one just because it writes the new hash into the meta first.
	row := idx.m[src.Hash]
	row.Meta = `{"content_hash":"` + contentHashForTest("T", oldBody) + `","url":"https://example.com/repair-change"}`
	idx.m[src.Hash] = row
	delete(steps.identities, src.Hash)

	conv.markdown = oldBody + " changed"
	refresh := usecases.URLs{Fetch: fetcher, Convert: conv, Store: store, Index: idx, Favicons: icons, Steps: steps, Clock: fixedClock{}}
	res, err := refresh.RefreshAll(ctx)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if res.Changed != 1 {
		t.Fatalf("a changed page with a missing favicon was reported unchanged: %+v", res)
	}
	if len(res.Resets) != 1 || res.Resets[0].Hash != src.Hash {
		t.Fatalf("the changed page did not report its derivation reset: %+v", res.Resets)
	}
	if got := idx.m[src.Hash]; !strings.Contains(got.Meta, `"favicon"`) {
		t.Fatalf("missing favicon was not repaired: %s", got.Meta)
	}
}

func contentHashForTest(title, body string) string {
	sum := sha256.Sum256([]byte(title + "\n\n" + strings.TrimSpace(body)))
	return hex.EncodeToString(sum[:])
}

// The icon belongs to the SITE, not to one snapshot: a refresh that changes the page must not lose it.
// It used to: the new snapshot's meta was written without a favicon, so a page that changes regularly
// lost its icon at the first refresh — and the icon looked "gone" without anyone deleting anything.
//
// A changed page is refreshed IN PLACE — the same source, the same address — so this also guards the
// other half of the same mistake: a refresh must not file a second snapshot beside the first.
func TestRefreshKeepsTheFaviconOfAChangedPage(t *testing.T) {
	ctx := context.Background()
	idx := newFakeIndex()
	store := objects.New(t.TempDir())
	icons := favicons.New(t.TempDir())
	page := interfaces.FetchedPage{Status: 200, Body: []byte("x")}
	fetcher := &fakeFetcher{page: page}
	conv := &fakeConverter{title: "T", markdown: strings.Repeat("same text ", 60), favicon: "/icon.png"}

	add := usecases.URLs{
		Fetch: fetcher, Convert: conv, Store: store, Index: idx, Favicons: icons, Clock: fixedClock{},
	}
	if _, err := add.Add(ctx, "https://example.com/x", false); err != nil {
		t.Fatalf("add: %v", err)
	}
	first := sourcesByURL(t, idx, "https://example.com/x")[0]
	if !strings.Contains(first.Meta, `"favicon"`) {
		t.Fatalf("the intake stored no icon: %s", first.Meta)
	}

	// The site's icon cannot be fetched any more (a transient failure) AND the page changed.
	fetcher.failIcon = true
	conv.markdown = strings.Repeat("same text ", 60) + " but the page changed"
	refresh := usecases.URLs{
		Fetch: fetcher, Convert: conv, Store: store, Index: idx, Favicons: icons, Clock: fixedClock{},
	}
	res, err := refresh.RefreshAll(ctx)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if res.Changed != 1 {
		t.Fatalf("refresh = %+v, want the changed page", res)
	}
	all := sourcesByURL(t, idx, "https://example.com/x")
	if len(all) != 1 {
		t.Fatalf("a refresh must update the source in place, got %d sources for one URL", len(all))
	}
	if !strings.Contains(all[0].Meta, `"favicon"`) {
		t.Errorf("the refreshed snapshot lost the icon: %s", all[0].Meta)
	}
}

// sourcesByURL is every source the index holds for a URL: a refresh of a CHANGED page adds a snapshot
// (the old one stays, its claims are what gets superseded), so there can be more than one.
func sourcesByURL(t *testing.T, idx *fakeIndex, url string) []entities.Source {
	t.Helper()
	var out []entities.Source
	for _, s := range idx.m {
		if s.URL == url {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		t.Fatalf("no source for %s", url)
	}
	return out
}

// TestAddURLRecordsALoginWall: a page that answers with a gate is a RESULT, not a transport failure.
// The row exists, the capture light is red with the reason, and the two later steps are skipped — the
// outline must never build a tree out of a login form and the distill step must never write claims
// about it.
func TestAddURLRecordsALoginWall(t *testing.T) {
	ctx := context.Background()
	idx := newFakeIndex()
	store := objects.New(t.TempDir())
	steps := &fakeSteps{}
	log := &fakeSourceLog{}
	uc := usecases.URLs{
		Fetch: &fakeFetcher{page: interfaces.FetchedPage{
			Status: 401, Wall: entities.WallLogin, FinalURL: "https://example.com/login",
		}},
		Convert: &fakeConverter{title: "Sign in", markdown: "Please sign in."},
		Store:   store, Index: idx, Steps: steps, SourceLog: log, Clock: fixedClock{},
	}

	src, err := uc.Add(ctx, "https://example.com/private", false)
	if err != nil {
		t.Fatalf("a wall must be recorded, not returned as an error: %v", err)
	}
	row := idx.m[src.Hash]
	if !strings.Contains(row.Meta, `"wall":"login_required"`) {
		t.Errorf("the wall is not in the record: %s", row.Meta)
	}
	if strings.Contains(row.Meta, "content_hash") {
		t.Errorf("a walled page must not claim a content hash: %s", row.Meta)
	}
	if row.Bookmark {
		t.Errorf("a wall is not a bookmark: %+v", row)
	}
	if got := lastState(steps, entities.StepCapture); got != entities.StepFailed {
		t.Errorf("capture = %q, want failed", got)
	}
	for _, step := range []entities.Step{entities.StepOutline, entities.StepDistill} {
		if got := lastState(steps, step); got != entities.StepSkipped {
			t.Errorf("%s = %q, want skipped", step, got)
		}
	}
	rc, err := store.Open(src.Hash, ".md")
	if err != nil {
		t.Fatalf("the wall snapshot is missing: %v", err)
	}
	defer func() { _ = rc.Close() }()
	body, _ := io.ReadAll(rc)
	if !strings.Contains(string(body), "wall: login_required") {
		t.Errorf("the snapshot does not say what happened:\n%s", body)
	}
	if !strings.Contains(string(body), "attach what you can see") {
		t.Errorf("the snapshot does not say what to do:\n%s", body)
	}
}

// TestAddURLKeepsAReadableSnapshotWhenThePageWalls: the wall describes the FETCH, not the bytes. A page
// that was readable once keeps the text we were allowed to read — replacing it with a login form would
// throw away knowledge to report a failed check.
func TestAddURLKeepsAReadableSnapshotWhenThePageWalls(t *testing.T) {
	ctx := context.Background()
	idx := newFakeIndex()
	store := objects.New(t.TempDir())
	fetcher := &fakeFetcher{page: interfaces.FetchedPage{Status: 200}}
	conv := &fakeConverter{title: "The Article", markdown: strings.Repeat("the article text ", 30)}
	add := usecases.URLs{Fetch: fetcher, Convert: conv, Store: store, Index: idx, Clock: fixedClock{}}
	first, err := add.Add(ctx, "https://example.com/a", false)
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	rc, _ := store.Open(first.Hash, ".md")
	before, _ := io.ReadAll(rc)
	_ = rc.Close()

	fetcher.page = interfaces.FetchedPage{Status: 401, Wall: entities.WallLogin}
	second, err := add.Add(ctx, "https://example.com/a", false)
	if err != nil {
		t.Fatalf("re-add: %v", err)
	}
	rc, _ = store.Open(second.Hash, ".md")
	after, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(before) != string(after) {
		t.Error("the readable snapshot was replaced by the login page")
	}
	if !strings.Contains(idx.m[second.Hash].Meta, `"wall":"login_required"`) {
		t.Errorf("the wall is not recorded: %s", idx.m[second.Hash].Meta)
	}
}

// TestRefreshLeavesAnAttachedSnapshotAlone: an attached snapshot exists BECAUSE the page cannot be
// fetched. Asking the site again would only write a 403 onto an article that is fine, so the source is
// not fetched at all.
func TestRefreshLeavesAnAttachedSnapshotAlone(t *testing.T) {
	ctx := context.Background()
	idx := newFakeIndex()
	store := objects.New(t.TempDir())
	hash := entities.URLHash("https://example.com/member-only")
	idx.m[hash] = entities.Source{
		ID: ulid.Make(), Hash: hash, Kind: entities.SourceKindURL, Ext: ".md",
		Path: "sources/aa/bb/" + hash + ".md", URL: "https://example.com/member-only",
		Title: "Member only", OriginalName: "https://example.com/member-only",
		Meta:       `{"url":"https://example.com/member-only","attached":true,"attached_from":"page.html"}`,
		ImportedAt: fixedClock{}.Now(),
	}
	fetcher := &fakeFetcher{page: interfaces.FetchedPage{Status: 200}}
	refresh := usecases.URLs{Fetch: fetcher, Convert: &fakeConverter{}, Store: store, Index: idx, Clock: fixedClock{}}

	res, err := refresh.RefreshAll(ctx)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if fetcher.calls != 0 {
		t.Errorf("an attached source was fetched %d time(s)", fetcher.calls)
	}
	if res.Attached != 1 || res.Checked != 0 {
		t.Errorf("res = %+v, want attached 1 checked 0", res)
	}
}

// lastState is the state a step was left in, from the recorded transitions.
func lastState(steps *fakeSteps, step entities.Step) entities.StepState {
	seen := steps.seen[step]
	if len(seen) == 0 {
		return ""
	}
	return seen[len(seen)-1].State
}

// TestFeedRefreshUsesADailyCadence: a feed's item list moves daily, while a page and a sitemap wait
// for the weekly cadence. The intervals are per kind, not one interval for every URL.
func TestFeedRefreshUsesADailyCadence(t *testing.T) {
	ctx := context.Background()
	idx := newFakeIndex()
	store := objects.New(t.TempDir())
	now := fixedClock{}.Now()

	feedHash := entities.URLHash("https://example.com/feed")
	idx.m[feedHash] = entities.Source{
		ID: ulid.Make(), Hash: feedHash, Kind: entities.SourceKindURL, Ext: ".md",
		URL: "https://example.com/feed", Title: "The Feed", RSS: true,
		ImportedAt: now.Add(-30 * 24 * time.Hour), URLChecked: now.Add(-25 * time.Hour), Meta: "{}",
	}
	pageHash := entities.URLHash("https://example.com/page")
	idx.m[pageHash] = entities.Source{
		ID: ulid.Make(), Hash: pageHash, Kind: entities.SourceKindURL, Ext: ".md",
		Path: "sources/aa/bb/page.md", URL: "https://example.com/page", Title: "The Page",
		ImportedAt: now.Add(-30 * 24 * time.Hour), URLChecked: now.Add(-25 * time.Hour), Meta: "{}",
	}
	sitemapHash := entities.URLHash("https://example.com/sitemap.xml")
	idx.m[sitemapHash] = entities.Source{
		ID: ulid.Make(), Hash: sitemapHash, Kind: entities.SourceKindURL, Ext: ".md",
		URL: "https://example.com/sitemap.xml", Title: "The Sitemap", Sitemap: true,
		ImportedAt: now.Add(-30 * 24 * time.Hour), URLChecked: now.Add(-25 * time.Hour), Meta: "{}",
	}

	// An empty feed is enough to prove the feed itself was fetched.
	const emptyFeed = `<?xml version="1.0"?><rss version="2.0"><channel><title>The Feed</title></channel></rss>`
	fetcher := &fakeFetcher{page: interfaces.FetchedPage{
		Status: 200, Body: []byte(emptyFeed), ContentType: "application/rss+xml",
	}}
	refresh := usecases.URLs{
		Fetch: fetcher, Convert: &fakeConverter{}, Store: store, Index: idx, Clock: fixedClock{},
		MinAge: 7 * 24 * time.Hour, FeedMinAge: 24 * time.Hour,
	}
	res, err := refresh.Refresh(ctx)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if res.Checked != 1 || fetcher.calls != 1 {
		t.Fatalf("checked = %d (calls %d), want only the daily feed", res.Checked, fetcher.calls)
	}
	if got := idx.m[feedHash].URLChecked; !got.After(now.Add(-25 * time.Hour)) {
		t.Errorf("the feed was not checked: %v", got)
	}
	if got := idx.m[pageHash].URLChecked; got.After(now.Add(-25 * time.Hour)) {
		t.Errorf("a page was refreshed on the feed cadence: %v", got)
	}
	if got := idx.m[sitemapHash].URLChecked; got.After(now.Add(-25 * time.Hour)) {
		t.Errorf("a sitemap was refreshed on the feed cadence: %v", got)
	}

	// A feed checked this morning is not due; the weekly page and sitemap are.
	feed := idx.m[feedHash]
	feed.URLChecked = now.Add(-12 * time.Hour)
	idx.m[feedHash] = feed
	page := idx.m[pageHash]
	page.URLChecked = now.Add(-8 * 24 * time.Hour)
	idx.m[pageHash] = page
	sitemap := idx.m[sitemapHash]
	sitemap.URLChecked = now.Add(-8 * 24 * time.Hour)
	idx.m[sitemapHash] = sitemap
	conv := &fakeConverter{title: "Page", markdown: strings.Repeat("readable text ", 40)}
	refresh.Convert = conv
	res, err = refresh.Refresh(ctx)
	if err != nil {
		t.Fatalf("refresh 2: %v", err)
	}
	if res.Checked != 2 || fetcher.calls != 3 {
		t.Errorf("checked = %d (calls %d), want the weekly page and sitemap", res.Checked, fetcher.calls)
	}
}

// TestRefreshOnlyChecksDueURLs: the cadence belongs to the SOURCE, not to the process. With a plain
// ticker, an app that is restarted daily would never reach its weekly refresh at all.
func TestRefreshOnlyChecksDueURLs(t *testing.T) {
	ctx := context.Background()
	idx := newFakeIndex()
	store := objects.New(t.TempDir())
	now := fixedClock{}.Now()

	recent := entities.URLHash("https://example.com/recent")
	idx.m[recent] = entities.Source{
		ID: ulid.Make(), Hash: recent, Kind: entities.SourceKindURL, Ext: ".md",
		Path: "sources/aa/bb/" + recent + ".md", URL: "https://example.com/recent",
		Title: "Recent", ImportedAt: now, URLChecked: now, Meta: "{}",
	}
	stale := entities.URLHash("https://example.com/stale")
	idx.m[stale] = entities.Source{
		ID: ulid.Make(), Hash: stale, Kind: entities.SourceKindURL, Ext: ".md",
		Path: "sources/cc/dd/" + stale + ".md", URL: "https://example.com/stale",
		Title: "Stale", ImportedAt: now, URLChecked: now.Add(-8 * 24 * time.Hour), Meta: "{}",
	}

	fetcher := &fakeFetcher{page: interfaces.FetchedPage{Status: 200}}
	conv := &fakeConverter{title: "T", markdown: strings.Repeat("same text ", 60)}
	scheduled := usecases.URLs{
		Fetch: fetcher, Convert: conv, Store: store, Index: idx, Clock: fixedClock{},
		MinAge: 7 * 24 * time.Hour,
	}
	res, err := scheduled.Refresh(ctx)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if res.Checked != 1 || fetcher.calls != 1 {
		t.Errorf("checked = %d (calls %d), want only the stale URL", res.Checked, fetcher.calls)
	}

	// The manual pass ignores the cadence: the button means "check now".
	res, err = scheduled.RefreshAll(ctx)
	if err != nil {
		t.Fatalf("refresh all: %v", err)
	}
	if res.Checked != 2 || fetcher.calls != 3 {
		t.Errorf("checked = %d (calls %d), want both URLs", res.Checked, fetcher.calls)
	}
}

// TestWalledQueuedLinkKeepsItsOwner: a URL a wiki page queued keeps the page that owns it when the
// fetch answers with a wall. The ownership lives only in the row's meta JSON, and the wall write
// replaces that JSON — if it does not carry `origin`/`wiki_page`, the source page shows no owner and
// removal safety has no answer.
func TestWalledQueuedLinkKeepsItsOwner(t *testing.T) {
	ctx := context.Background()
	idx := newFakeIndex()
	store := objects.New(t.TempDir())
	steps := &fakeSteps{}
	const pageID = "01M5JAHSRBDSX83F8V6CR3DRH3"
	const raw = "https://example.com/linked"
	if _, err := (usecases.URLs{Index: idx, Steps: steps, Clock: fixedClock{}}).Queue(ctx, pageID, []string{raw}); err != nil {
		t.Fatalf("queue: %v", err)
	}

	add := usecases.URLs{
		Fetch:   &fakeFetcher{page: interfaces.FetchedPage{Status: 401, Wall: entities.WallLogin}},
		Convert: &fakeConverter{title: "Sign in", markdown: "gate"},
		Store:   store, Index: idx, Steps: steps, Clock: fixedClock{},
	}
	src, err := add.Add(ctx, raw, false)
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	meta := idx.m[src.Hash].Meta
	if !strings.Contains(meta, `"origin":"wiki"`) {
		t.Errorf("the walled link lost its owner: %s", meta)
	}
	if !strings.Contains(meta, `"wiki_page":"`+pageID+`"`) {
		t.Errorf("the walled link lost its wiki page: %s", meta)
	}
}

// TestReconcileRestoresAnOwnerTheRowLost: the record is the truth and the index is a mirror. A row
// written before the snapshot merge existed lost origin/wiki_page while its record kept them; the
// consistency job copies them back instead of leaving a source with no visible owner. One pass heals
// EVERY drifted row — the check is vault-wide, so no source has to be opened or derived again.
func TestReconcileRestoresAnOwnerTheRowLost(t *testing.T) {
	ctx := context.Background()
	idx := newFakeIndex()
	store := objects.New(t.TempDir())
	steps := &fakeSteps{}
	const pageID = "01M5JAHSRBDSX83F8V6CR3DRH3"
	steps.identities = map[string]entities.SourceIdentity{}

	damaged := func(rawURL string) string {
		hash := entities.URLHash(rawURL)
		idx.m[hash] = entities.Source{
			ID: ulid.Make(), Hash: hash, Kind: entities.SourceKindURL, Ext: ".md",
			Path: "sources/aa/bb/" + hash + ".md", URL: rawURL,
			Title: "Linked", Bookmark: true, ImportedAt: fixedClock{}.Now(),
			Meta: `{"url":"` + rawURL + `"}`,
		}
		steps.identities[hash] = entities.SourceIdentity{
			Kind: entities.SourceKindURL, URL: rawURL, Bookmark: true,
			Origin: "wiki", WikiPage: pageID,
		}
		return hash
	}
	first := damaged("https://example.com/one")
	second := damaged("https://example.com/two")

	reconcile := usecases.Maintenance{
		Index: idx, Steps: steps, Store: store, SourceLog: &fakeSourceLog{}, Clock: fixedClock{},
	}
	// The read-only half counts the repair (that is what makes the app run the real pass) ...
	dry := reconcile
	dry.DryRun = true
	res, err := dry.Reconcile(ctx)
	if err != nil {
		t.Fatalf("dry reconcile: %v", err)
	}
	if res.Ownerships != 2 {
		t.Fatalf("dry pass = %+v, want two ownership repairs", res)
	}
	if idx.m[first].Origin != "" || idx.m[second].Origin != "" {
		t.Error("the dry pass wrote")
	}

	// ... and one real pass writes all of them.
	res, err = reconcile.Reconcile(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if res.Ownerships != 2 {
		t.Errorf("real pass = %+v, want two ownership repairs", res)
	}
	for _, hash := range []string{first, second} {
		row := idx.m[hash]
		if row.Origin != "wiki" || row.WikiPage != pageID {
			t.Errorf("row %s owner = %q/%q, want the record's wiki page", hash[:8], row.Origin, row.WikiPage)
		}
	}
}

// TestURLCaptureRecordsThePagesOwnDate: the converter found the date the page declares, and the
// capture records it on the source with the layer that found it — as a record, mirrored into the
// index, so the list can show it.
func TestURLCaptureRecordsThePagesOwnDate(t *testing.T) {
	ctx := context.Background()
	idx := newFakeIndex()
	steps := &fakeSteps{index: idx}
	at := time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)
	uc := usecases.URLs{
		Fetch: &fakeFetcher{page: interfaces.FetchedPage{Status: 200, Body: []byte("<html>…</html>")}},
		Convert: &fakeConverter{
			title: "The Page", markdown: strings.Repeat("article body ", 40),
			publishedAt: at, publishedFrom: entities.DateFromMeta,
		},
		Store: objects.New(t.TempDir()),
		Index: idx,
		Steps: steps,
		Clock: fixedClock{},
	}
	if _, err := uc.Add(ctx, "https://example.com/dated", false); err != nil {
		t.Fatalf("add url: %v", err)
	}
	got, ok := idx.m[entities.URLHash("https://example.com/dated")]
	if !ok {
		t.Fatal("the dated page was not filed")
	}
	if !got.PublishedAt.Equal(at) || got.PublishedFrom != entities.DateFromMeta {
		t.Fatalf("published = %v/%q, want the page's own date", got.PublishedAt, got.PublishedFrom)
	}
	if rec := steps.published[got.Hash]; rec.from != entities.DateFromMeta || !rec.at.Equal(at) {
		t.Fatalf("recorded = %+v, want the date in the record too", rec)
	}
}
