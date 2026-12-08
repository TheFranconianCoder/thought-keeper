package interfaces

import (
	"context"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
)

// RecentSources is one PAGE of a recency window as the query agent reads it. Sources is the page;
// Total is how many content sources the window holds; Added and Updated are its two disjoint
// halves (a source that arrived inside the window is new even when its page also changed), so they
// add up to Total; Bookmarks and Containers count the rows the window excludes because they are
// navigation rather than knowledge.
type RecentSources struct {
	Sources    []entities.Source
	Total      int
	Added      int
	Updated    int
	Bookmarks  int
	Containers int
}

// IndexRepository is the derived index. Everything here is rebuildable from the
// vault with reindex.
type IndexRepository interface {
	UpsertSource(ctx context.Context, s entities.Source) error
	// FillURLSource completes a QUEUED url source (a link whose fetch was owed): the row existed
	// first, and the fetch writes its title, snapshot metadata and bookmark decision into it.
	FillURLSource(ctx context.Context, s entities.Source) error
	GetSourceByHash(ctx context.Context, hash string) (entities.Source, error)
	ListSources(ctx context.Context, filter entities.SourceFilter, limit, offset int) ([]entities.Source, error)
	// CountSources is the total behind the SAME filter, so the list's scroll height is the whole
	// filtered list and never only the rows that are loaded.
	CountSources(ctx context.Context, filter entities.SourceFilter) (int, error)
	// CountSourceActivityRoots counts the MAIN sources a Start batch touches: the feed, sitemap or
	// listing that owns each matching source, once. The batch is the filter's two activity windows.
	CountSourceActivityRoots(ctx context.Context, filter entities.SourceFilter) (int, error)
	// ListSourceActivityRoots returns those main sources, most recently active first.
	ListSourceActivityRoots(ctx context.Context, filter entities.SourceFilter, limit int) ([]entities.Source, error)
	// CountAttachedSources is how many sources carry a human-attached snapshot: the "Attached"
	// chip exists when this is non-zero.
	CountAttachedSources(ctx context.Context) (int, error)
	// ListRecentSources is the recency window the query agent reads: the newest CONTENT sources in
	// a window that bounds ONE timestamp, chosen by `activity` (arrival by default, the last
	// material body change for `updated`, either for `any`). `since` is inclusive, `until`
	// exclusive, and a zero bound means "none". Bookmarks and sitemap/feed containers are counted,
	// never listed: they have no derivation to summarise. `limit`/`offset` page the window,
	// `Total` is how many content sources it holds, and `Added`/`Updated` are its two halves.
	ListRecentSources(ctx context.Context, activity entities.SourceActivity, since, until time.Time, limit, offset int) (RecentSources, error)
	// ListSourceChildren returns the sources one source owns: a sitemap's pages (parent hash) and a
	// wiki page's linked URLs (page id). The two sets are disjoint, one owner is set per child.
	ListSourceChildren(ctx context.Context, parentHash, wikiPage string) ([]entities.Source, error)
	// CountSourceChildren is how many sub-sources a source owns — what decides whether the detail
	// view shows the tab at all.
	CountSourceChildren(ctx context.Context, parentHash, wikiPage string) (int, error)
	// ListSourceLinks resolves existing URLs to the sources that hold them. It is the read behind
	// a rendered link: a wiki page or a sitemap snapshot that points at a page the vault already
	// has opens the source, not the web.
	ListSourceLinks(ctx context.Context, urls []string) ([]entities.SourceLink, error)
	DeleteSourceByHash(ctx context.Context, hash string) error
	SourceHashes(ctx context.Context) ([]string, error)
	// SetSourceTags mirrors a source's human labels into the index. The .meta record is the truth.
	SetSourceTags(ctx context.Context, hash string, tags []string) error
	// SetSourceAutoTags mirrors the agent's derived labels and their derivation time.
	SetSourceAutoTags(ctx context.Context, hash string, tags []string, at time.Time) error
	// SourceTagCounts is the observed source-tag catalog for the vocabulary.
	SourceTagCounts(ctx context.Context) (map[string]int, error)
	// SourceKinds returns every indexed source's kind, keyed by hash: the reindex uses it when a
	// source's record has no identity yet (an older vault), because the file name cannot tell a URL
	// snapshot from a Markdown source.
	SourceKinds(ctx context.Context) (map[string]string, error)

	// ResetSourceDerived restores the derived fields (title, pages) to the intake state.
	ResetSourceDerived(ctx context.Context, hash, title string) error
	// SetSourceTree records the tree state and refreshes derived source fields.
	SetSourceTree(ctx context.Context, hash, state, title string, pages int) error
	// SetSourceSteps mirrors a source's <hash>.meta file into the index. The file is the truth;
	// this is what lets the list view show the four lights without reading a file per row.
	SetSourceSteps(ctx context.Context, hash string, steps entities.StepSet) error
	// SetSourceKindURL marks a source as a URL snapshot and records its address (the repair for an
	// index that lost the fact).
	SetSourceKindURL(ctx context.Context, hash, url string) error
	// SetSourcePublished mirrors the date a source declares for itself into the index. The record
	// (<hash>.meta) is the truth; this column is what the list and the payload read.
	SetSourcePublished(ctx context.Context, hash string, at time.Time, from string) error
	// SetSourceTitle records the document's title (an empty title is ignored: a good title is never
	// wiped).
	SetSourceTitle(ctx context.Context, hash, title string) error
	// SetSourceLanguage records the source's detected language in the index metadata.
	SetSourceLanguage(ctx context.Context, hash, language string) error
	// SetSourceOrigin records the ownership of a URL source in the index metadata: the wiki page
	// or the parent sitemap/feed that controls its removal.
	SetSourceOrigin(ctx context.Context, hash, origin, wikiPage, parentHash string) error
	// ClearSourceOrigin removes that ownership: the source is independent (a manual addition wins
	// over the page, sitemap or feed that claimed the URL first).
	ClearSourceOrigin(ctx context.Context, hash string) error
	// SourceLanguages returns the languages present in the vault, keyed by source hash. The search
	// uses the SET to choose its morphological rules; a missing language is simply not a hint.
	SourceLanguages(ctx context.Context) (map[string]string, error)
	// SetSourceMeta writes a source's metadata: the mirror of what the vault's record holds — a URL
	// snapshot's content hash and its icon above all. A reindex restores it from the record, which is
	// why the two must be able to disagree without losing anything.
	SetSourceMeta(ctx context.Context, hash, meta string) error
	// SetSourceHash moves a source to the address it should have had, keeping its ID: a URL source
	// whose address was derived from its first snapshot moves to its URL's hash.
	SetSourceHash(ctx context.Context, oldHash, newHash, path string) error
	// ReplaceSourceNodes swaps a source's node rows atomically.
	ReplaceSourceNodes(ctx context.Context, sourceID ulid.ULID, nodes []entities.SourceNode) error
	// ListSourceNodes returns a source's nodes in document order.
	ListSourceNodes(ctx context.Context, sourceID ulid.ULID) ([]entities.SourceNode, error)

	// SourceHasAtoms reports whether any atom cites this source (derived document
	// status: has it been derived?).
	SourceHasAtoms(ctx context.Context, hash string) (bool, error)
	// SourcesWithoutAtoms lists sources with a built tree but no atoms yet.
	SourcesWithoutAtoms(ctx context.Context) ([]entities.Source, error)
	// SourcesWithOpenParts lists sources whose derivation is unfinished: text parts without a
	// recorded `done`. A long book moves through many runs, and a restart must find it again.
	SourcesWithOpenParts(ctx context.Context) ([]entities.Source, error)
	// SourceOpenParts counts the text parts of ONE source that no `done` record covers. It is the
	// per-source form of SourcesWithOpenParts: the pipeline asks it only when a step record is
	// ambiguous (distill ok, no claim, no recorded parts).
	SourceOpenParts(ctx context.Context, hash string) (int, error)
	// SourcesWithUnclustered lists sources whose claims no cluster owns yet: the association
	// backlog a later run resumes.
	SourcesWithUnclustered(ctx context.Context) ([]entities.Source, error)
	// SourcesWithNoTree lists sources whose tree was never built.
	SourcesWithNoTree(ctx context.Context) ([]entities.Source, error)

	// SetSourceURLState records the last HTTP status and check time of a URL source.
	SetSourceURLState(ctx context.Context, hash string, status int, checkedAt time.Time) error
	// SetSourceURLChanged records when the stored snapshot's readable content actually changed.
	// A zero time clears the mark; a fetch that answered the same page must not touch it.
	SetSourceURLChanged(ctx context.Context, hash string, changedAt time.Time) error
	// SetSourceBookmark flips the bookmark decision: a rendered read can turn a collected link into
	// a page, and a page that stopped being readable becomes a bookmark.
	SetSourceBookmark(ctx context.Context, hash string, bookmark bool) error
	// ListURLSources lists every URL snapshot (newest first), so the refresher can
	// re-fetch and the UI can show per-URL status.
	ListURLSources(ctx context.Context) ([]entities.Source, error)
	// ListRefreshCandidates lists the URL sources the scheduled refresh may look at, least recently
	// checked first (never checked before). The due rule is not here: the use case decides which of
	// the window is due, so the cadence lives in one place. Attached snapshots are left out.
	ListRefreshCandidates(ctx context.Context, limit int) ([]entities.Source, error)
}
