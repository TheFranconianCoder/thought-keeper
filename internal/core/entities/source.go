// Package entities holds the domain objects. No external dependencies.
package entities

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"
)

// SourceActivity names WHICH timestamp a source window bounds. It is the dimension that lets one
// sentence ("what came in or changed last week") mean one thing on every surface.
type SourceActivity string

const (
	// SourceActivityAdded bounds the ARRIVAL (imported_at). It is the ZERO VALUE on purpose: every
	// caller and every stored command record that predates the dimension reads as arrival.
	SourceActivityAdded SourceActivity = ""
	// SourceActivityUpdated bounds the last MATERIAL body change of a URL page (url_changed_at).
	// Only a URL page can change; an arrival inside the window is excluded, because a source that
	// arrived is new even when its page also changed.
	SourceActivityUpdated SourceActivity = "updated"
	// SourceActivityAny bounds either: arrival or the last material change.
	SourceActivityAny SourceActivity = "any"
)

// SourceKind is the kind of a raw source.
type SourceKind string

const (
	SourceKindMD   SourceKind = "md"
	SourceKindPDF  SourceKind = "pdf"
	SourceKindTXT  SourceKind = "txt"
	SourceKindEPUB SourceKind = "epub"
	SourceKindURL  SourceKind = "url" // a fetched URL snapshot, stored as Markdown
)

// TreeState tracks the per-source tree index.
type TreeState string

const (
	TreeNone    TreeState = "none"
	TreePending TreeState = "pending"
	TreeBuilt   TreeState = "built"
	TreeFailed  TreeState = "failed"
)

// AllTags is the human labels plus the derived ones, deduplicated: what a reader filters by and what
// the source-tags vocabulary observes.
func (s Source) AllTags() []string {
	seen := make(map[string]bool, len(s.Tags)+len(s.AutoTags))
	out := make([]string, 0, len(s.Tags)+len(s.AutoTags))
	for _, list := range [][]string{s.Tags, s.AutoTags} {
		for _, tag := range list {
			if tag == "" || seen[tag] {
				continue
			}
			seen[tag] = true
			out = append(out, tag)
		}
	}
	return out
}

// SourceTagSet is one source's human and derived labels as the vocabulary reads them.
type SourceTagSet struct {
	Tags       []string
	AutoTags   []string
	AutoTagsAt time.Time
}

// NeedsCapture reports whether a source's BYTES are not readable as they are, so step 1 has real
// work to do: a PDF's text has to be extracted (poppler, OCR), an EPUB's chapters have to be read out
// of the container. Markdown, text and a URL snapshot are already the readable form — their capture
// is the intake itself.
func (k SourceKind) NeedsCapture() bool { return k == SourceKindPDF || k == SourceKindEPUB }

// HasChapters reports whether the format's own sequence is a sequence of CHAPTERS rather than pages.
// It names the count for the reader: a book has chapters, a PDF has pages.
func (k SourceKind) HasChapters() bool { return k == SourceKindEPUB }

// Where a source's own date came from. It is the automatism's explanation, like an interest's
// evidence: a feed's announcement, the page's declared metadata, a <time> element, a date under the
// title, or a wiki page's last edit. Only the last two are guesses; the reader can tell them apart.
const (
	DateFromFeed = "feed"
	DateFromMeta = "meta"
	DateFromTime = "time"
	DateFromText = "text"
	DateFromWiki = "wiki"
)

// SourceFilter narrows a source list. Every field is optional; the zero value means "the whole
// vault". The repository applies the filter in SQL, so a page's COUNT is the count of the FILTERED
// list — the number the windowed scroller needs for its height.
type SourceFilter struct {
	// Kind is one of md/pdf/txt/epub/url, or empty for every kind.
	Kind string
	// Query matches the title, the original name, the URL and the tags (case-insensitive substring).
	Query string
	// Tag matches one exact human or derived tag.
	Tag string
	// AttachedOnly keeps sources whose snapshot a human supplied (meta.attached).
	AttachedOnly bool
	// ChangedOnly keeps URL sources whose stored snapshot content actually changed. It is a fact of
	// the source, not of the last fetch: a page that answered the same is not in this list.
	ChangedOnly bool
	// BookmarksOnly keeps collected links (bookmark = 1).
	BookmarksOnly bool
	// FailedOnly keeps sources whose recorded steps include a failure. It is the Attention
	// lens's source half, served by the index rather than by reading every source and filtering in
	// the client.
	FailedOnly bool
	// StaleOnly keeps sources whose distill step is not through (pending, failed or running). It is
	// the other half of Attention: a derivation that stopped, not one that never started.
	StaleOnly bool
	// FavoriteOnly keeps the reader's starred sources.
	FavoriteOnly bool
	// ReadLaterOnly keeps the OPEN read-later queue: queued and not yet finished. The queue view is
	// this filter, ordered oldest-first; it is not a second list model.
	ReadLaterOnly bool
	// Interest narrows the queue to the sources one interest queued (a slug). It is a named filter
	// like a tag, so its address means the same thing forever.
	Interest string
	// RootsOnly keeps the sources no other source DECLARED: a sitemap's pages and a feed's or
	// listing's articles carry a parent hash, the source the human added does not. A crawl is one
	// addition, not fifty.
	RootsOnly bool
	// Activity says WHICH timestamp Since and Until bound. The zero value bounds the ARRIVAL
	// (imported_at); ActivityUpdated bounds the last MATERIAL body change of a URL page
	// (url_changed_at); ActivityAny bounds either, with the same new-wins exclusion on the change
	// half. Since is inclusive, Until exclusive; the zero time means "no bound". The filter is
	// applied in SQL, so a window over an old part of the vault is not lost to the list's scan
	// limit.
	Activity SourceActivity
	Since    time.Time
	Until    time.Time
	// ArrivedSince keeps sources that arrived STRICTLY after the instant. It is the Start
	// statistic's "new" half: the watermark itself is the last visit, not an arrival.
	ArrivedSince time.Time
	// ChangedSince keeps ongoing sources whose snapshot content changed after the instant — the
	// Start statistic's "updated" half. A source that also just arrived is excluded: the stronger
	// "new" fact wins. The zero time means "no bound".
	ChangedSince time.Time
}

// SourceLink is a link that already IS a source: the URL a document wrote and the hash of the
// snapshot the vault holds for it. It is what a rendered link asks before it decides to open the
// web — the page may be one the reader already has.
type SourceLink struct {
	URL  string
	Hash string
}

type Source struct {
	ID    ulid.ULID
	Hash  string // sha256 hex = the content address
	Kind  SourceKind
	Ext   string // ".md" | ".pdf" | ".txt" | ".epub"
	Path  string // vault-relative sharded path
	URL   string // origin, for kind=url
	Title string
	// Language is the source's detected language as an ISO 639-1 code (or ISO 639-3 when no
	// 639-1 exists). It is a HINT for search, never a filter, and it lives in the source record
	// (<hash>.meta) so a reindex restores it.
	Language string
	// Origin/WikiPage mark a source created by a wiki page. They are a hint for removal: a URL
	// that was independently collected must not disappear just because a page stopped linking it.
	// ParentHash is the owning source for a sitemap page (Origin=sitemap); a dependent source has
	// exactly one owner and cannot be deleted on its own.
	Origin     string
	WikiPage   string
	ParentHash string
	// Sitemap marks a URL source that is itself a sitemap: its snapshot is the page list and its
	// children are the sources it brought into the vault.
	Sitemap bool
	// RSS marks a URL source that is itself an RSS/Atom feed: its snapshot is the item list and its
	// children are the pages its items point at. A feed is not a complete list of a site: a child
	// that later disappears from it is kept.
	RSS bool
	// Listing marks a URL source that is itself a LISTING: a page that declares articles instead of
	// carrying one (a blog index, a newsletter archive). Its snapshot is the list of cards and its
	// children are the articles. Like a feed it is a window — an article that rotates out of the
	// pagination is kept — and only deleting the listing removes its articles.
	Listing bool
	// FromFeed marks a URL snapshot whose bytes came from the FEED's own copy of the post (many feeds
	// carry the whole article while the page is a JavaScript shell). FeedHash names that feed. A
	// readable page may replace the copy; while it cannot, the copy is what the vault knows.
	FromFeed bool
	FeedHash string
	// Wall is the last wall the page answered with (login_required, paywalled, consent_required),
	// mirrored from the record's meta. A source with readable bytes can still carry a wall: the bytes
	// are the last readable version, the wall describes the last fetch. The reader offers a manual
	// Refresh for it.
	Wall string
	// Attached marks a URL snapshot the human supplied because the app could not read the page. It
	// is an identity fact (it survives a reindex), mirrored here from the record's meta so a reader
	// can offer "replace snapshot" and "try the URL again" without parsing JSON. The automatic
	// refresh still decides from the meta; this field is the wire projection.
	Attached     bool
	AttachedFrom string
	// OriginalName is the raw input's own name (the dropped file's name, or the URL): shown
	// *additionally*, because the title belongs to the document and is chosen from its content.
	OriginalName string
	Bytes        int64
	// Pages is how many units the format's own sequence has: a PDF's pages, an EPUB's chapters (one
	// spine document each). It is the number the reader is shown, never a part count.
	Pages      int
	TreeState  TreeState
	URLStatus  int       // last HTTP status for kind=url (0 = unknown / fetch failed)
	URLChecked time.Time // last time a URL source was checked
	// URLChanged is the last time the stored snapshot's readable content actually changed. It is not
	// the last check: a page that answered with the same text has a check time and no change time.
	// It is a RECORD (the .meta sidecar), so a reindex restores it; the index column serves the order.
	URLChanged time.Time
	Bookmark   bool // true = collected link, not indexed (no tree, no atoms)
	// Tags are the HUMAN's labels for this source — the same coarse words a wiki page carries, so a
	// reader can file and filter sources. They live in the source's <hash>.meta record (the truth) and
	// are mirrored into the index.
	Tags []string
	// AutoTags are the labels the agent derives from the source's claims, kept apart from the human's
	// (a derived tag never re-adds one that was deleted). AutoTagsAt is when the derivation last ran;
	// zero means this source was never tagged and the consistency job owes it a pass.
	AutoTags   []string
	AutoTagsAt time.Time
	// FavoriteAt is the reader's own mark: "this belongs to me". It has no lifecycle and no label;
	// it is not a tag and never feeds search or the association layer. The source record is the truth.
	FavoriteAt time.Time
	// ReadLaterAt is when the source entered the reader's queue, ReadLaterDoneAt when it left it
	// (zero while it waits). ReadLaterManual says the reader put it there by hand, which keeps "not
	// this interest" from removing a queue entry they made themselves.
	ReadLaterAt     time.Time
	ReadLaterDoneAt time.Time
	ReadLaterManual bool
	// ReadLaterVia names the interests that queued the source. It is how the queue row explains
	// itself and how an interest's filter finds its entries.
	ReadLaterVia []string
	ImportedAt   time.Time
	// PublishedAt is the date the source declares for ITSELF: a URL page's own publication (its
	// metadata, a <time> element, or the date under its title), a feed item's pubDate, or a wiki
	// page's last edit. It is not the ARRIVAL time (ImportedAt) and it is never read out of the body
	// of an article. Zero means no date is known.
	PublishedAt time.Time
	// PublishedFrom names where PublishedAt came from: feed, meta, time, text or wiki. It is the
	// automatism's explanation, like an interest's evidence.
	PublishedFrom string
	Meta          string // free-form JSON
	AtomCount     int    // derived: atoms that cite this source and can be resolved
	// ProvenanceRows is the raw number of atom_sources rows, orphans included. It differs from
	// AtomCount exactly when the index carries damaged rows — which is a fact worth showing.
	ProvenanceRows int

	// Progress of the derivation: how many parts exist (one text-bearing node each), how many are
	// finished, and how many claims still wait for a page. This is what "what is left to do" means
	// for a source.
	PartsTotal int
	PartsDone  int
	// PartsDerived counts the finished parts that actually derived content. A source_relative
	// part (book metadata, navigation) is correctly done without a claim; it must not make the
	// distill step look started when no real part has run yet.
	PartsDerived int
	AtomsLeft    int

	// Steps is the state of this source's DOCUMENT steps (capture, outline, distill). It is a
	// mirror of the vault's <hash>.meta file, which is the truth: reindex rebuilds this field
	// from the file, never the other way round.
	Steps StepSet
}

// hashOf is the domain-separated hash used by stable source addresses (a URL, a wiki page).
func hashOf(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// Object is a raw object as seen by the content-addressed store.
type Object struct {
	Hash  string
	Ext   string
	Path  string
	Bytes int64
}

// KindForExt maps a file extension to a source kind, or "" when unsupported.
func KindForExt(ext string) SourceKind {
	switch strings.ToLower(ext) {
	case ".md", ".markdown":
		return SourceKindMD
	case ".pdf":
		return SourceKindPDF
	case ".txt":
		return SourceKindTXT
	case ".epub":
		return SourceKindEPUB
	default:
		return ""
	}
}
