# Thought Keeper — vault, artifacts and conventions

How the vault is laid out, what a source, an atom, a wiki page and a cluster are as **files**, and
which files are records (the truth) and which are caches (rebuildable). The domain reference is
`AGENTS.md`; the steps and their scheduling live in `pipeline.md`; the index schema lives in
`data-model.md`.

## 1. The vault

One location: `vault.root` (default `~/thought-keeper`). It is *your* knowledge: readable,
greppable, worth versioning and backing up. The app never treats a directory as a source.

```
<vault>/
├── index.db                    # SQLite: FTS5, derived counts (rebuildable)
├── vault.yaml                  # settings that belong to THIS vault (optional, record)
├── inbox/                      # drop zone; the watcher intakes files into sources/
├── sources/                    # immutable, content-addressed
│   └── 7f/3a/
│       ├── 7f3a…<sha256>.pdf         # the object
│       ├── 7f3a…<sha256>.capture.md  # the readable rendering (step 1, PDFs and EPUBs)
│       ├── 7f3a…<sha256>.meta        # identity + title + tags + auto tags + step record + part records
│       ├── 7f3a…<sha256>.outline     # the node tree (step 2, JSON)
│       ├── 7f3a…<sha256>.summary.md  # the source's overview (derived from its claims)
│       ├── 7f3a…<sha256>.changes.md  # the last change of a URL page (title, stats, unified diff)
│       └── 7f3a…<sha256>.log         # everything done to this source
├── wiki/                       # user-authored Markdown pages (source of truth)
│   └── <ab>/<cd>/
│       └── <id>.md             # id, title, tags, auto_tags, urls, source + body
├── atoms/                      # one claim per file (source of truth)
│   └── <ab>/<cd>/
│       └── <id>.md
├── clusters/                   # titleless associations (derived cache)
│   └── <ab>/<cd>/
│       └── <id>.meta           # id, atoms, signature, created, updated
├── vocabulary/                 # canonical names + what they absorbed (records)
│   ├── topics.md
│   ├── wiki-tags.md
│   └── source-tags.md
├── interests/                  # the reader's standing rules: <slug>.md (records)
├── automations/                # the reader's standing questions: <slug>.md (records)
├── asks/                       # saved Ask conversations: <run-id>.md
├── .thought-keeper/            # app state, hidden: favicons/ (derived), reader/seen.md (a record)
├── .trash/                     # deletions (trash, not delete)
└── (.git/ if you version the vault — the app keeps .gitignore current)
```

The four directories answer four questions: *what did the source say* (`sources/`), *what did the
human write* (`wiki/`), *what do we now believe* (`atoms/`), *what travels together* (`clusters/`).
A cluster is never a destination: it exists to answer "which claims belong with this one?". A wiki
page is a destination, because a human authored it.

**The vault's own settings.** `vault.yaml` is optional and holds the knobs that describe the corpus
rather than the machine: the language the agent writes in (`language.claims`, `language.summary`),
the capture cadences and thresholds (`capture.*`), the OCR languages (`ocr.languages`), the
assistant's history window (`assistant.retention`) and the whole cluster arithmetic (`cluster.*`).
A key the file declares wins over the machine's config, so the settings travel with the vault; a key
it leaves out falls back to the machine, so a vault without the file behaves exactly as before. The
app writes only the keys a save touched and never rewrites the rest; delete a line — or the whole
file — to fall back. It is a **record**: version it with the vault.

## 2. Sidecars

| Sidecar | belongs to | holds | kind |
| --- | --- | --- | --- |
| `<hash>.capture.md` | a source whose bytes are not readable (a PDF, an EPUB) or a wiki page representation | the content as readable Markdown | **cache** — re-derivable (`capture`) |
| `<hash>.meta` | a source | what the source **is** (kind, language, URL, identity), its title, **the date it declares for itself and the layer that found it**, **the arrival (`imported_at`)**, **a detected listing's article cards and pager (`listing_items`, `listing_next`)**, **the last time its readable content materially changed**, **human tags**, **auto tags** and when they were derived, the reader's **favorite** and **read-later** marks, the state of capture/outline/distill and the part records | **record** — the file IS the truth |
| `<hash>.outline` | a source | the node tree with references into the readable text, and two hashes per node: the exact text and a whitespace-normalized one (the rebuild tolerance) | **cache** — re-derivable (`rebuild-trees`) |
| `<hash>.summary.md` | a source | its **overview**, written from the claims after a complete distill | **cache** — regenerated from the claims (a model writes it, so not byte-identical) |
| `<hash>.changes.md` | a source | the LAST change of a URL page: the time, the title before and after, and a unified diff of the readable body | **record** — the old bytes are gone, so it cannot be rebuilt |
| `<hash>.log` | a source | everything done to it | **record** — history |
| `clusters/<ab>/<cd>/<id>.meta` | a cluster | its membership and signature | **cache** — re-derivable from the claims |

**The sidecar rule** — five sentences:

1. **Place and name.** `<parent>/<name><suffix>`; for a source the name is its hash, for a cluster
   its ULID.
2. **Exactly one owner.** A sidecar belongs to one source or one cluster; it is deleted with its
   owner.
3. **Never an object, never a document.** The object scan skips them; the atom scan skips `.meta`.
4. **One suffix, one meaning**, as a constant in one place (`entities/sidecar.go`).
5. **The primary artifact stays primary.** A sidecar never carries content that cannot be derived
   elsewhere — except for the *records*, where the file is deliberately the authority.

The **one sidecar exception** is the favicon store (`.thought-keeper/favicons/`): two sources of one
host share an icon, so it belongs to no single source. The reader's seen watermark
(`.thought-keeper/reader/seen.md`) is not a sidecar either: it belongs to the whole vault and is
described in §11.

The rendering is named after the step that writes it, and that name is doing real work:
`<hash>.capture.md` can never be mistaken for an object, while a plain `<hash>.md` could be — a
Markdown source, a URL snapshot and a PDF's rendering are all Markdown.

In a git vault the derived sidecars are excluded. `vaultgit` appends exactly these rules when
missing and never touches the user's own lines:

```
.thought-keeper/ · .trash/ · inbox/ · index.db · index.db-wal · index.db-shm
sources/**/*.capture.md · sources/**/*.text.md
sources/**/*.meta · sources/**/*.outline · sources/**/*.summary.md · sources/**/*.log · sources/**/*.log.1
sources/**/*.changes.md
clusters/**/*.meta
```

What stays in the history is the object, the wiki pages, the atoms, the vocabulary and the vault's
own config — the knowledge. `.meta` and `.log` are records but are excluded anyway: they change on every run and are
rebuilt from the vault. `.changes.md` is excluded for the same reason: the snapshot itself is
committed, so its own git diff is the canonical record, and a committed copy would churn on every
change. The reader's seen watermark is app state and is excluded too. `vault.git.enabled` and
`commit_on_write` are **not implemented**; the app never runs git.

## 3. Per-source log

`<hash>.log`, one append-only line per event, greppable, capped at 1 MiB (then rotated to `.log.1`).
It answers "what happened to *this* document?" and survives the run that produced it. It goes away
**with** the source.

```
2026-10-17T02:22:31Z run=01M53… level=info  phase=outline msg="extracted and tree built" kind=pdf pages=512 nodes=713 ocr=false
2026-10-17T02:24:00Z run=01M53… level=info  phase=distill msg="part start" part=4 "Chapter 4" nodes=11
2026-10-17T02:30:11Z run=01M53… level=warn  phase=distill msg="tool call failed" part=4 tool=read_source_node err="unknown node_id 6.3"
2026-10-17T02:41:02Z run=01M53… level=info  phase=cluster msg="cluster pass finished" new_clusters=5 attached=3 atoms=17 remaining=164
```

**The agent calls are in there too**: one line per model turn and one line per tool call. Every
OCR'd page gets its own line; dropped page furniture is logged; a deleted source signs off. A line
the cluster pass writes carries `scope=wiki` when it reports a vault-wide number.

`GET /api/v1/sources/{hash}/log` returns it; the PWA shows it in a **Log** tab of the source page.

## 3a. The change record

`<hash>.changes.md` is what the **last** refresh of a URL page left behind, in the reader's words:

```
# Changed 2026-11-18T09:12:04Z

Title: "Cache invalidation, revisited" → "Cache invalidation, in practice"

Body: +12 -3 lines.

````diff
@@ -40,7 +40,7 @@
 ...
````
```

It is written while BOTH bodies are in hand — the refresher already reads the old snapshot to decide
whether the page changed enough to be derived again — so it costs no extra I/O and keeps no second
copy of the page, and it is written only for an **event**: at least
`max(capture.change_min_words, ⌈stored words × capture.change_min_percent / 100⌉)` word positions
differ (a replaced word counts once) with an average length above `capture.change_min_word_length`
(defaults 40 / 1 / 5), or the human refreshed the page. A first read is an arrival, not a change — and
so is the **provisional** feed copy replaced by its page on the source's first fetch: the bytes move
(the outline is built from the page), but the reader never had the copy as this source's text, so
there is no "before" to show and no record to write. Once the copy has survived a check it is the
source's text, and its replacement is an event like any other. An
unchanged check never touches the file; and a **ticked counter or a typo is not an event at all**: the
snapshot is kept (it is the baseline the outline and the claims describe), the drift accumulates
against it, and the source log names the measurement and the threshold it missed. A **title-only**
difference writes no record: the title is a **correction** (see §4), and the file always remains the
last event's record — its `Title:` line appears only when the event itself coincided with a retitle,
and the `Words:` line names the measurement that made it one. The diff is
line based (a reflow of an event therefore shows), capped at 2000 lines / 256 KiB with a
closing note, and the record is a **record**: the bytes it compares are gone once the new snapshot is
written, so it cannot be rebuilt. It is served by
`GET /api/v1/sources/{hash}/raw?which=.changes.md` and rendered in the **Changes** tab as a parsed
change report — the raw file stays behind a disclosure — and it goes away with the source.

The invariant behind it: **`content_hash` in `<hash>.meta` fingerprints the title and body a snapshot
was WRITTEN with**, and it is written only when the bytes are written. It no longer decides an event:
a check whose content hash differs reads the stored body to tell a retitle (the body is identical) from
real drift. A check that does not replace the snapshot must not
write the fetched hash either — the next check would believe the drift was already stored, and the
accumulated difference would be lost. A retitle leaves the field as it was: the stored bytes carry the
corrected title, but the hash still describes the capture, which is why the check compares the title
against the record as well. The snapshot's own `fetched_at` therefore names when those bytes
were taken, `url_checked_at` when the page was last seen, and `changed_at` when it last said something
new; the three are shown beside each other and never conflated. The fourth instant, `imported_at`, is
when the source ARRIVED: it too is a record, so an index rebuilt from the files cannot restamp every
source as new. Old records without it fall back to the first line of the source's own `<hash>.log`,
then to the earliest recorded step date, and the result is written back once.

## 4. Sources

- **A source is exactly one file — never a folder.** Intake takes single `.md`, `.pdf`, `.txt` or
  `.epub` files (or one URL). A directory path is rejected with `unsupported_source`.
- **The date is the source's own, never the arrival.** `published_at` is what the source declares
  about itself — a feed item's `pubDate`, a page's metadata (JSON-LD, `article:published_time`), a
  `<time datetime>`, a full date under the title, or a wiki page's last edit — and `published_from`
  names the layer (`feed`, `meta`, `time`, `text`, `wiki`). It is a record, so a reindex restores it
  instead of re-reading a page that may have dropped it; a reading that finds no date leaves a known
  one alone. `imported_at` stays what it was: when the vault received the source.
- **The title and the original name are two different things.** The title is the document's;
  `original_name` is what the source came in under (a dropped file's name, or the URL). An empty
  `original_name` stays empty.
- **The title belongs to the document — the model names it.** Only if unavailable does it fall back
  to a declared title, the first heading, or the file name. The decision is logged.
- **A URL page's title is a correction, and the record is its home.** When a check finds a title the
  site declares that differs from the source's and the readable text did not move, the title is
  applied with `SetTitle` (the `<hash>.meta` record plus its index mirror) and pulled into the
  snapshot's `title:` frontmatter, and every outline `TextStart`/`TextEnd` shifts by the frontmatter's
  delta. The body stays byte-identical: there is no `changed_at`, no `changed=1` hit, no change
  record, no cluster pass and no model call. An empty title never corrects (the URL fallback is not a
  rename), and a bookmark, sitemap, feed or listing is never retitled
  (`docs/adr/0012-the-title-is-a-correction-not-an-event.md`).
- **Three classes of URL — one collection.**
  - A URL whose page yields enough text becomes an indexed **document**.
  - One that does not (a video, a JS app) becomes a **bookmark**: metadata only, never distilled.
    Its record carries `outline`/`distill` as `skipped · bookmark`, which is what keeps it out of the
    pipeline barrier. `add --bookmark` forces this class, and re-adding the same URL keeps it — only
    an explicit `refetch` may turn a collected link into a page.
  - One that answers with a **wall** — a login (`401`/`403`, a sign-in redirect, a password form **on
    a page without substantial article text**), a paywall (a teaser), a consent gate — becomes
    **blocked**: a snapshot that says what happened (`wall: login_required|paywalled|consent_required`),
    a red capture light with the reason, and outline/distill recorded `skipped`. A login form in the
    header of a readable article is navigation, not a wall. A wall is never content. A source that was
    readable once **keeps its snapshot** when a later fetch is walled or yields no readable text. The
    wall describes the last fetch (a fact of the index metadata, re-derived by the next refresh), not
    the source's identity.
- **A sitemap, a feed and a listing are PARENTS, not pages.** Their snapshot is the list they declared
  (`sitemap: true` / `rss: true` / `listing: true`); their children are ordinary URL sources with
  `origin: sitemap|rss|listing` and `parent_hash`. A sitemap is a complete list (a refresh reconciles
  it 1:1 and deletes what left); a feed and a listing are windows on the newest items (a refresh only
  adds — a page that left them stays until the owner is deleted).
- **A listing's snapshot is rendered, never extracted.** Readability throws a card grid away (a blog
  index can come back as 200 characters and no links), so the listing's body is written from the
  cards: frontmatter `listing: true`, then one `- [title](url) — date` line per article. The article
  title comes from the card's own label (aria-label), then its heading, then the text with a leading
  date removed; the page's title replaces it after its own capture. The snapshot is rewritten after
  every page of the INITIAL walk, and a refresh merges page 1 into the articles the listing already
  declared — the archive is never lost to a check.
- **A feed may carry the post itself.** When an item has usable content (`content:encoded`, Atom
  `content`, or a description long enough), that copy becomes the page's **provisional** snapshot:
  frontmatter `from_feed: true`, `feed`, `feed_hash`, `captured_at` (no `fetched_at`/`http_status` —
  the page was not fetched yet), `text_chars` in the source's meta is the copy's readable length, and
  the source's record carries `from_feed`/`feed_hash` (identity, so a reindex keeps it). The page is
  queued immediately; a readable page that carries at least as much text replaces the copy and clears
  the marker (a changed text resets the derivation), a page that is walled, fails or carries less
  text leaves the copy. The same rule applies on the weekly pass.
- **Ownership can be released.** A URL the human adds by hand wins over the page/sitemap/feed/listing
  that claimed it first: the record's `origin`, `wiki_page` and `parent_hash` are cleared, the source
  stays as it is, and the owner's next reconciliation no longer touches it.
- **The human may attach the page.** `POST /api/v1/sources/{hash}/attach` (or
  `thought-keeper attach --url URL --file FILE`) converts a saved `.html`, `.pdf`, `.md` or `.txt`
  into a URL source's snapshot at the same address (readability, poppler/OCR, or the text as it is)
  and re-arms outline/distill. It works for a **blocked** URL and for a **bookmark** (a page that only
  renders in a browser, a video, an app). A feed or a sitemap is refused: its snapshot is a list, not
  a page — and so is an `.epub`: a book is a source of its own, not a snapshot of one page. The
  snapshot's frontmatter carries `attached: true`,
  `attached_from`, `attached_sha256` and `attached_at` instead of `fetched_at`/`http_status`; the
  source's record carries `attached` (identity, so a reindex keeps it), and its metadata carries
  `attached`/`attached_from`/`attached_hash`. **The automatic refresh never fetches an attached
  source** — a login page is not a correction of the article. The original file is not stored: like a
  fetched page, the vault keeps the readable snapshot, and the receipt names the file it came from.
- **An attachment is replaced or retried explicitly.** `POST /sources/{hash}/attach` with a new file
  replaces the snapshot (and resets the old derivation). `POST /sources/{hash}/refetch` fetches the
  URL once: a readable 2xx with text replaces the snapshot and clears the attachment marker in the
  record/index/identity (a changed text also resets the derivation); a wall, a dead host or an empty
  page keeps the attached bytes and marker exactly as they are. `Reset` remains derivation-only and
  never replaces an attachment. The same call re-reads a **bookmark**: a page that is readable now
  (often because the browser rendered it) replaces the collected link — the `bookmark` marker goes
  from the record, the index column and the snapshot, and the derivation is reset so the page is
  outlined and distilled; a page that stays thin leaves the link untouched.
- **A rendered page says so.** When the optional Lightpanda engine supplied the DOM the text was read
  from, the snapshot's frontmatter carries `rendered: lightpanda` (a bookmark's snapshot too) and the
  record's `rendered` key names the same engine. A plain read writes neither: the provenance of a
  snapshot is a fact, not a default.
- **A changed page is a changed source.** A refresh that writes DIFFERENT text reports the source for
  a derivation rebuild; the app resets tree/claims/steps under the exclusive gate (capture survives)
  and derives the new bytes again. The source log records why the derivation was rebuilt. The same
  applies when a feed copy is replaced by its page or a wall clears. The source's record keeps the
  **change time** (`changed_at`) — the last moment the readable content actually differed, not the
  last check. It survives a reindex, and it is what the Sources list orders by and the "updated"
  filter selects. A fetch that answers the same page does not touch it, and neither does a
  provisional feed copy replaced by its page: that fetch completes the arrival, so the arrival stays
  the source's only instant (`docs/adr/0008`).
- **Favicons.** A URL source stores the site's icon content-addressed under
  `.thought-keeper/favicons/`, served at `GET /api/v1/sources/{hash}/favicon`.
- **Name = SHA-256 of the bytes**, sharded `sources/<ab>/<cd>/<full-hash>.<ext>`. Identical bytes
  collapse: re-intake is a no-op.
- **A URL's address is `sha256("url:" + url)`**, not the hash of its content: the page changes, the
  address must not. Every fetch writes through it.
- **A captured source stays readable next to its object.** `capture` writes `<hash>.capture.md` for
  a kind that has to be extracted. It is what **outline** reads.
- **Kinds:** `.md`, `.pdf`, `.txt`, `.epub`; URL snapshots are `.md` with frontmatter. An EPUB is
  the one container we open, and only as a book: `.zip` and `.tar` are refused.
- **Sources are never modified.** A correction is a new file → a new hash. The deliberate
  exceptions are a URL snapshot (refreshed in place, or given the page the human attached) and a
  wiki page's representation (stable `WikiHash`, written through on every edit).
- **A source may exist without an object**: a wiki page's link whose fetch has not answered yet.
  The record is then the whole truth about it; `reindex` and `reconcile` treat it as a link, not as
  damage.

## 5. Atoms

An atom is the smallest unit of knowledge: **one claim**. Atoms are the Zettelkasten and the source
of truth.

```markdown
---
id: 01J8ZC5V9P0R7T2QK4W6Y8B3ND
claim: Caching is only safe when the key covers every input.
topic: caching
type: claim
status: active
sources:
  - hash: 7f3a1c…<sha256>
    node: "2.1"
    ocr: false
created: 2026-10-16T09:00:00Z
updated: 2026-10-16T09:12:00Z
---

The body expands the claim in one to three sentences. Syntax quoted from the source stays in inline
code: `cache_key[0]`.
```

| Key | Owner | Meaning |
| --- | --- | --- |
| `id` | service | ULID; the atom's identity |
| `claim` | agent | One sentence: the claim itself |
| `topic` | agent | The FLAT subject of this one claim |
| `type` | agent | `fact` \| `definition` \| `claim` \| `example` \| `counterpoint` \| `quote` |
| `status` | agent | `active` \| `superseded` \| `disputed` |
| `sources` | service | `{hash, node, ocr}` — the source node(s) this claim came from |
| `created` / `updated` | service | Server clock |

### Rules

- **One claim per file.**
- **A claim is written in the configured claim language** (`language.claims`, default English),
  whatever the source's language. Proper names, titles, code and quoted terms keep their original
  script.
- **A claim stands alone.** No "Chapter 11", "this section", "the book", "as we saw". The source
  stays provenance; it is never part of the statement.
- **The topic comes from the claim and body.** It is the flat subject, in the same language,
  derivable without any source. `chapter-11`, `book-structure` and `rust-book` are not topics.
- **A write that cannot be recorded leaves nothing behind.** The FILE is written first and the index
  row second; if the row fails, the file is removed.
- **A copy is not a claim.** Claims with the same topic, statement, provenance, body, type and
  status are indistinguishable; `POST /api/v1/atoms/collapse` keeps one. A copy a cluster owns wins.
  The check reads the **index** (that identity is indexed; `StreamClaimIdentities`); only the hashes
  that actually collided are loaded as files, because a collapse has to trash them. Walking the atom
  files to ask "are there duplicates?" decoded the whole vault for a 200-byte answer.
- **An atom is addressed by its ID, and the topic is a FIELD.** `atoms/<ab>/<cd>/<id>.md`, sharded by
  the tail of the ULID. A topic rename moves no file.
- **Atoms cite source nodes, not whole sources.** A node not in the source's outline rejects the
  write; a claim that names none inherits the part it was distilled from.
- **`ocr: true` when the text came from OCR.**
- **A claim has NO links.** The body is Markdown prose; a `[[…]]` pair in it is syntax quoted from
  the source (a C attribute, a shell test, a grammar fragment), never a reference. A claim's
  associations are its cluster, and nothing parses a body into edges.
- **Code is quoted as code.** A declaration, expression, literal, identifier or grammar fragment from
  the source goes in the body as inline code; `[[unsequenced]]` is one. In the claim sentence the
  code is named in prose, not quoted raw. The save wraps a bracket pair in a code span.
- There is no generated atom index: the catalog is SQLite's job (`list_topics`, `list_atoms`,
  `search`).
- **The cluster membership is not stored beside the atom.** It is in `clusters/` and `cluster_atoms`.

## 6. Wiki pages

A wiki page is the one artifact a human authors. It is Markdown, addressed by a **ULID**, and lives
in `wiki/<ab>/<cd>/<id>.md`:

```markdown
---
id: 01J8ZC5V9P0R7T2QK4W6Y8B3ND
title: Go Concurrency
tags:
  - go
  - concurrency
auto_tags:
  - concurrency
urls:
  - https://go.dev/blog/waza-talk
source: <stable WikiHash>
favorite_at: 2026-10-31T10:00:00Z
created: 2026-10-22T09:00:00Z
updated: 2026-10-22T09:12:00Z
---

# Channels

Channels connect goroutines.
```

- **The page is the truth.** Its body, title and tags are the human's; the source representation is
  derived from it and may be rewritten in place.
- **The source keeps a stable address.** `entities.WikiHash(id)` is the source hash, the way
  `URLHash(url)` is a URL's. An edit writes the new bytes through that address, clears the old
  derivation, re-arms capture and lets the ordinary pump run capture → outline → distill. A second
  source is never filed beside it.
- **Tags live in frontmatter**, not in prose. They are normalized like topic names; the Wiki lens
  shows them as a tag cloud (tag + page count) and lets a reader filter the page list.
- **The app TAGS a page, the human may too — and the two are kept apart.** A save queues a `tag` run
  (its own op and worker, never on the request path): the model reads the page's title and prose and
  writes 3–6 coarse tags into `auto_tags`. `tags` stays the human's, so a tagging run never
  overwrites what the reader wrote, deleting a derived tag sticks (the next run replaces exactly
  that key), and a save keeps both. Both kinds are shown, counted in the cloud and usable as a
  filter — the derived ones are marked. A tag is a SHELF (above a claim's topic), so the prompt asks
  for coarse names and offers the tags already in use for reuse.
- **References use the ID and a prefix:** `[[wiki:<id>]]` opens a page; `[[source:<hash>]]` opens a
  source. Both accept the ordinary `|alias` form. The detail views show the full ID with a copy
  button.
- **URLs in a page are sources — and a save never fetches or deletes them.** `core/markdown.URLs`
  extracts http(s) links from authored prose (code fences and inline code are ignored). Saving a page
  writes the page and its source representation and **returns**: the new links are handed to the
  app's URL queue, which fetches them in the background, and a background `PruneWikiLinks` pass
  reconciles the link sources the page owns with what it declares. Fetching inside the request made
  one page with 154 links take three and a half minutes, with nothing on disk until the last link
  answered; deleting inside the request made a page that dropped three links take 73 seconds, because
  every delete walked the whole atom vault.
- **A link is a source before it has bytes.** A new link is *claimed* immediately (`QueueURLs`): a
  row and a `<hash>.meta` at the URL's stable address, `origin: wiki`, a pending capture light, and
  outline and distill recorded `skipped` ("not fetched yet") so nothing downstream waits for text
  that is not there. The fetch fills the SAME row (`FillURLSource`) — it never files a second source
  — and re-arms the derivation. A fetch that fails leaves the row in place with a **red capture
  light and the reason** in the step record, the source's `meta` and its log: a dead link is part of
  what the page claims, so it stays listed (and a source that already exists — failed included — is
  only associated, never fetched again; the retry is `POST /api/v1/refresh-urls`).
- **Removal is tracked, not guessed.** After every save a BACKGROUND pass (`PruneWikiLinks`, behind
  the exclusive gate) compares the link sources the page owns with what the page declares, and deletes
  one only when it was created by a wiki page (`origin: wiki` in the source record) and no other page
  still lists it. The pass re-reads the page instead of trusting a diff: a link re-added before it
  runs is declared again and its source stays, and a save whose cleanup was lost is healed by the next
  one. A URL collected independently is left alone. The wiki page source itself is re-derived;
  existing URL sources are not re-interpreted. The snapshot-stable keys (`language`, `origin`,
  `wiki_page`, `parent_hash`, `sitemap`, `rss`, `listing`, favicon references, `content_hash`,
  `attached`) survive every meta write — a snapshot rebuild must never un-own a link or turn a
  human's attached article back into a page the next refresh may overwrite. They are carried forward
  by the writer (the
  snapshot JSON is merged into the row's meta, never rebuilt from scratch), and the consistency job
  restores them from the record when a row written before that rule lost them.
- **A sitemap is a source that owns the pages it declares.** When a fetched URL parses as a
  `<urlset>` (or a `<sitemapindex>`), its snapshot is a readable page list and the source is marked
  `sitemap: true`. New URLs become ordinary source rows claimed with `origin: sitemap` and
  `parent_hash: <sitemap hash>`, then fetch in the background. A child sitemap expands the same way;
  ownership forms a tree.
- **A listing is a page that owns the articles it declares.** A blog index or a newsletter archive is
  recognised by its repeated article-shaped cards, but only the READER turns it into an owner: the
  page is stored as a normal source, the answer carries how many cards were found, and the detected
  cards and pager are written to `<hash>.meta` (`listing_items`, `listing_next`). The second add with
  `listing: true` reads that offer back instead of fetching and rendering the page again; it writes
  `listing: true` into the record and claims the articles with `origin: listing` and
  `parent_hash: <listing hash>`. Its pagination is walked once, on capture.
- **A dependent source cannot be deleted on its own.** A source with an `origin` (wiki, sitemap, feed
  or listing) is refused by `DELETE /api/v1/sources/{hash}` with `dependent_source`; its owner
  decides. Deleting the owner removes the whole subtree: a sitemap cascades through its pages and
  child sitemaps, a listing through its articles, and a wiki page removes the links it brought in —
  **unless another owner still declares the URL.** Then the source is **re-homed** instead of
  deleted: its bytes, claims, outline and log stay, and only its record's owner changes (a page that
  linked it, a listing or feed that still lists it, a sitemap that still declares it). Ownership is
  the last owner standing. The declarations are read once per delete action from the list snapshots
  (`- [title](url)` lines) and the wiki pages' prose; a tie is broken sitemap → feed → listing →
  wiki page, because a complete list is the stronger claim. A source that a human released (no
  owner) is never touched by a cascade.
- **A list DECLARES more than it OWNS.** A URL another owner brought in first stays with that owner,
  so a listing that lists 24 articles may own 15. Both numbers are kept apart: the snapshot is the
  declaration, `parent_hash` is the ownership. The single-source read reports `declared` next to
  `children`, and the rail shows `24 declared · 15 here · 9 elsewhere` — the difference is ownership,
  not a missing article. Deleting the other owner moves those 9 here.
- **Wiki pages are a lens, not a cluster.** The sidebar has **Wiki** below **Claims**. Clusters stay
  titleless and are never listed.

## 7. Clusters

The association layer. A cluster is **titleless by design** and is **never a destination**:

```json
{
  "id": "01J8ZC5V9P0R7T2QK4W6Y8B3ND",
  "atoms": ["01J8Z…", "01J8Z…"],
  "signature": "…",
  "created": "2026-10-16T09:00:00Z",
  "updated": "2026-10-16T09:12:00Z"
}
```

| Key | Owner | Meaning |
| --- | --- | --- |
| `id` | service | ULID; the cluster's identity |
| `atoms` | graph | the claims it groups |
| `signature` | service | stable hash of the sorted member ids/claims |
| `created` / `updated` | service | server clock |

- **A cluster is a group of claims, not a document.** No page body, no title, no kind, no tags, no
  `.dirty` marker, no successor chain. The shard is the tail of the ULID, exactly as for atoms.
- **It is a CACHE.** The claims are the truth and the graph over them is deterministic, so a reindex
  or a new pass can rebuild the whole directory from the claims. `reindex` reads the records (the
  cheap source for membership) and rewrites them when a member vanished.
- **Membership is queried, not navigated.** `cluster_atoms` is the child table; `SaveCluster` is
  authoritative for it (replace-shape). The Claims detail view reads a claim's cluster peers; there
  is no cluster list, no cluster page and no sidebar entry.
- **Split and merge are membership changes.** A structural change is a new membership set; a record
  that loses every member is removed. No id is linked to from outside the cluster layer, so nothing
  needs a redirect.

The derivation itself (prune, attach, graph, split, overlap, write) is described in
`pipeline.md → The cluster step`.

## 8. Vocabulary records

`vocabulary/topics.md`, `vocabulary/wiki-tags.md` and `vocabulary/source-tags.md` hold three
namespaces:

- **topics** — the canonical names of claim topics, the **shelf** (the bounded target vocabulary the
  long tail is filed onto), the aliases they absorbed, and the **broad tokens** learned from this
  vault (used only by the near-duplicate detector).
- **wiki-tags** — the canonical names of page tags, and their aliases.
- **source-tags** — the canonical names of the labels on sources (the human's and the agent's auto
  tags), and their aliases. It is kept apart from `wiki-tags`: a page and a source are filed
  differently, even when the words overlap.

They are records, not caches: a reindex reads them, and they belong in a versioned vault. A source's
human tags live in its `<hash>.meta` record (and are mirrored into the index); the agent's **auto
tags** live there too, with the time they were derived. A curation that merges two labels rewrites
the records, never a claim or a page. Auto tags are derived from the claims: a full reset clears them
(and their timestamp), a complete distill writes new ones, and a reindex restores them from the
record — it never triggers a model call per source.
`POST /api/v1/vocabulary/curate` merges names, `POST /api/v1/vocabulary/coarsen` files the long tail
onto the shelf, `POST /api/v1/vocabulary/retopic` re-derives claim topics, and all three are renames
— no claim text is rewritten and no cluster moves. The file carries `target:` (the CEILING the shelf was
built for — the share band decides how many names are really usable, so the shelf may be smaller),
`settle:` (the version of the assignment rule the coarsening judged under, so a rule
change can re-open the names an older one closed) and `shelf_built:` (the version of the rule the shelf
was built under; a shelf from an older rule is rebuilt once, and the verdicts about its names are
dropped with it) and a `# Shelf` section next to `# Canonical`,
`# Decided`, `# Relabelled` and `# Absorbed`.

`# Decided` is the memory of every name the model has a verdict about: merged, deliberately kept, or
passed over by a coarsening that could not file it onto the shelf. A judged name is never a question
again in BULK — which is what makes the tail finite, and what makes `remaining` in the report a count of
WORK instead of a count of names nobody will ever ask about twice. `# Relabelled` is the same memory one
level down: the names whose CLAIMS were re-derived against the shelf one batch at a time. A name that
keeps its claims after that is the subject itself — a remainder the report shows, never a queue.

The **shelf of the topics namespace is written by the app itself** when a vault predates it: the
reconcile tick reads the report, and a catalog that runs past the target gets a shelf of its most used
names, ordered by uses — the index answers alphabetically, and a build that sliced that order was the
defect that left a measured vault with a shelf of `10000-hour-rule … animal-feed-composition` — no
model, no gate, and not one claim rewritten. That is the record the derivation reads, so
new claims are filed onto the bounded vocabulary from then on. The tag namespaces have no such build:
their write path reads `Canonical`, so their shelf is written by the coarsening, which rewrites
`Canonical` with it.

The **coarsening continues by itself**: the same reconcile tick asks for the next pass while a
namespace still has names outside the shelf, so the file is written batch after batch across many
passes instead of in one press a reader has to make again and again. When its interval is due the
tick **re-fits** the shelf from the corpus — a name that earned its mass takes a slot, a slot nobody
uses gives its up — so `# Shelf` follows the content instead of freezing on the day it was built. The
refit runs before the filing passes of a look and does not wait for the tail to be settled: a shelf
built under a wrong rule leaves a tail that can never settle.
A topic is judged by its **share** of all claims, not by its count: above `vocabulary.shelf.max_share` it
is a catch-all (never on the shelf), below `vocabulary.shelf.min_share` it is thin (it gives its slot up).
The shares are relative to the corpus, so the same limits hold in a vault of any size (ADR 0009).

## 9. Ask records

Every successful query writes `asks/<run-id>.md`: YAML frontmatter plus the answer body. The id is
the query run's id, so an answer stays traceable to its run and tool steps.

```markdown
---
id: 01J8ZC5V9P0R7T2QK4W6Y8B3ND
question: What does this chapter say about caching?
tags:
  - caching
source: 7f3a1c0000000000000000000000000000000000000000000000000000000000
automation:
  slug: morning-digest
  from: 2026-10-21T09:00:00Z
  to: 2026-10-22T09:00:00Z
created: 2026-10-22T09:00:00Z
updated: 2026-10-22T09:00:00Z
---

Caching is safe only when the key covers every input.
```

| Key | Owner | Meaning |
| --- | --- | --- |
| `id` | service | ULID; the query run's id |
| `question` | human | the question as asked |
| `tags` | agent | automatic labels derived from the cited topics/sources |
| `source` | service | the hash of the ONE source the question was scoped to; omitted for a vault-wide answer |
| `automation` | service | the provenance of a SCHEDULED answer: the rule's `slug` and the absolute `from`/`to` window the run covered. The rule's name is resolved at read time and never stored, so a rename shows the current name and a deleted rule falls back to the slug |
| `created` / `updated` | service | server clock |

- **The answer body is ordinary Markdown.** The model's `[[claim:…]]` / `[[source:…]]` form is
  normalised to real links when the record is written (and repaired by `Normalize`).
- **A scoped ask is a record of its boundary.** `source` is written from the run's scope; opening
  the answer shows the reference again, and asking it again uses the same source.

## 10. Command records

The assistant is a command line, not a chat: one utterance in, one GUI state out. Every command it
reads is written to `commands/<ulid>.md` — a RECORD of the request, the criteria it was understood
as, and the set it produced.

```markdown
---
id: 01J9A1B2C3D4E5F6G7H8J9K0MN
text: zeige mir alle Quellen zum Thema Cloud, letzte Woche, noch nicht destilliert
lens: sources
url: '#/sources?command=01J9A1B2C3D4E5F6G7H8J9K0MN'
resolution: mapped
notes:
  - '"topic" was read as provenance: sources whose claims are about "37signals"'
generated: llm
total: 8
vault: 0
scanned: 0
took_ms: 1240
created: 2026-10-30T14:02:11Z
criteria:
  terms: [cloud, cloud-computing, architecture]
  tags: [software-architecture]
  topics: [architecture]
  window: last-week
  window_from: '2026-10-18T22:00:00Z'
  window_to: '2026-10-25T23:00:00Z'
  window_timezone: Europe/Berlin
  order: newest
mapped:
  - name: software-architecture
    kind: tag
    count: 67
    found: 67
  - name: architecture
    kind: topic
    count: 340
    found: 210
  - name: cloud
    kind: text
    count: 5
    found: 4
items:
  - ref: 7f3a1c0000000000000000000000000000000000000000000000000000000000
    title: Cloud Architecture
    kind: pdf
    why: its claims are about running Rails at small scale
---

# zeige mir alle Quellen zum Thema Cloud, letzte Woche, noch nicht destilliert

8 of 8 shown

- Cloud Architecture — `7f3a1c00…`
```

| Key | Owner | Meaning |
| --- | --- | --- |
| `text` | human | the utterance, verbatim |
| `lens` | service | which lens the answer belongs to (`sources`, `claims`, `wiki`, `status`, `attention`, `ask`) |
| `criteria` | service | the interpretation: what the banner shows and what "run again" re-resolves |
| `items` | service | the MATERIALIZED set, in the command's order — never a copy of the rows |
| `total` / `vault` / `scanned` | service | how many matched, how many the filter alone matched, how many rows the resolution read. A MAPPED set leaves `vault`/`scanned` at 0: it is a join over names and claims, not a scan of the vault |
| `url` | service | the address the GUI follows; built from the record, never from the model |
| `resolution` | service | `filter` (exact, deterministic), `mapped` (the request's words were resolved onto the vault's names and mentions) or `ask` (a prose question, delegated) |
| `rationale` | model/service | optional one sentence; a mapped set's explanation is the `mapped` rows plus `criteria.terms` |
| `criteria.window` | human | the reader's phrase family (`today`, `yesterday`, `this-week`, `last-week`, `this-month`, `last-month`, `last-<N>h`, `last-<N>d`, `last-<N>w`, `last-<N>m`, `YYYY-MM-DD..YYYY-MM-DD`) |
| `criteria.window_from` / `window_to` | service | the instants this run resolved the spec to; `to` is exclusive |
| `criteria.window_timezone` | human | the IANA zone that decided the calendar |
| `criteria.terms` | service | the vocabulary bridge: the request's own words plus the model's expansion |
| `criteria.source` / `criteria.atom` | human | an explicit reference: the source or claim the reader pointed at (or pasted) |
| `notes` | service | honest footnotes — a criterion read differently, a reference that does not exist, a cut set |
| `mapped` | service | the names and mentions the request was matched to, each with `count` (how often the vault uses it) and `found` (how many items of THIS set it produced). `kind` is `tag`, `topic` or `text`; only names that produced items are kept |
| `generated` | service | `llm` (a model read it) or `rules` (the deterministic parser did) |
| `took_ms` | service | the end-to-end time of the run, in milliseconds |

- **The set is materialized, not re-derived.** A source that arrived after the command ran is not
  in it; a source deleted since simply fails to resolve, and the list says "1 no longer present".
  That is what keeps the answer stable while the vault moves on — and it is why the order is part
  of the record: a lexical ranking cannot be re-derived later.
- **Free text never enters the address.** A command that searched (or filtered) by words hands out
  `#/sources?command=<id>`; a command that named facets hands out the facets beside the id, so the
  list still means something after the record is gone.
- **The records expire.** `assistant.retention` (default `168h`) sends older commands to
  `.trash/commands/`; the pass runs on its own cadence (`assistant.prune_interval`, default `24h`)
  and once right after start — a week-long window does not need a per-minute walk. An address that
  outlives its record is answered honestly ("this command was pruned"), never as an unfiltered list.
- **`commands/` is git-ignored** (`vault.git.ignore_derived`): it is short-lived UI state, not
  knowledge. The file stays in the vault — a restart does not lose the history — but it is not
  versioned.
- **No index table.** Like `asks/`, the directory is read directly: the history is small by design.
  `reindex` does not touch it.

## 11. Reader marks, interests, automations and the seen watermarks

The reader's own state is deliberately small: two marks on a source, one mark on a page, one file
per standing rule and one instant per seen batch. None of it is a tag, a topic or a claim.

### The marks

The source's `<hash>.meta` record carries them (the file is the truth; the index mirrors them for
the windowed list):

| key | meaning |
| --- | --- |
| `favorite_at` | the star on a source. No lifecycle, no label; it never feeds search or the association layer |
| `read_later_at` | when the source entered the read-later queue |
| `read_later_done_at` | when it left the queue (0 = still open) |
| `read_later_manual` | the reader put it there by hand. "Not this interest" never removes a manual entry |
| `read_later_via` | the interest slugs that queued it — the queue row's explanation and the interest filter's key |

A wiki page's star is the `favorite_at` key in its frontmatter. Reindex reads both back; nothing
about the marks is derived.

### `.thought-keeper/reader/seen.md`

One file per vault holds the **seen watermarks**: ONE instant per batch. `sources_seen_at` is the
source batch (the arrivals and content changes the Sources list has not been opened on yet);
`asks_seen_at` is the answer batch (the finished answers the Ask list has not been opened on yet).
A source is **new** on Sources when its `imported_at` is later than `sources_seen_at`, and **updated**
when its recorded content change (`url_changed_at`) is later (unless it also just arrived: the
stronger **new** mark wins). An answer is **unseen** when its stored creation is later than
`asks_seen_at`, whether a person or an automation asked it. The Start statistic counts both batches.

```markdown
---
sources_seen_at: 2026-11-07T09:30:00.456Z
asks_seen_at: 2026-11-07T09:30:00Z
---
```

- **The list settles, the front door summarizes.** Only a **Sources** visit writes
  `sources_seen_at`, and only an **Ask** visit writes `asks_seen_at`. The source instant lands on the
  newest ACTIVITY (the same instant the Sources list orders by); the answer instant lands on the
  newest STORED CREATION (RFC3339 seconds). Opening **Start** writes nothing. A vault's first
  acknowledgment of a batch initializes THAT batch to "now" (a fresh vault marks nothing, it does not
  flag the whole corpus).
- **One record, not one per client.** Whichever client opens a list acknowledges that batch for
  every client; no client id, token or per-device file exists.
- **Each watermark only moves forward**, and only when something happened later: an arrival, a page
  whose readable content materially changed, or a newly finished answer. An acknowledgment with
  nothing later writes nothing and announces nothing.
- **The batches never borrow each other's instant.** A Sources acknowledgment leaves `asks_seen_at`
  alone and an Ask acknowledgment leaves `sources_seen_at` alone (ADR 0018).
- **Older records are read, not kept.** A record answers with `sources_seen_at`, else with the single
  legacy `seen_at` (which seeds the SOURCE batch only); a retired `start_seen_at` line is ignored.
  `asks_seen_at` has no legacy seed: the answer batch never existed in an older record, so it reads
  as zero until its first acknowledgment.
- **It is app state, not knowledge.** The file is hidden with `.thought-keeper/` and git-ignored
  (it changes only when a visit moves a batch); `reindex`, `rebuild-trees`, `reconcile` and
  `cleanup` leave it alone. Losing it is harmless: the next first acknowledgment starts a clean
  baseline, and only the statistics and the marks are gone.
- **No index table.** The reader endpoints read the file directly; the source comparison uses the
  instants the index already stores (`imported_at`, `url_changed_at`), and the answer comparison
  reads the newest stored creation from `asks/`.

### `interests/<slug>.md`

One Markdown file per standing rule, YAML frontmatter only:

```markdown
---
kind: interest
slug: rust-async
name: Rust async
terms:
  - rust
  - async
  - tokio
exclude:
  - corrosion
kinds: [pdf]
enabled: true
rejected:
  - <source hash>
created: 2026-10-31T10:00:00Z
updated: 2026-10-31T10:12:00Z
---
```

- **The file is the truth.** A rule is a decision (which words mean "this is mine", what to leave
  out, whether it is paused, which sources were rejected), and no index can rebuild it.
- **The slug is the identity.** It is derived from the name once and never moves, so a rename does
  not orphan the queue entries whose `read_later_via` names it.
- **`terms` are the reader's spelling.** Matching folds and stems them; the queue shows them back.
  A multi-word term is a conjunction. At most 12, each 2–80 characters.
- **`exclude` vetoes.** A term that names something the reader does not mean ("corrosion" for Rust)
  makes the source a non-match, however many right words it has.
- **`kinds` narrows** the rule to source kinds; empty means every kind. Sitemap/feed containers are
  never matched themselves — their pages are.
- **`rejected` is the per-source correction.** It lives with the rule because it is a judgement about
  the pair; deleting the rule deletes it.
- **Nothing is written into the source.** A match is not a tag: the queue entry names the slug, and
  the evidence is computed on demand from the claims the vault already has. `reindex` does not touch
  the file; the index has no interest table at all.

### `automations/<slug>.md`

One Markdown file per standing question, YAML frontmatter only. It is a vault record, not an index
row; `reindex` never touches it (ADR 0016).

```markdown
---
kind: automation
slug: morning-digest
name: Morning digest
question: What is new in the claims?
source: 7f3a1c0000000000000000000000000000000000000000000000000000000000
schedule:
  kind: daily
  time: "18:00"
zone: Europe/Berlin
enabled: true
created: 2026-12-01T08:00:00Z
updated: 2026-12-01T08:00:00Z
last_due_at: 2026-12-11T18:00:00Z
last_run_at: 2026-12-11T18:00:05Z
last_run_id: 01JG0000000000000000000000
last_status: succeeded
last_ok_at: 2026-12-11T18:01:00Z
---
```

| Key | Owner | Meaning |
| --- | --- | --- |
| `kind` | service | always `automation` |
| `slug` | service | the identity, derived from the name once and never moved |
| `name` | editor | the rule's label (at most 80 characters) |
| `question` | editor | the question the run asks, as prose |
| `source` | editor | an optional SHA-256 hash that scopes the answer to one source |
| `schedule` | editor | `{kind: daily|weekly|monthly, time: HH:MM, weekday: 0..6, day: 1..31}` |
| `zone` | editor | the IANA zone the wall clock lives in |
| `enabled` | editor | a paused rule keeps its answers and starts no runs |
| `created` / `updated` | service | server clock |
| `last_due_at` | scheduler | the occurrence this attempt served |
| `last_run_at` | scheduler | when the attempt was enqueued (it settles the occurrence whatever the outcome) |
| `last_run_id` | scheduler | the query run row |
| `last_status` | scheduler | `running`, `succeeded`, `failed` or `aborted` |
| `last_error` | scheduler | the reason of the last failure |
| `last_ok_at` | scheduler | the end of the last successful run: the next window's baseline |

- **Two owners, one file.** The editor owns the definition; the scheduler owns the run block. Both
  writes are read-modify-write under the slug's lock, so neither loses the other.
- **The schedule is a wall clock.** Occurrences are built in `zone` with `time.Date`, so a DST change
  moves the instant but never the hour. A monthly day past the month's length runs on the last day.
- **A missed occurrence is served once.** The owed check compares the latest occurrence at or before
  now with `max(created, last_run_at)`. A week of downtime produces one run.
- **Deleting the rule keeps every answer.** An answer stores the slug; a deleted rule falls back to
  the slug in the UI, and its answer remains readable.
