# Thought Keeper

A local knowledge base that follows the **LLM-Wiki pattern** with an **atom layer**: immutable raw
sources (Markdown, PDF, TXT, EPUB, URL) are distilled by an agent into **atoms** (one claim per note — the
Zettelkasten and the source of truth) and grouped into **titleless clusters** (the association
layer). Retrieval is **vectorless** — hierarchical trees, the association layer and lexical search,
no embeddings.

It is a **desktop application**: one Go binary that serves a PWA from an embedded, loopback-only
HTTP service and lives in the system tray. The human authors wiki pages, curates sources and asks
questions; the agent writes and maintains the claims.

## The documentation map

| Document | Owns |
| --- | --- |
| **`AGENTS.md`** (this file) | orientation: positioning, non-goals, ubiquitous language, the pipeline in brief, structure, working agreements |
| **`ARCHITECTURE.md`** | architecture: layers, dependency rule, naming, quality gates, test tiers |
| **`docs/pipeline.md`** | the four steps, step state, status lights, jobs, gate and automation |
| **`docs/storage.md`** | the vault layout, sidecars, source/atom/wiki/cluster conventions, frontmatter |
| **`docs/data-model.md`** | entities, identifiers, the SQLite schema, derived values, reindex |
| **`docs/retrieval.md`** | vectorless retrieval, multilingual search, citations, neighbours |
| **`docs/agent.md`** | the agent: operations, tools, prompts, part outcomes, models, audit |
| **`docs/api.md`** | the HTTP API, async work, events, error format |
| **`docs/pwa.md`** | the UI: lenses, routes, SSE state, empty states, assets, updates |
| **`docs/operations.md`** | running the app, config, CLI, tasks, operating rules, maintenance, backup |
| **`TODO.md`** | open work and open questions — nothing here describes the present |

The rule: **a decision changes the document that owns it, before the code.** If a fact appears in
two places, one of them is wrong.

## Current state

Phases 1–8 are implemented. The binary starts as a desktop app: tray (`github.com/gogpu/systray`,
pure Go), loopback Chi service, `go:embed` PWA, vault flock, SQLite index + goose migrations incl.
FTS5, and a `status` report. The source store is content-addressed (SHA-256, sharded, deduped), the
inbox is watched (with a polling fallback), and Markdown/text/PDF/EPUB/URL sources run through the
document steps including poppler + tesseract OCR and the PageIndex tree builder. Claims are atom
files with a flat topic and node-level provenance; clusters are deterministic and titleless. The
cluster step walks the claim corpus as a page-by-page stream and holds its term vectors as flat
interned arrays (not a map per claim), so a pass over a 170k-claim vault costs a stream-sized
working set instead of a gigabyte; `status` reports live and peak heap, with the pass that caused
the peak. Query,
lexical search and programmatic lint are in place. A sitemap URL expands into page sources owned by
the sitemap, a feed into the pages its items point at, and a blog index or newsletter archive — a
**listing** — into the articles its cards declare; wiki-page and list children cannot be deleted
apart from their owner, and a child another owner still declares is re-homed rather than deleted.

The PWA is **event-driven** (SSE) and **claim-first**: a calm, Notion-flavored reader whose navigation
is a finite set of lenses — **Start, Sources, Wiki, Bookmarks, Claims, Ask, Attention, Status** — in a
sidebar on the wide layout and in a **footer navigation** when the window is narrow (no drawer, no menu
button), with an Attention badge and a connection mark on Status. **The assistant sits in the top bar**
and is not one of the lenses: it is how the app is driven from outside a click. It is a **navigator**,
not a chat: a command resolves to a lens, a filter and a materialized set, and every open window
follows the address it hands out. A question that asks which items exist is still a list; only a
prose question goes to Ask. Time means arrival (source), creation (claim) or last edit (wiki page);
a derived tag write or vocabulary rename is metadata and never moves a wiki page's edit date. A
source also carries the date it declares for itself (a feed item, the page's metadata, a date under
its title, a wiki page's edit), which is shown beside the arrival but never orders the vault. The
**Sources list orders by activity**: the arrival, or the last time the page's readable content
actually changed. A check that answered the same page is not an event, and neither is a drift below
the materiality threshold: that snapshot is kept.
**Start** is the front door: a vault-pulse line, an Ask box, and three thin signals for what runs,
what needs you and what waits in the read-later queue (open entries, the interests that queued them
by name, the age of the oldest), all absent when quiet; then an **unseen in Sources** statistic —
how many sources are **new** and how many **updated** since the Sources list was last opened, each
count paired with the **main sources** that make it concrete (a few chips, then `+n more`; the number
counts the batch, the chip names the feed, sitemap or listing that owns it), and the card is absent
when both counts are zero, with a way into the Sources list beside it. The counts are information; a
chip opens its source and the call to action opens the list, whose rows wear the marks for that
batch. The front door **summarizes** the batch and settles nothing: only opening the list
acknowledges it, so the statistic and the marks can never disagree. Then an **unseen in Ask**
statistic — how many finished answers appeared since the Ask list was last opened, with a few
question chips (a scheduled answer names its rule) and the age of the oldest; it is absent when zero
and settles nothing either. Never a session-restore card and
never the newest-claims wall. A **wiki
page** is user-authored Markdown with tags; saving it writes a source representation and runs the
document pipeline from capture. The app also tags a page and a source
(auto tags, kept apart from the human's tags) and curates the three name vocabularies (`topics`,
`wiki-tags`, `source-tags`) — and it reduces the corpus to that shelf by itself: the long tail is
filed in bulk, the claims the shelf could not take are re-derived one batch at a time, and the shelf
is re-synthesized from the corpus on its own interval, so a subject that earns its mass gets a slot —
the target is a ceiling, not a quota. No button.
Search is language-aware, and the interface and the content it writes
have their own languages (`language.ui`, `language.claims`, `language.summary`; every one defaults
to English).
**Ask** puts a question in flight directly in the saved-query list, with its status, and runs
questions in parallel, so the reader never waits on a spinner to ask the next one; a saved query's
row carries the same actions as a source row (open, ask again, delete). A finished answer is
**unseen** until the Ask list is opened, and a **scheduled question** — an automation in
`automations/` — produces an ordinary saved Ask whose head names the rule and the absolute window it
covered; the composer offers **Schedule this question**, and the manager is an overlay of Ask. A
question can bound arrivals,
material changes, or both, and the Sources list reads the same window. A source that arrived in the
window is new, never updated. A source page's **Ask**
action scopes the composer to that one source — the reference sits under the input, and the answer
may use nothing else. The **source lists are
windowed**: filters and paging are server-side, only the visible range (± overscan) is read, and the
filtered count is the scroll height. A cluster is
**not** a lens: it has no title and no page, and it is visible only as the **peers** of a claim.

A page that changed is re-read **in place**: the refresh replaces the snapshot and rebuilds the
outline, and only the parts whose text changed materially lose their claims — a reflow or a single
changed word keeps them, and a new title touches no claim. **Only an event replaces the snapshot at
all** — a provenance handover (a feed copy fulfilled by its page, a wall that cleared) is a
replacement, not an event. A change below the threshold keeps the stored bytes — they are the baseline the outline, the
node texts and the claims describe — so the drift accumulates against them, and a page that gains a
sentence a week is re-derived once it has gained a paragraph. The source's record keeps the time of
that change (`changed_at`, not the check time), and the Sources list marks the row **updated** when the
change is newer than the source watermark. The **body** decides an event: at least
`max(capture.change_min_words, ⌈stored words × capture.change_min_percent / 100⌉)` word positions
differing (a replaced word counts once) with an average length above
`capture.change_min_word_length` (defaults 40 / 1 / 5); a ticking date, a view counter or a typo costs
a check and a log line, never a model call. A **title** is a correction, never an event: it is applied
to the record, the index and the snapshot's frontmatter, and every outline reference shifts with the
frontmatter's delta — no change time, no change record, no cluster pass, no model call. The refresh also
writes a **change record** (`<hash>.changes.md`: time, title before and after, the word measurement
and a diff of the readable body), which the source page offers one click from its head, on every tab.
The **provisional** feed copy is the exception: the source arrives with it, and the page that replaces
it on the first fetch completes the arrival — the bytes move, the outline is rebuilt, nothing is
recorded and the arrival stays the row's only instant.

The reader's own marks are **not** lenses either. A **favorite** is a star on a source or a wiki page
and a filter in that lens; the **read-later queue** is a filter of the Sources list (`?readlater=1`,
oldest entry first), a list on Start and a banner on the list. **Interests** are standing rules in
`interests/`: a strong lexical match puts a NEW source into the queue, a weak one stays a suggestion
in the source's rail. They are managed in an overlay, and their matches are computed on demand — no
index table, no model, no second grouping. The **seen watermark** is the shared reader state: one
record per vault, holding **one instant per batch** — one for sources, one for answers. The **source
batch** (`sources_seen_at`) names the arrivals and content changes the Sources list has not been
opened on yet; the **answer batch** (`asks_seen_at`) names the finished answers the Ask list has not
been opened on yet. Because each instant is shared, a source the phone has seen is not new on the
desktop, and an answer read there is not new here — no client id, no per-device file. Only opening a
batch's own list advances its instant: the Sources list settles the source batch, the Ask list
settles the answer batch, and a Start visit acknowledges neither, which is why the front door always
summarizes exactly the batches the lists still mark. Each watermark answers its lens's statistic and
rows: a source whose arrival or content change is newer than `sources_seen_at` is **new** or
**updated**, unless it also just arrived (the stronger **new** mark wins), and a finished answer
whose creation is newer than `asks_seen_at` is **unseen**. A batch settles forward only and never
borrows the other's instant. Opening one item drops that row's mark in that window, in memory: the
reader answered for one row, and the watermark, the batch and every other client stay as they were.

The app's own configuration is readable in the **Config overlay** (`?config=1`, the gear in the top
bar): every knob with its origin (the machine's file, the vault's file, the environment or a
default). A curated set is
**writable** and is applied **in the running process** — the wiring is rebuilt and swapped behind the
exclusive gate, never mutated under a run. An **Advanced** reveal in the overlay opens the expert set
(timeouts, cluster arithmetic, capture and tool limits). The knobs that describe the corpus — the
content languages, the capture cadences and thresholds, the OCR languages, the assistant retention
and the cluster arithmetic — are stored in the vault's own **`vault.yaml`** and travel with it; a key
it declares wins over the machine's config. Secrets, environment-owned values and the vault/index
paths stay read-only.

## Positioning

- Studio slogan: "Computer Science as Industrial Craftsmanship".
- Public one-liner (studio-page): `An automatic Zettelkasten over the claims of your sources`
- Classification: **a local desktop knowledge base — not a RAG lookup and not a server.** Sources
  are read once and distilled into atomic claims; the claims are associated with each other, and
  the connections are as valuable as the claims (Memex's associative trails).
- Studio state: `available`.
- Studio artifacts:
    - Entry: `../../studio-page/src/data/projects.ts` (`id: 'thought-keeper'`)
    - Pictogram source: `../../studio-page/design/pictograms/thought-keeper.svg`
    - Rendered asset: studio-page `src/assets/zhjaxnt7ndtlpitn.jpeg`
- The studio-page description is updated in a separate, later step.

### Non-goals

- **No embeddings and no vector database.** Retrieval is reasoning over trees, indexes, the
  association layer and lexical search. `similarity ≠ relevance`.
- **Only four source kinds: Markdown, PDF, TXT and EPUB — plus URLs.** No `.docx`, no images, no
  audio/video, and no archive reader: an EPUB is a book we read, `.zip` and `.tar` are still refused.
- **No credentials and no browser session.** The app never stores a login, reads your browser's
  cookies or drives YOUR browser. It does render a page locally with the optional **Lightpanda**
  engine (no session, no cookie jar, one process per page), so a JavaScript page gives up its text.
  A URL behind a login or a paywall is still reported as **blocked**, and the human may attach the
  page they can see (HTML or PDF); the URL stays the source's address.
- **No silent OCR.** Local OCR is supported; if it is unavailable and a PDF has no text layer, the
  source is flagged `unsupported_source`, never silently empty.
- **No rendered claim pages.** Clusters are associations, not documents: no cluster page, no cluster
  title, no cluster tag, never a destination. **Wiki pages are the deliberate exception**: they are
  user-authored Markdown with a title and tags.
- **No human authoring of CLAIMS.** The agent writes and maintains claims; the human may author
  wiki pages, curate sources and ask questions. API writing exists for tooling, not as the claim
  workflow.
- **Not a classic server.** Loopback only, no multi-user, no cloud, no sync in v1.
- **No crawling.** The agent fetches the URLs you give it, one at a time — or every page a sitemap
  you explicitly added declares, every article a feed announces, or every article the listing you
  confirmed declares (including the listing's own pagination, bounded by `capture.listing_max_pages`).
  It never discovers links on its own.
- **No external MCP servers in v1.**
- **No silent writes.** Every agent mutation goes through the same use cases as any other write.

## Ubiquitous language

**One word per thing, everywhere** — in the code, the log, the wire and the UI.

| Term | What it is | Where it lives |
| --- | --- | --- |
| **source** | An immutable input: a file, a PDF, an EPUB, a text file, or a URL snapshot. Addressed by its `hash`. A wiki page's representation is the one in-place exception (stable `WikiHash`). | `sources/<ab>/<cd>/<hash>.<ext>` |
| **hash** | A source's identity: the SHA-256 of its bytes (for a URL: of the URL). | the file name |
| **object** | A source's bytes in the store. | `sources/` |
| **wiki page** | User-authored Markdown with a title, tags and a stable ULID. Saving it writes/updates its source representation and runs the document pipeline from capture. | `wiki/<ab>/<cd>/<id>.md` |
| **snapshot** | A URL source's object: the page as it was fetched — or as the human attached it. | `sources/<hash>.md` |
| **wall** | Why a fetch did not return the page: a login, a paywall, a consent gate (`login_required`, `paywalled`, `consent_required`). Reported with the reason, never read, never distilled. A login form in the header of a page that carries a real article is navigation, not a wall. | the capture step record + `.meta` |
| **attached** | A URL snapshot the human supplied from their browser because the page is walled. It is part of the source's identity; the automatic refresh never replaces it, but the human may replace the file or try the URL again explicitly. | the source's record + `.meta` |
| **language** | A source's detected ISO 639-1 hint (ISO 639-3 when no 639-1 exists), stored in `<hash>.meta` and mirrored into the index. It tunes search, never filters a result. | `<hash>.meta` |
| **sitemap** | A URL source whose snapshot is a page list; it owns the page sources it declared (`origin: sitemap`, `parent_hash`). A sitemap is COMPLETE: a page that left it is removed. | `<hash>.meta` |
| **feed** | An RSS/Atom URL source whose snapshot is its item list; it owns the page sources its items point at (`origin: rss`, `parent_hash`). A feed is a WINDOW: a page that left it is kept, and only deleting the feed removes its pages. When the feed carries a post, that copy becomes the page's **provisional** snapshot (`from_feed`); the page is still fetched once, and a readable page that carries at least as much text replaces the copy — which completes the arrival instead of being an event (ADR 0008). | `<hash>.meta` |
| **listing** | A URL source whose snapshot is an ARTICLE LIST: a blog index or a newsletter archive whose repeated cards declare articles. It owns the articles (`origin: listing`, `parent_hash`). A listing is a WINDOW like a feed: an article that rotates out of its pagination is kept, and only deleting the listing removes its articles. Its pagination is walked ONCE (on capture, up to `capture.listing_max_pages`); a refresh reads page 1 only. It is never detected silently: the reader confirms the card list before the page becomes an owner. | `<hash>.meta` |
| **part** | ONE text-bearing node of a document: the unit the distill step derives. | the outline + `distill_parts` |
| **node** / **node id** | A place in a document's outline; the ADDRESS a claim cites (`0.1`, `2.3`). | `source_nodes` |
| **outline** | A document's structure: titles, summaries and REFERENCES into the readable text. | `sources/<hash>.outline` |
| **atom** | One claim as a FILE. | `atoms/<ab>/<cd>/<id>.md` |
| **claim** | What an atom says: one statement with provenance. "Atom" is the file, "claim" the sentence. | the atom's `claim` |
| **cluster** | A titleless group of related claims: the association the fourth step derives. It is a CACHE. | `clusters/<ab>/<cd>/<id>.meta` |
| **command** | One assistant request as a RECORD: the utterance, the criteria it was read as, and the **materialized set** it produced. Not a chat — one request, one GUI state. Short-lived: pruned after `assistant.retention`, so the address it hands out expires. | `commands/<ulid>.md` |
| **assistant** | The UI's command line: the field in the top bar (`⌘J`) and the button beside it. It reads a command into a lens + a filter + a set, and drives the open windows over SSE. It is **not a lens** and has no page. | the top bar + `?assistant=1` |
| **topic** | The SHELF a claim is filed under (`caching`, `llm-agents`): a flat, bounded name vocabulary, not the finest subject of the claim — that is what the claim says. A claim has exactly one. | the claim's `topic` |
| **shelf** | The bounded set of names a namespace files things onto (1,000 topics, 200 tags by default). The write resolves every proposed name onto it; a name is new only while the shelf has room. The **topics** shelf is written by the app itself when a vault predates it (the most used names, no model, no claim rewrite) and is what the derivation files against; the names already in use outside it are the long tail the **coarsening** files. | `vocabulary/<namespace>.md` |
| **vocabulary** | The canonical names of a namespace, its **shelf**, what it absorbed (the alias table), and the **broad tokens** learned from this vault for near-duplicate detection. Three namespaces: `topics`, `wiki-tags` and `source-tags`. | `vocabulary/topics.md`, `vocabulary/wiki-tags.md`, `vocabulary/source-tags.md` |
| **capture / outline / distill / cluster** | The four steps, in order. The first three are DOCUMENT steps (one source); cluster is the VAULT-LEVEL step (the whole vault). | `.meta` records |
| **run** | One execution of the pipeline, a query, a lint, a tag or a vocabulary pass. | `runs` |
| **job** | One piece of work in the queue: what it is, what it is about, whether it runs or waits. | Status → **Job Queue** |
| **gate** | The lock that keeps the steps apart: document steps share it, the cluster step (and a rewrite) takes it alone. | `sync.RWMutex` |
| **owed** | Work that is due but not started (a claim no cluster owns yet). | the Job Queue |
| **finding** | One result of a health check (lint). | `lint_findings` |
| **favorite** | The reader's star on a source or a wiki page: "this belongs to me". No lifecycle, no label, never a ranking signal. | the source record / the page frontmatter |
| **read later** | The reader's queue of sources. Open until marked done; otherwise a filter of the Sources list, ordered oldest entry first. | the source record + `?readlater=1` |
| **interest** | A standing rule the reader writes: terms that make a NEW source join the read-later queue. A strong match queues; a weak one is only a suggestion. | `interests/<slug>.md` |
| **seen watermark** | The instant up to which the reader has read a batch of the vault's activity: `sources_seen_at` bounds arrivals and the last real content change of a page, `asks_seen_at` bounds finished answers. ONE instant per batch, settled by opening that batch's list (Sources or Ask); the Start statistic summarizes both and settles nothing. Shared by every client. A record, not a cache. The arrival itself (`imported_at`) is a record in `<hash>.meta` too, so rebuilding `index.db` after a restore does not mark every source as new (ADR 0014, ADR 0018). | `.thought-keeper/reader/seen.md` |
| **automation** | A standing question: a vault record that starts an ordinary Ask at a wall-clock time (daily, weekly or monthly) in a stored IANA zone, keeps the answer as a saved Ask with its absolute window, and records its run state. It is not a pipeline step and not a lens; the manager is an overlay of Ask. | `automations/<slug>.md` |
| **updated** | A source whose stored page content was **replaced** after the source watermark (and that did not also just arrive). An event is the **body** moving: at least `max(capture.change_min_words, ⌈stored words × capture.change_min_percent / 100⌉)` word positions differing (a replaced word counts once) with an average length above `capture.change_min_word_length` (defaults 40 / 1 / 5), or the human refreshing that one source — never a **provisional** feed copy replaced by its page on the source's first fetch (ADR 0008), and never a **title** (a correction: the record and the snapshot's frontmatter are retitled and every outline reference shifts with the delta — no **updated** mark, no change record). Below the threshold the snapshot is KEPT, so the drift accumulates and a check that only saw a ticked counter, a typo or a reflow leaves no mark at all. The change time is a RECORD; the mark is a display rule in memory, like **new**. | the source's `<hash>.meta` + the Sources row |
| **change record** | What the last EVENT of a URL page did: the time, the title before and after, the word measurement, and a unified diff of the readable body. The reader's view is the **Changes** tab. | `sources/<ab>/<cd>/<hash>.changes.md` |
| **reconcile / reindex / cleanup** | The repairs: check records against the vault; rebuild the index from the vault; prune dead cluster members. At start a cluster record whose membership rows disagree is repaired in place from the record, not by a full rebuild (ADR 0013). Reconcile and reindex are buttons in Status → Vault; cleanup settles every cluster pass by itself. | Status → Vault |

**The URL is the truth about UI state — with one exception that is deliberate.** A command's address
names its record (`#/sources?command=<id>`), and that record expires; a link into an assistant
result therefore dies with it. Free text never enters an address. Named filters do, so "keep as a
filter" leaves an address that means the same thing forever.

**There is no claim page, no note and no dirty marker.** A cluster has no prose and no name, so
there is nothing to render or mark stale. A claim is read through the Claims lens. A **wiki page**
is a separate, user-authored artifact: it has a title and tags because a human wrote it, and it is
backed by a source representation so its prose follows the same capture → outline → distill path.

## The pipeline

Four steps, strictly separated, in this order: **capture → outline → distill → cluster**. The first
three are document steps (one source, per source) and never touch the association layer; `cluster`
is the vault-level step and may only run while no document step runs — in both directions. **Ask is
never gated**, and queries run **in parallel** (`pipeline.parallel_queries`): a question waiting for
a slow model does not hold the next one. A step may only run when every earlier step is `ok` (or
`skipped`, for a bookmark or a blocked URL), and a failure is a barrier. An **automation** is not a
step: it queues an ordinary Ask at its wall-clock time, so it is never gated and never held by a model
window. Details, state and scheduling: `docs/pipeline.md`.

- **Capture** makes the source readable locally (bytes are already readable for Markdown/text/URL;
  a PDF gets its text layer or OCR, an EPUB's chapters are read out of the container) and leaves a
  static snapshot. A URL is fetched over HTTP and, when the optional Lightpanda engine is installed,
  also rendered; the richer text wins and the app writes the Markdown in both cases. A URL that
  answers with a login,
  a paywall or a consent gate is **blocked**: reported with the reason, never read — and the human
  may attach the page they can see (HTML or PDF), which becomes the snapshot at the same URL address.
- **Outline** reads that snapshot and builds the hierarchical tree of parts; it never extracts.
- **Distill** runs the agent over one part at a time: one self-contained claim per statement, **in
  the configured claim language** (`language.claims`, default English), a topic from the shelf in the
  same language, provenance to a source node, then a sampled audit for statements left uncovered.
- **Cluster** prunes, attaches, graphs, splits, overlaps and writes titleless memberships. No model.

**The derivation keeps model windows.** `openai.blocked_windows` lists the UTC ranges in which no
derivation calls the model — outline naming, distill, summaries, source and wiki auto tags, the
vocabulary verbs. Nothing starts inside a window and a call in flight is cut at its boundary; the
run says `aborted` ("deferred"), keeps what it derived and resumes when the window opens. Ask and
the assistant stay allowed, as do capture and the cluster step, which use no model. The default is
DeepSeek's `01:00-04:00` and `06:00-10:00`; `[]` means around the clock.

A page or sitemap is refreshed once a week (`capture.refresh_interval: '168h'`), a feed and a listing
once a day (`capture.feed_refresh_interval: '24h'`). The cadence is a source's minimum age;
`capture.refresh_min_gap` (`1m`; empty = a burst) is the throughput of the **whole update path**: at
most one source is taken in per gap — a due check, a page a sitemap, feed or listing declared, a wiki
page's link, a feed's own copy, an inbox drop. Its fetch and its document steps (capture, outline,
distill, including the continuation runs of a long document) belong to that one turn; everything
after it waits for the next gap. The manual actions (a paste, a single add, the Refresh button, a
run, a reset) are not paced. An attached snapshot is never fetched by the
cadence, only by the explicit refetch of its source. A sitemap refresh reconciles its pages 1:1, a
feed refresh only adds, and a listing refresh reads its first page (new articles appear there first).
A URL the human added by hand is released from its page/sitemap/feed/listing, so it outlives its
former owner.

Derived things are caches (`outline`, `index.db`, `clusters/`); records are the truth (`<hash>.meta`,
`<hash>.log`, `<hash>.changes.md`, `atoms/`, `wiki/`, `vocabulary/`).

## Stack (locked)

| Building block | Choice | Rationale |
| --- | --- | --- |
| Language | Go 1.27 (pinned via `mise.toml`) | House standard |
| Module | `github.com/TheFranconianCoder/thought-keeper` | Repo remote exists |
| License | MPL-2.0 | see `LICENSE` |
| HTTP | `github.com/go-chi/chi/v5` (loopback, embedded) | PWA + JSON API, same origin |
| UI | Svelte 5 + Vite + TypeScript → `internal/web/dist` → `go:embed` | one binary, no CORS |
| Desktop shell | `github.com/gogpu/systray` (pure Go, zero CGO) | tray on Win/macOS/Linux |
| Agent SDK | `github.com/sashabaranov/go-openai` | native OpenAI SDK |
| Knowledge | `sources/` → `wiki/` + `atoms/` + `clusters/` | what was said, what the human wrote, what we believe, what travels together |
| DB | SQLite via `modernc.org/sqlite` | pure Go, no CGO |
| Migrations | `pressly/goose/v3`, `//go:embed migrations/*.sql` | append-only |
| Queries | `sqlc` (`engine: sqlite`) → `.../sqlc/dal` | generated |
| Lexical search | SQLite **FTS5** (`atoms_fts`, `source_nodes_fts`) | the lexical half of retrieval |
| Outline | per-source JSON next to the source (`<hash>.outline`) | derived, rebuildable |
| PDF text | poppler `pdftotext` | no CGO, no daemon |
| PDF OCR | poppler `pdftocairo` + `tesseract` | local |
| EPUB text | stdlib `archive/zip` + `x/net/html` + `html-to-markdown` | pure Go, no tool to install |
| HTML → MD | `go-shiori/go-readability` + `html-to-markdown` (incl. tables) + `x/net/html` | main-content extraction |
| Page rendering | `lightpanda` (optional, AGPL, never bundled) | the DOM of a JavaScript page |
| Config | YAML + `${ENV}` expansion | `config.example.yaml` |
| Frontmatter | YAML decoded only in the file adapters (`markdown`, `wiki`, `asks`) | keeps YAML out of the core |
| IDs | ULID, 16-byte `BLOB` | claims, clusters, wiki pages, runs; sources by SHA-256 |
| File watching | `fsnotify` + polling fallback | automatic derivation on a dropped source |
| Logging | `log/slog` (JSON handler) | stdlib |
| CLI | Cobra subcommands in the same binary | `app` · `open` · `add` · `query` · `lint` · … |
| Task runner | `Taskfile.yml` + `mise.toml` (+ `lefthook.yml`) | House standard |
| Tests | `go test ./...`, DB as `:memory:`, vault as a temp dir | fast |

**Deliberate non-choices:** any CGO dependency, any vector store/embedding, CGO OCR bindings, an
ORM, Postgres, Bleve/Lucene, an external search service, a web framework beyond chi, an MCP client
in v1, a native WebView.

## Architecture frame

Structure, layers, dependency rule and quality gates live in **`ARCHITECTURE.md`**. Short version:

1. Interfaces live next to the use cases, never next to adapters.
2. Use cases receive and return partials/DTOs, never raw entities.
3. Dependencies point **inward only**: `api/`, `infrastructure/` → `core/`. `core/` imports the
   standard library and nothing else.
4. Wiring happens only in `cmd/thought-keeper` and `internal/registry`.
5. **Two layers plus associations:** `sources/` immutable; `wiki/` human-authored; `atoms/` claims
   (source of truth); `clusters/` derived. Indexes, trees and cluster records are rebuildable.
6. Handlers and repositories stay dumb; time only through `Clock`; errors are sentinel types. A
   `SaveAtom` is authoritative for its provenance; a `SaveCluster` replaces its membership.
   Provenance is resolved **before** a write touches anything.
7. `dal/` is generated; migrations are append-only; one repository per entity.
8. **The agent is a use case; the model is an adapter.** The core never imports `go-openai`.

## Structure

```
cmd/thought-keeper        binary: app, CLI verbs
internal/app              lifecycle, pipeline schedulers, gate, tray, single instance, port
internal/registry         the one place that wires concrete adapters
internal/api              router/, handlers/, payloads/
internal/web              embeds the built PWA
web/                      Svelte PWA sources (task web:build → internal/web/dist)
internal/core/entities    domain types
internal/core/markdown    pure: titles, slugs, code quoting, topic/tag normalization
internal/core/textmatch   pure: folding, word families and term matching (search + interests)
internal/core/interests   pure: the interest signal bands and their evidence
internal/core/schedule    pure: a rule's occurrences, next run and absolute window
internal/core/tree        pure: tree shape, node addressing, matter filter, rendering
internal/core/usecases    use cases; interfaces/; agents/; partialentities/
internal/infrastructure   config, objects, atoms, wiki, clusters, markdown, extract, tree,
                          persistence (sqlc + migrations), gateways, langdetect, asks,
                          vocabulary, interests, sourcemeta, sourcelog, favicons, vaultgit, idpath, ...
internal/types            sentinel errors
internal/version, internal/logging
.opencode/skills/release  the release skill: preflight, notes, binaries, tag + gh
```

## Application model

Thought Keeper is a **desktop application**. The PWA and the CLI are entry points into one running
instance, not clients of a server you operate.

- **One binary, launched by the user.** It brings up the in-process services (HTTP on loopback, the
  watcher, the agent) and a **tray icon**. There is **one UI: the PWA**. On start the app hands the
  address to the operating system, preferring the installed PWA's own launcher; `--no-open` only
  logs it, `--headless` skips the tray and the open.
- **Single instance.** A second launch cannot take the vault flock; it reads the runtime endpoint,
  pings the running instance (`GET /api/v1/status`) and opens that instance's UI (exit `0`). The UI
  itself owns the one-window rule (a BroadcastChannel election).
- **Port discovery.** The HTTP port is fixed or ephemeral; the running instance writes its address
  and a lock to a runtime file so the CLI finds it.
- **Loopback only, no token, no CORS.**
- **The API serves before the vault is ready to be written.** A start that finds the index
  inconsistent rebuilds it in the background: the server is already up, reads answer from the vault,
  and every mutation is refused with `503 repairing` until the rebuild is done. The rebuild reports
  its progress (`repair` in `/status` and `/pipeline`, a bar on the Status lens); the workers that
  write start only afterwards.
- **Graceful shutdown.** Quit finishes or aborts running runs, flushes the index and releases the
  vault lock.
- **The tray is pure Go**, zero CGO. Autostart is opt-in.

## Vault in one look

```
<vault>/
├── index.db          # SQLite: FTS5, derived counts (rebuildable)
├── vault.yaml        # settings that belong to THIS vault (optional, record)
├── inbox/            # drop zone; the watcher intakes files into sources/
├── sources/          # immutable, content-addressed (object + sidecars)
├── wiki/             # user-authored Markdown pages (source of truth)
├── atoms/            # one claim per file (source of truth)
├── clusters/         # titleless associations (derived cache)
├── vocabulary/       # canonical names + aliases: topics.md, wiki-tags.md, source-tags.md
├── interests/        # the reader's standing rules (<slug>.md, records)
├── automations/      # the reader's standing questions (<slug>.md, records)
├── asks/             # saved Ask conversations (<run-id>.md)
├── commands/         # the assistant's requests (pruned after a week; git-ignored)
├── .thought-keeper/  # app state, hidden: favicons/ (derived), reader/seen.md (both seen watermarks)
├── .trash/           # deletions (trash, not delete)
└── (.git/ if you version the vault — the app keeps .gitignore current)
```

The layout, the sidecars, the per-source log and the frontmatter of atoms, wiki pages and cluster
records are specified in **`docs/storage.md`**.

## Working agreements

- **The docs are part of the change.** A new step, file, endpoint, config knob or operating rule is
  documented in the document that owns it (see the map above) in the same change. A decision that
  changes a rule changes this document first, then the code.
- **All repository artifacts are written in English** — code comments, docs, commit messages.
- **Do not commit on your own initiative.** Commits are made by the user; a requested commit message
  follows Conventional Commits, present tense, no Markdown.
- **Releases are cut from `main` with the `release` skill** (`.opencode/skills/release/`).
  `release.sh` builds the five binaries (linux/amd64, linux/arm64, darwin/amd64, darwin/arm64,
  windows/amd64), stamps the version in, uploads them with `SHA256SUMS` and publishes the notes,
  mirroring the tag locally. It never commits and never moves a tag. `release-commit.sh` remains
  only for the source-only history before the first binary release.
- **Errors are sentinel types** from `internal/types/errors.go`, mapped to the wire once.
- **An ignored error says why.** `errcheck` runs with `check-blank: true`, so `_ = f()` is not a way
  out: either handle the error or mark the line `//nolint:errcheck // <reason>`. The reason names the
  category (a close, a trash move, the index as a light), never "lint".
- **No silent writes and no invented records.** A failed step is recorded; a dead link is listed;
  an unavailable OCR path is flagged, never silently empty.
- **The vault is the truth.** The index is a cache; `reindex` and `rebuild-trees` rebuild it from
  the files. An index from another shape is reported, never rebuilt behind the user's back.
- **Run `task check`** (modernize → format → lint-fix → unit + integration tests → sqlc:verify →
  web:check) before calling work done.
- **New open work belongs in `TODO.md`**, not in a comment that nobody reads.

## Devlog / studio coupling

- Devlog: `../../studio-page/src/content/devlogs/thought-keeper/<nn>-<nn>.mdx`, with frontmatter
  `title`, `description`, `refCode` and `pubDate`. The series exists and is written in order — one
  entry per chapter, in the first person and in English; a new chapter is a **new entry**, never a
  rewrite of an earlier one.
- **Never generate the project logo with AI**: `design/pictograms/thought-keeper.svg` is the source
  of truth; re-render with `task pictograms -- --only thought-keeper` in `studio-page`.
- **The app icons are the pictogram reframed as a squircle** (a quartic superellipse,
  `x⁴ + y⁴ = r⁴`); `web/icons/pictogram.svg` is the artwork source, `web/scripts/render-icons.mjs`
  derives everything. `internal/web/dist/*` is a build output — never edit it there.
- Bumping a cached asset (an icon) means bumping the service worker's cache name in
  `web/public/sw.js`.
- The studio-page description and this document must stay consistent. The studio-page update is the
  separate final step after a code refactor.
