# Thought Keeper — the pipeline

The four steps, their state, how they are scheduled and how a source's progress is shown. The
domain reference is `AGENTS.md`; the files each step writes are described in `storage.md`; the
domain entities and the index schema in `data-model.md`.

## 1. The model

Four directories, three layers and one association:

- `sources/` — immutable, content-addressed inputs. One source is one object plus its sidecars.
- `wiki/` — user-authored Markdown. The one prose artifact a human owns; its source representation
  is derived and reprocessed like any other source.
- `atoms/` — one claim per file. The claims are the truth. A claim carries a flat `topic`, a `type`,
  a `status` and its provenance (source hash + node id).
- `clusters/` — titleless groups of related claims. A cluster is a **cache**: it can be rebuilt from
  the claims, has no prose, no title and no tags, and is never a destination in the UI.

A cluster is visible only as a claim's **peers** (Claims detail view). There is no cluster lens.

## 2. The steps

| # | Step | What it does | Scope |
| - | ---- | ------------ | ----- |
| 1 | **capture** | Take the source in and make it readable locally: Markdown and text are read, a PDF gets its text layer (or OCR), a URL is fetched. The result is a **local, static snapshot**. | per source |
| 2 | **outline** | Build the hierarchical outline of that snapshot: how the document is structured, part by part. | per source |
| 3 | **distill** | Turn the outline into **atoms**: one claim per atom, with a topic from the shelf, its type and the source node it came from. | per source |
| 4 | **cluster** | Group the claims into **titleless clusters**. | over the whole vault |

`capture → outline → distill` are the **document steps**: they run for ONE source, one after the
other, and they never touch the association layer. `cluster` is the **vault-level step**: it is the
one place where claims from different sources meet, and it may only run while **no document step
runs** — in both directions. **Ask** (a query) is never gated and runs in parallel: up to
`pipeline.parallel_queries` questions are answered at the same time.

### 2.1 capture (per source)

- Markdown, text and a URL snapshot: the bytes are already readable; intake stores them and capture
  is done. The title is determined here (declared title → first heading → file name → hash).
- **A source also carries the date it declares for itself**, and capture is where it is found. For a
  URL the layers are tried in order and the first hit wins: the **feed item's date** when a feed
  announced the page (`feed`), the page's **declared metadata** — JSON-LD `datePublished`,
  `article:published_time` and their kin (`meta`) — a **`<time datetime>`** element (`time`), and
  finally a **full date under the title** (`text`); a modification date is never read as a
  publication. A wiki page's representation carries the page's last edit (`wiki`). The date lives in
  the source's `<hash>.meta` record with the layer that found it, is mirrored into the index, and a
  reading that finds none never wipes a known one. It is **not** the arrival time: `imported_at` is
  when the vault received the source, and only it decides recency and windows.
- A URL whose response is a sitemap (`<urlset>` or `<sitemapindex>`) is stored as a parent source
  whose snapshot is the page list; its URLs are claimed with the sitemap as owner and fetched in the
  background. Outline, distill and the association step are skipped for the sitemap itself — its
  children carry the prose and the claims.
- A URL whose response is an **RSS/Atom feed** (RSS 2.0, RSS 1.0/RDF, Atom) is stored the same way:
  a parent source whose snapshot is the **item list**, and every item's page is a URL source owned by
  the feed (`origin: rss`, `parent_hash`). Feed sources are marked `rss: true`; outline, distill and
  the association step are skipped for them.
- **A page that lists articles is a listing.** A blog index or a newsletter archive has no feed: its
  snapshot is the cards it renders. The app detects **repeated article-shaped links** (a title in a
  heading — an `<hN>` or `role="heading"`, which is how a script-built card marks its title —, a date
  on the card, or a shared path prefix; a MAJORITY of the block, so one "all posts" tile beside
  twenty cards does not undo them) and offers the page to the reader as a
  listing. A card is the BLOCK, not the anchor: a grid whose tile is an empty overlay link
  (`<a class="…-absolute"></a>` beside the title, as a Webflow blog index renders it) lends the
  link its heading, its date and its text, and **navigation is never a card** — `<nav>`, `<header>`,
  `<footer>` and anything with `role="navigation|menu|menubar|search"` (or `aria-hidden`) is the
  page's furniture, however card-like its tiles. The rules read the document the TEXT came from —
  the rendered DOM when the browser read more — so a card grid a script builds is found like one the
  server sends. A **pager is its words AND its address**: a link worded "Read more" that points at an
  article is the card's link, and only the same words on another page of the list (`?page=2`,
  `/page/2`) are the pager — otherwise every card whose link says "Read more" (the commonest card
  label there is) would be dropped. The same goes for the readable text: the list is the page when
  that text is short (readability found no article) or when it carries the cards — their addresses,
  or their titles (a kept card grid is headings and no links at all). Nothing is reclassified
  silently: the page is stored as it was and the answer carries how many cards were found; confirming
  it (`POST /api/v1/add` with `listing: true`) makes it an owner. The articles become URL sources
  (`origin: listing`, `parent_hash`) and the listing's snapshot is the **rendered list** —
  readability throws a card grid away, so a card grid is never distilled as prose. An article is
  stored **without its query string**: a card's link carries parameters that say how the reader
  arrived (`?utm_source=…`, `?ref=…`), not which article it is, and dropping them lets two cards for
  one article dedupe to one source. A feed item, a wiki link and a URL the human added by hand keep
  their query — there the address was given on purpose.
- **The initial capture walks the pagination; a refresh does not.** A listing is read page by page —
  first the document's own `<link rel="next">` in the head (a pager needs no visible anchor), then an
  anchor whose `rel` is `next` or whose text or `aria-label` is a pager word ("load more",
  "older posts", "See older articles" — a leading "see"/"view"/"show" is the site's verb, not part of
  the word) — and whose address is a pager, a number under `page`/`paged`/`offset`/`start` or a
  namespaced `…_page` query, up to `capture.listing_max_pages` (default 100); each page's cards are
  claimed and fetched, and the listing's snapshot is rewritten after every page. A page whose plain
  response declares no
  cards — or no pager — is rendered before the walk gives up, so an archive a script builds is walked
  like any other. A refresh reads **page 1 only** — a blog
  index and a newsletter archive are newest-first, so a new article is always there — and merges it
  into the articles the listing already declares. A listing is a WINDOW like a feed: an article that
  rotates out of the pagination is kept, and only deleting the listing removes its articles. The walk
  follows the links the pages DECLARE (the head's `<link rel="next">`, a pager anchor): a "load more"
  button that only fetches more cards over XHR is not clicked, even though the page itself is
  rendered.
- **The article is not the page's rails.** Readability keeps the sections a page hangs beside its
  text — a list of the members who liked a post, a grid of an author's books, a tag cloud — and
  distilling them would write claims about usernames and counts. So a page's **link rows** are
  dropped before its text is written: a group of at least eight rows of one shape whose rows are
  link lines rather than sentences (an anchor, at most sixty words, at least half of them inside the
  anchors). A card grid survives — a card is a link or two and a paragraph of its own, so the words
  are the bulk of it — and a page whose text would fall below two hundred characters keeps its rows:
  a directory of links is still a page. This is why a page of one paragraph and ninety member rows
  reads as the paragraph, not as ninety names.
- **A page is read twice when a browser is installed.** The plain HTTP response and — with the
  optional Lightpanda engine — the rendered DOM both go through the same converter, and the **richer
  text wins**: rendering ADDS what scripts build (a JavaScript page's prose) and can also LOSE text
  (a site whose scripts rebuild the article), so neither reading is trusted blindly. The DOM is taken
  after the page's network settles (`browser.wait_until`, `networkidle` by default): `load` would dump
  the empty shell of a single-page app. The snapshot's
  frontmatter names the engine (`rendered: lightpanda`) when the text came from the DOM, the source
  log records the choice, and a page the engine cannot render is read from the response exactly as
  before. The engine is a TOOL like poppler: optional, never bundled, reported in Status — Windows
  has no build and keeps the plain read.
- **A feed, a sitemap or a listing is a LIST, not a document.** Its capture is the fetch that produced
  the list; outline, distill and the association step do not apply and are recorded (and shown)
  `skipped` — grey lights, never pending. The document pipeline never queues a step for a list: it has
  no parts and no claims of its own. The source page offers **Refresh** in place of Capture/Outline/
  Distill/Reset, and the API refuses a document run with `conflict`. Its children carry the prose.
- **A feed that carries the post solves the JavaScript page.** Many feeds include the article itself
  (`content:encoded`, Atom `content`). The item's copy becomes the page's **provisional** snapshot —
  marked `from_feed` with the feed it came from — so the source is readable immediately. The page is
  still fetched once in the background (the queue job is never lost: a copy's `url_checked_at` is
  empty, so the hourly pass retries it). A readable page that carries at least as much text replaces
  the copy and clears the marker; a page that is unreadable, walled, fails, or carries less text
  leaves the copy. The same rule applies on the weekly pass.
- **A sitemap is complete; a feed and a listing are windows.** A refresh is a 1:1 reconciliation for a
  sitemap and for a wiki page's links: a page that disappeared from the list is removed from Sources.
  A feed and a listing only ever EXTEND: a page that disappeared from them stays — and only deleting
  the owner removes its pages. A listing's pagination is a guess about a layout with a cap, so a
  misread on refresh must never delete knowledge. A page that leaves a complete list (a sitemap) is
  removed **unless another owner still declares it** — then it is re-homed to that owner and keeps
  its claims. This is why they are different origins and not one
  "parent" kind.
- **A manual addition wins.** A URL the human adds by hand is INDEPENDENT: if a wiki page, a sitemap,
  a feed or a listing had claimed it first, the addition releases it (the record's origin is cleared),
  so deleting the owner no longer deletes it. A URL that a page or a list declares later never takes
  an existing source over.
- **Two URLs that differ only by a trailing slash are one source.** Existence checks (wiki save,
  sitemap/feed/listing claim, re-add) compare `entities.URLKey` — path trailing slash and fragment
  ignored. The stored address stays the URL as it was given, except a listing's article, whose query
  is dropped (see above).
- **A URL that does not answer with itself is `blocked`, not a failure and never content.** A login  wall (`401`/`403`, a redirect to a sign-in, a password form **on a page without substantial article
  text**), a paywall (a teaser instead of the article) and a consent gate are named as such
  (`login_required`, `paywalled`, `consent_required`) and recorded where the reader sees them: a red
  capture light with the reason, the `wall` key in the snapshot's frontmatter and in the source's
  metadata, a line in the source's log. A login form in the header of a readable article is
  navigation, not a wall: the detector measures the article text outside navigation and forms before
  it calls a password field a gate. Outline and distill are recorded **skipped** — for a URL source
  the intake IS the capture, so without that the outline would build a tree out of a login form and
  distill would write claims about the gate. A page that was readable once **keeps its snapshot**
  when a later fetch is walled or yields no readable text: the fetch describes the check, not the
  bytes.
- **The human may attach the page.** The app does not authenticate and does not read your cookies;
  the human is already logged in, in their browser. Saving the page (HTML or PDF) and attaching it to
  the URL source (`POST /api/v1/sources/{hash}/attach`, `thought-keeper attach`) stores it as that
  source's snapshot at the same address and re-arms outline and distill. The record marks the source
  `attached` (with the file's name and SHA-256), and the automatic refresh **never overwrites an
  attached snapshot** — a login page is not a correction of the article. The source page can
  **replace** the file (a new attach; the old derivation is reset) or **try the URL again**
  (`POST /sources/{hash}/refetch`): a readable page replaces the snapshot and clears the marker (a
  changed text also resets the old derivation), a wall or a failure keeps the attachment.
- **A collected link is re-read on demand.** A bookmark (a page that gave too little text: a
  JavaScript app, a video) is otherwise left alone by the cadence — only its HTTP status is checked.
  The same `refetch` call re-reads it: a page that is readable now (often because the browser
  rendered it) replaces the collected link, clears the marker in the record, index and identity and
  resets the derivation so the page is outlined and distilled; a page that stays thin leaves the
  link exactly as it was.
- **A page or sitemap is refreshed once a week, a feed and a listing once a day**
  (`capture.refresh_interval: '168h'`, `capture.feed_refresh_interval: '24h'`), manually at any time. The cadence belongs to the
  source (`url_checked_at`), not to the process. The cadence is a source's **minimum age**; the
  **throughput** of the whole update path is `capture.refresh_min_gap` (default `'1m'`, empty or `0s`
  = a burst). One source is **taken in** per gap: a due check (the one that has waited longest,
  chosen by the index and judged due by one predicate in the refresher), a page a sitemap, feed or
  listing declared, a wiki page's link, a feed's own copy, or an inbox drop. Its fetch and its
  document steps (capture, outline, distill — including the continuation runs of a long document)
  belong to that turn, and everything after it waits for the next gap; a sweep over N sources
  therefore takes N × gap, which is the price of being polite to the sites (and of a small machine).
  The manual actions — `POST /api/v1/refresh-urls`, the per-source refresh, the Refresh button, a
  single add, a pasted batch, a run, a reset — ignore the gap and act at once. Attached
  sources are not fetched by the cadence; an explicit refetch may try one, and a walled normal source
  is attempted again on the same cadence, because it may become readable. A bookmark is not re-read
  automatically: it is a collected link until the reader says "try the page again". A pass that runs
  out of time stops where it is: the sources it did not reach keep their old check time, so the next
  pass finds them still due.
- **A changed page is not a new source.** When a refresh REPLACES the snapshot — a normal page above
  the threshold, a feed copy replaced by its page, a cleared wall, or a page the human refreshed —
  the **outline is rebuilt** under the exclusive gate. The
  rebuild keeps the derivation: a node whose text is unchanged keeps its claims, a node whose text
  changed or vanished loses them and is re-armed, and a new node is derived. "Unchanged" has two
  tolerances: a reflow keeps the normalized text hash, and otherwise a part keeps its claims while at
  least 99 % of its words survive (a typo fix, or one changed word in a long paragraph). A paragraph
  where more changed is derived again.
- **A retitle is a correction, not a change.** A page whose title moved while its readable text did
  not is not replaced by the refresh: the pass reports the correction (`retitled`), the app applies it
  under the **exclusive** gate, and the use case writes the `title:` line of the snapshot's
  frontmatter and the source's record. The body stays byte-identical, so the drift, the node texts and
  the claims are untouched; because a node's text is an absolute range into the snapshot, every
  reference shifts by the frontmatter's delta with it (a range that cannot be re-anchored is marked
  `pending` and the rebuild repairs it). No `changed_at`, no `<hash>.changes.md`, no **updated** mark,
  no cluster pass, no outline rebuild and no model call follow. An empty title never corrects — the
  URL fallback is not a rename — and a bookmark, sitemap, feed or listing is never retitled
  (`docs/adr/0012-the-title-is-a-correction-not-an-event.md`).
- **Only a MATERIAL change is an event.** The threshold decides what the refresh DOES, not only what
  the reader sees: a change below it does not touch the stored snapshot at all (see
  `docs/adr/0003-the-snapshot-moves-only-on-an-event.md`) — apart from the provenance handovers in the
  next bullet, which are about where the bytes came from, not how far the text moved. The stored bytes
  are the baseline of the derivation — the outline's node text is a byte range into them — so keeping
  them keeps the outline,
  the claims and the search index coherent, and the drift ACCUMULATES: the next check measures the
  fetched page against the stored one. An event replaces the snapshot, rebuilds the outline under the
  exclusive gate (a node whose text survived keeps its claims; a reflow keeps the normalized hash; a
  part keeps its claims while at least 99 % of its words survive), re-arms the changed parts, moves the
  change time, writes the record and asks for a cluster pass. The **body** decides it: at least
  `max(capture.change_min_words, ⌈stored words × capture.change_min_percent / 100⌉)` word positions
  differ (a replaced word counts once) and those words average more than
  `capture.change_min_word_length` characters (defaults **40 / 1 / 5**) — a ticking date, a view
  counter, a typo or a reflow is not an event, and costs a check and a log line, never a model call.
  `capture.change_min_words: 0` turns the rule off; `0` percent turns off only the share. A human
  attachment, a cleared wall, a feed copy replaced by its page **after a check**, a collected link
  that became a page, and the per-source **Refresh** button (the human asking for that one page) are
  always events — the **provisional** copy is the one exception, below. The
  refresh writes **`<hash>.changes.md`** for a material change only: the time, the title before and
  after, the measurement, and a unified diff of the readable body (see `docs/storage.md` §3a), which
  the source page shows in its **Changes** tab. A
  **human-attached** snapshot is still a full reset and always an event: the human replaced the bytes
  by hand, and the new bytes are the reader's own answer — the record says what the attachment
  replaced. A title that moved alongside such an event is written into the record with it.
- **A provisional feed copy is not an event.** A feed's copy is replaced by its page on the source's
  FIRST fetch — that replacement is a provenance change and happens whatever the difference is, so the
  bytes are the page's and the outline is built from them — but the reader never had the copy as this
  source's text, so it **completes the arrival** instead of editing a page: no change record, no
  change time (the arrival stays the row's activity), no cluster pass, and the same holds when the
  human's **Refresh** catches a copy inside that first turn. The source log still names the
  handover. A first fetch that FAILED writes the check time and keeps the copy, so the source is no
  longer provisional: a later replacement replaces text the reader has had for a whole check and is
  an event again (`docs/adr/0008-the-provisional-copy-completes-the-arrival.md`).
- PDF: extract the text layer with poppler; OCR a page that has none (`pdftocairo` + `tesseract`).
  Write the readable rendering to `sources/<ab>/<cd>/<hash>.capture.md`, with one
  `<!--part …-->` marker per part.
- EPUB: read the container in pure Go — `META-INF/container.xml` → the OPF package → the **spine**.
  Each spine document is one **chapter** (level 1, its own page number); its headings hang under it
  (level 2 and deeper), and its title comes from the book's table of contents (`nav`/NCX) or its first
  heading. `dc:title` and `dc:language` are the document's declared title and language — they beat the
  file name and the detector. Images and navigation are dropped, and the count of dropped images is
  written into the source's log. A DRM-encrypted book, a book with no readable text and a container
  that is not an EPUB are `unsupported_source`, never silently empty. Font obfuscation is not DRM.
- **The extractor takes the object whole** (`[]byte`, not a reader): every format needs all of it
  anyway — a PDF goes to poppler on stdin, text is split into parts — and a reader only ever
  invited a second private buffer. The Markdown parser accumulates part bodies in a builder, not
  by appending per line, so one document costs its text once, not its text times its lines.
- A failed capture blocks the outline; a scanned PDF with no OCR available is `unsupported_source`,
  never silently empty.
- The step is recorded in `sources/<ab>/<cd>/<hash>.meta` and appended to the source's own log.

### 2.2 outline (per source)

- **Reads the rendering; never extracts.**
- **A collected link is not a document.** A bookmark and a blocked URL have nothing to outline: the
  step is recorded `skipped` and a rebuild is a no-op (a tree built from a login page would look like
  knowledge about the page). For a bookmark the record also carries `distill: skipped · bookmark`, and
  that entry is what keeps the source out of the vault-wide barrier — so a rebuild writes it back when
  it is missing, and a reset restores it instead of leaving the link looking like a document whose
  outline is owed.
- `tree.ParseRendering` produces exactly the parts the bytes produced; the tree builder shapes them
  into nodes and writes `sources/<ab>/<cd>/<hash>.outline`.
- The sidecar stores structure and **references** (byte ranges + text hash), never the text.
- The model is asked for the **document title** only; node titles come from headings and node
  summaries are deterministic previews.
- Navigation blocks (a short breadcrumb/menu of links and list markers) are not parts.
- A rebuild is compared with the previous tree: a node that kept its id and text keeps its claims; a
  changed/new/gone node loses them and is re-armed (`incomplete/tree_changed`).

### 2.3 distill (per source, per part)

- One part = one text-bearing node. `pipeline.parallel_parts` parts run at once,
  `pipeline.parts_per_run` bounds one run.
- The agent answers with the claims of that part as JSON (`topic`, `claim`, `body`, `type`,
  `nodes`). The app writes the atoms; a claim that names no node inherits the part. The topic is
  resolved at the write: an alias wins, a spelling of an existing name is mapped onto it, and once
  the shelf is full the best fitting IN-BAND name wins (a catch-all or a thin name is never a target, ADR 0009)
  — a mapping is logged as `topic_mapped`.
- The agent then audits the part: every statement not covered by a claim is written, or `COMPLETE`
  is answered. The audit is a **sample** (`pipeline.audit_every`, default one part in four): a part
  that produced no claim is always audited, and so is a long text that produced fewer than one claim
  per 1,500 characters. The sample is taken over the part id, so it is stable across re-derivations.
  It was 32.5 % of every token a measured morning batch spent.
- Only `done` parts are skipped next time. A cut-off answer is continued; still cut off →
  `incomplete/truncated`. No claim and no audited completion → `incomplete/no_claims`. An audited
  zero-claim part that is document metadata or a link list → `done/source_relative`.
- An `incomplete` part is derived again after its own atoms are dropped.
- A reset starts at step 2: claims, tree, part records and log go; the source stays.
  `distill {reset:true}` also re-runs capture.
- The tool contract and prompt rules are in `agent.md`.

**After a complete distill** the source earns a **summary**: a run of its own (`op=summary`) writes
`<hash>.summary.md` from the claims (and the outline's shape), in the configured summary language
(`language.summary`, default English), and the Summary tab shows it. The same answer carries the
source's **auto tags** — both are decided from the same claims, so asking twice was a request and
~7k input tokens per source for the same evidence. It is
not a step: it never gates the pipeline, and a slow model only delays the overview. A source whose
distill is not `ok` is refused — a summary of a half-derived source would describe a moving target —
and a RESET is not a completion either: it removes the old summary and schedules no new run. A
source that correctly produced **no claims** (a cover, a link list) gets a one-line honest file
without a model call, so it stops being owed. While the consistency job fills a backlog, Status shows
how many summaries are **missing**, **queued** and **running**; a completed one leaves the backlog
immediately. The backfill is fed from the **whole backlog** the walk has measured — not from the one
slice the tick happens to look at, which makes the budget per slice (and therefore per walk) — and it
is a **watermark, not a rate**: four summaries are kept queued or running, every finished run hands the
worker the next one, and the rest of the queue stays free for the Summary tab's Generate button. The
rate is the one worker's own (an overview takes a few seconds). The number itself is the last completed
walk swapped in when it ends, so it does not dip to "what the first slice found" while a walk runs, and
a run that failed leaves the backlog too: a deterministic failure waits for the next walk instead of
being retried every minute.

**A complete distill also earns a source's AUTO TAGS**: 3–6 coarse labels for the Sources filter,
kept apart from the human's. They are written by the summary run above; the tag worker stays as the
backfill for a source whose summary has not run yet (and for one that was never tagged:
`auto_tags_at` in the record/index is the marker), kept topped up two at a time — the rest of that
worker's queue belongs to wiki pages. A reset clears the derived labels; the next complete distill writes new
ones. The human tags are records and survive both.

**A source is also read against the reader's INTERESTS** at every point that can reveal evidence:
when it arrives (a bookmark will never be distilled), when capture knows its title and language, when
the outline writes the real title, and after a complete distill (now the claim topics and claim texts
exist). The pass has **no
model, no gate and no run row of its own**: it compares the source's topics, claims, title and labels
with every enabled rule in memory, and a STRONG match writes the read-later mark into the source
record. It looks forward only: a source that arrived before the rule existed is never queued by it;
the editor's explicit checkbox is the one backfill. The work runs on a small queue `interestQueue`
beside the tag worker, so a sitemap that adds forty pages does not start forty matchers at once.
Nothing is written into the source's tags, its claims or the index's derived values — the match is
computed on demand wherever it is shown, which is why editing a rule never leaves stale memberships
behind.

### 2.4 cluster (over the whole vault)

Deterministic, no model. Inputs: the claims no cluster owns yet and the existing memberships.

1. **Prune** members whose claim vanished; remove a cluster that loses all of them.
2. **Attach** a free claim to an existing cluster when the cosine between its content vector and the
   cluster centroid is at least `cluster.attach_min_score`. This is the incremental step: without
   titles, content similarity is the only evidence that a new claim belongs to a group.
3. **Graph** the remaining free claims: sparse IDF-weighted neighbours (`neighbor_k`,
   `min_claim_score`), merge gates (`merge_min_internal`, `merge_min_gap`,
   `cross_topic_min_edges`), split at the weakest bridges (`split_min_core_size`). A group that
   still spans more than `topic_span_limit` topics is cut by its flat topics; a group above
   `max_cluster_claims` is split by similarity.
4. **Overlap**: a claim with real edges into several cores may belong to several clusters
   (`overlap_max`), but only with at least `overlap_min_edges` edges and centroid similarity
   (`attach_min_score`). The size cap is enforced after overlap.
5. **Write** one `clusters/<ab>/<cd>/<id>.meta` per cluster and its `cluster_atoms` membership.
6. **Settle**: refresh the findings (the cleanup pass), so a finished pass leaves no dead
   membership.

The pass runs only while no document step runs, and it is the only writer of the association layer.
It has no model: a broad group is split deterministically, not reviewed by a prompt.

**What the pass costs, and why it is shaped this way.** Attaching one free claim scores it against
every existing cluster, so the pass walks the whole claim corpus — but as a STREAM: one id-ordered
page walk folds the document frequencies, every cluster's centroid sum and the free set itself out
of the claim texts, keeping only what the pass truly carries (the free claims and compact per-cluster
term entries). A page of claims is tokenized, folded in and dropped; the vault is never materialised
as objects. The term vectors are interned (one string per TERM, not per claim) and held as flat
sorted arrays, not a hash map per claim: the map shape cost ~3.8 kB per claim and, with 170k claims,
~900 MB for a pass that had 135 claims to place. The centroid sums of existing clusters are
construction sites: once the norms and the posted top terms exist, the full maps are gone. The same
claims and settings must always produce the same memberships — the golden fingerprint in
`cluster_golden_internal_test.go` is that promise, and the pass logs its heap peak at the end. The
accumulation order is FIXED: term ids are interned in sorted order and every group sum is a sorted
sparse vector, never a hash map, so a run is bit-reproducible — not merely "the same decisions most
of the time".

**There is no model in this step**: no naming, no review, no title, no tags. A cluster is never
split by size alone except the hard `max_cluster_claims` cap, which is a guard against a failed
merge, not a target. **Identity is the claim, never a title.**

## 3. Where the step state lives

- **`sources/<ab>/<cd>/<hash>.capture.md`** is what step 1 leaves behind for a source whose bytes
  are not readable (a PDF, an EPUB). Only such a source has one.
- **`sources/<ab>/<cd>/<hash>.meta`** (JSON) records what one source IS (`kind`, `url`, `bookmark`,
  `language`, `origin`, `wiki_page`, `original_name`, title, favicon/content references, `attached`
  with the file it was attached from) and what it has been through: capture/outline/distill (state,
  timestamp, detail, error) and the part records. It is the **truth**. The cluster step is not in
  the file: it runs over the whole vault, so per source it is derived from memberships.
  The language hint is detected at intake/capture when the text allows it (long texts are sampled
  in windows across the document); the outline fills a missing hint from the document, and the
  consistency job backfills legacy or code-heavy sources from their outline titles and summaries.
- **`clusters/<ab>/<cd>/<id>.meta`** is a cluster record: `id`, `atoms`, `signature`, `created`,
  `updated`. It is a **cache** (re-derivable from the claims), not a record of history.
- **`distill_parts`** in the index mirrors the part records, so the list view can answer "which
  steps is this document through?" without opening a file per row.
- **`sources.steps`** is the mirror of the file; `reindex` rebuilds it from the files.

**The order is enforced, and a failure blocks what follows.** A step may only run when every step
before it is `ok` (or `skipped`, for a bookmark, a blocked URL or a feed/sitemap/listing). The rule is one
function (`entities.StepSet.Ready`) and one lock (the gate). The scheduler is `App.pumpPipeline`; the
workers re-check the barrier on the way in.

**A failure is over for its source, not a barrier for the vault.** One page that cannot be read must
not stop the cluster pass for every claim: a failed step counts as *through* for the barrier, while
the source itself cannot reach a later step (the pump skips it) until it is repaired. Its retry is
the retry scheduler's job, bounded by the stall guard.

**A collected link is not a document and never holds the barrier.** A bookmark's outline and distill
are `skipped · bookmark` in its record — the record, not the grey light the payload paints over it, is
what the pump reads — and the barrier counts them as through. A record that lost the entry (a re-add
that recomputed the decision over the reader's, a reset that kept only the capture) is still not work:
the pump does not queue a tree for it, and the next rebuild writes the two entries back. Without that,
the outline worker claims the source, builds nothing, releases it and is asked again — a retry loop
that never ends, which pins the outline stage and with it the distill of every other source. For the
same reason, re-adding a URL the vault already has keeps the bookmark decision it carries: a fetch
cannot answer the reader's question.

**The further forward something changes, the more loses its validity.** A new capture invalidates
the outline, the distill and the cluster memberships that drew on its atoms. Steps 1–3 can run for
different sources at the same time — but only up to the **global step**: `capture` must be complete
(or skipped) for every source before any outline starts; every outline before any distill; every
distill before `cluster`.

**A source whose page fetch is queued or in flight is not derived.** Its snapshot is about to be
replaced (a feed copy becomes the page, a refetch writes new bytes), and an outline built on the copy
that is leaving points into text the page no longer has. The source is skipped by the pump and does
not hold the barrier for the others; the worker clears the mark when the fetch ends — the page
arrived, was walled, or failed — and the source is derived from whatever the snapshot is then.

**A derivation that stopped heals itself on the regular pass.** The consistency job reopens a distill
step whose record says through while the index holds fewer finished parts than text-bearing nodes;
the pump then derives the missing parts. A run that finds an outline reference the snapshot no longer
has (the page was rewritten under it) answers with `ErrOutlineStale`, and the app rebuilds the outline
from the current bytes: the claims survive (their text hashes are unchanged) and every part is
re-located. Nothing stays stale without work being owed.

## 4. Status: four lights and two bars

Each source carries the state of the four steps as a traffic light:

| Light | Meaning |
| --- | --- |
| **empty** (dashed) | not run yet |
| **blue** | running right now |
| **green** | ok — done, and the result on disk is the one derived |
| **red** | failed; it blocks the next step |
| **grey** | does not apply (a bookmark, a feed/sitemap/listing, or a URL whose capture is blocked by a wall) |
| **amber** | started but not finished: a part is still open, the derivation produced no claim, or something it depends on changed (`stale`) — and, for the derived fourth light, only some of the claims reached the association layer |

A **feed**, a **sitemap** or a **listing** shows capture green and the other three lights grey: it is
a list of sources, not a document, and there is nothing to outline, distil or associate in the list
itself. Its state label names it (`feed · the items are sources`, `sitemap · the pages are sources`,
`listing · the articles are sources`), so a finished list is never mistaken for a document stuck
after step 1.

Green means done and nothing else. Two bars sit **left** of the lights, stacked:

- the **parts** bar (`parts_done` of `parts_total`) is how much of the document has been distilled;
- the **claims** bar (claims in a cluster of all claims) is how much of what was distilled has
  reached the association layer.

A source is *finished* exactly when both are at 100%; then it shows no bar. Below them, always, the
totals: `N parts · M claims`.

The fourth light is derived per source: **amber only when some of its claims are in a cluster and
some are not**; empty when none is (the step has not started); green when all are — and **green for
a source that produced no claim at all** once its document steps are through. A link collection or
a document of pure metadata has nothing to associate: the association layer cannot group a claim
that does not exist. A `source_relative` part is metadata (or a link list): its done record counts
for the bar but never starts the distill light.

The **status label** describes the derivation: `complete` only when every part is done and no claim
is unclustered; everything else is `pending distill`, `partial · …`, `complete · no claims`,
`bookmark`, `feed · the items are sources`, `sitemap · the pages are sources`, `link failed`,
`blocked · login required` or `queued`. A list shows `link failed` alone; the source's own details
carry the reason (`link failed · …`). A light that disagrees with its own numbers is amber.

## 5. Steering

- **Per source:** `POST /api/v1/add`, `POST /api/v1/sources/{hash}/capture`,
  `POST /api/v1/sources/{hash}/rebuild-tree`, `POST /api/v1/sources/{hash}/distill`,
  `POST /api/v1/sources/{hash}/reset`, and `POST /api/v1/sources/{hash}/refresh` for a URL (a feed
  or a sitemap re-expands its list, a page is re-fetched; the cadence is ignored). A derivation
  action pressed inside a model window (`openai.blocked_windows`) answers `409` and names the
  instant the window opens; it starts nothing, because the rule is about when the model may run,
  not about who asked.
- **Globally:** `POST /api/v1/cluster` (queued by hand; it waits for the gate),
  `POST /api/v1/lint` and `POST /api/v1/query` (read-only, never gated, answered by a pool of
  `pipeline.parallel_queries` workers).
- **Vault housekeeping (Status → Vault):** the repairs listed in `operations.md`. Every one is a
  BUTTON that says what it will do before it is pressed; the cluster pass settles itself, so the
  dead-member prune and the findings refresh need no button at all. At start a cluster record whose
  membership rows disagree is repaired in place from the record after the consistency check finds
  it, and the check runs again; one interrupted cluster write never rebuilds the whole index
  (ADR 0013).
- Every run names its step (`runs.step`).

## 6. Jobs, gate and automation

- **One gate.** Document steps take the shared side of one `sync.RWMutex`; the cluster step, a
  vocabulary curation or coarsening, a reset, a delete and every synchronous vault writer take it exclusively. Ask
  is never gated: a question runs on its own worker, beside anything.
- **A wait is per STEP, not per source.** "Queued for the outline" and "queued for the distill" are
  different waits; one flag per source let the outline worker erase the distill's and made the
  watchdog release live claims.
- **A pump pass claims only what the workers can take** (`2 × parallel_runs + 2`) — the window counts
  the claims that are ALREADY outstanding, not only the ones this pass makes. Claiming the backlog
  blocked a goroutine per overflow and let the watchdog expire claims that were only waiting; a window
  that counted from zero every pass did the same thing spread over minutes (the pump runs after every
  finished run, and each pass added its whole window on top of a queue nobody had drained).
- **A source is taken INTO the update path once per gap.** The automatic fetch worker and the pump
  share one turn (`capture.refresh_min_gap`): a source that arrives by a fetch is booked by that
  fetch, a source a human adds or runs is booked by the action, and a source only the pump can start
  (an inbox drop, a feed's own copy) waits for the turn. A booked source keeps its whole path — the
  continuation runs of a long document never wait for another turn. The turn is in memory (a restart
  begins with one), and the ledger is pruned when a source's steps are through, so a later event
  takes a fresh turn. The pump never blocks on the turn: it claims the sources already taken in and
  asks for another pass when the turn is free.
- **A user-initiated run goes first**, on its own queue. Queueing never blocks.
- **A scheduled question is an Ask, not a step.** A 30-second look reads `automations/`, and for
  every enabled rule whose latest occurrence is later than `max(created, last_run_at)` it enqueues an
  ordinary query run on the query queue. The occurrence is settled when the run is ENQUEUED, whatever
  the outcome, so a failure is reported once and retried at the next occurrence; a full queue leaves
  the occurrence owed for the next look. It takes no pipeline gate and is never held by
  `openai.blocked_windows` — Ask is an interactive read. The run carries an absolute window (`from`
  is the end of the last successful run, otherwise one period back; `to` is now), which the prompt
  binds `list_sources` to, and the saved answer records it. A `running` status a crash left behind is
  rewritten `aborted` at startup, so the next run covers the lost gap (ADR 0016, ADR 0017).
- **The derivation keeps its model windows.** `openai.blocked_windows` names UTC ranges
  (`HH:MM-HH:MM`, start inclusive; a range whose start is later than its end wraps midnight) in
  which no derivation may call the model: the outline's naming, distill, the summary, the source and
  wiki auto tags, the vocabulary curation, the coarsening and the retopic. The pump claims no such step inside a
  window, the backlog walk queues no such run, and a manual action answers `409` with the reopening
  instant. A call still in flight at the boundary is cut there (the gateway's guard): the run is
  recorded `aborted` with `deferred: the model window is closed until …`, never `failed`, and
  finished parts, claims and merges stay. One wake is armed for the opening; it asks for a pipeline
  pass, tops the summary and tag backfills up, checks the vocabulary and re-queues a wiki page whose
  tagging was held. **Capture is not held** (fetch, extract and OCR are local), nor is the cluster
  step (no model), a query or the assistant: those are interactive reads. The default is DeepSeek's
  pair, `01:00-04:00` and `06:00-10:00`; an explicit empty list turns the rule off.
- **Automatic continuation is bounded by progress**: a new claim or less work left. Two runs without
  progress stop it and say why. The retopic stage counts CLAIMS, not names: one large name can take
  several passes, and a guard on the name count stopped a queue whose claims were moving.
- **Housekeeping is not a button.** The consistency walk, the summary and tag backfills, the shelf
  build and the vocabulary passes ask for themselves on the reconcile tick, each with its own
  cooldown and latch. The reduction to the shelf is a sequence of passes, and the tick picks the next
  one in the only order that converges: **refit** (when its interval is due — the shelf moves first,
  and it may run while a tail exists, because a wrong shelf leaves a tail that can never settle),
  then **coarsen** (a name in bulk) while a name is outside the shelf, then **retopic** (a name's
  claims, one batch at a time) while claims are still there, and finally the **curation** of drift.
  Each pass stops asking when its budget
  (`vocabulary.coarsen.budget`, `vocabulary.retopic.budget`) is spent, applies the questions in flight
  and hands the exclusive gate back. The PWA has no vocabulary button: the endpoints
  (`POST /vocabulary/coarsen`, `/retopic`, `/curate`) and `thought-keeper coarsen` stay as "run one
  now" for tooling, never as the only way the work happens.
- **The watchdog never releases a run that is executing.** A claim is stale only when nothing is
  queued, no step is executing and it is older than a whole run budget.
- **A run row is closed when its claim is released**, so the audit cannot keep a `running` row for
  a claim that died in the queue.
- **The reconcile job** checks records against disk (missing outline/render invalidates the
  derivation) and asks step 4 for a pass when claims are unclustered. Its check is read-only and
  gate-free; only a real repair takes the exclusive gate.
- **A wiki save's leftovers are pruned in the background.** The save writes the page and its source
  representation and returns; `PruneWikiLinks` then re-reads the page under the exclusive gate and
  removes the link sources it no longer declares (plus an older representation from before the stable
  `WikiHash`). The pass runs after EVERY save: it is a no-op when the page and its sources agree, and
  it heals a save whose cleanup was lost. A delete inside the save would make every removed link wait
  for a vault walk.
- **What the app is doing is listed, not just counted.** `GET /pipeline` carries `jobs` with
  `running` (executing), `queued` (waiting in a worker's queue) and `waiting` (taken by a worker that
  has not started it yet: its own pre-check, or the gate — a holder is named when there is one).

## 7. Invariants

1. Sources are immutable; a correction is a new source (URL snapshots and wiki representations are
   the deliberate exceptions, refreshed in place).
2. One claim per atom; the file is written before the row.
3. Provenance is resolved before a write; an unknown source node is an error, never a skipped row.
4. A cluster is a cache: it can always be rebuilt from the claims.
5. The cluster step has no model; it is deterministic and incremental.
6. The four steps never overlap where they must not; Ask is never gated.
7. The index is a cache; a lost or outdated index is reported, and rebuilt from the vault.
8. Trash, not delete.
