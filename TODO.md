# TODO

Open work and open questions, checked against the code (2026-10-22). Nothing here describes the
present: how the system works is in `AGENTS.md` and `docs/`.

## Superseded backlog (kept as history, not as work)

The old list was written against the **page layer** (`branch`, `concept`, tags on claims, generated
wiki pages). That layer is gone, and the items it asked for are largely resolved:

| Old item | Today |
| --- | --- |
| Merge branches / tags / concepts | **Done:** two curated vocabularies (`topics`, `wiki-tags`) with an alias table; `POST /vocabulary/curate` merges names as a rename. |
| Reuse vocabulary in prompts | **Done:** `list_topics` in distill, the tagger reads the tag aliases, curation sees the catalog. |
| Lint finding for near-duplicate names | **Done:** the vocabulary report aggregates collisions and near-duplicate families into findings. |
| Concepts without a page | **Gone with the page layer.** |

The previous file is in git history; the durable answer it proposed — *a curated vocabulary the
model must reuse, plus a merge action for whatever slips through* — is what the vocabulary verbs now
are.

## Verified open work

1. **The topic prompt contradicts the flat-topic rule.**
   `agents.VocabularyCurateSystem` still says "topics are hierarchical paths `<domain>/<topic>`",
   while the user message, `VocabularyNameRules`, the slug normaliser `NormalizeTopic` and every
   other document say a topic is flat. Only the user message is right; the system prompt should not
   offer a hierarchy. Low risk, but it is a contradiction an agent can follow.

2. **`vault.git.enabled` / `commit_on_write` are not implemented.** The app never runs git. Either
   build commit-on-write (the shape is in `config.example.yaml`) or drop the two knobs so no reader
   believes a setting does something.

3. **CLI verbs for the document steps.** `distill`, `reset` and `rebuild-trees` exist;
   `capture` and a single-source `outline` are API/UI-only. A CLI `capture --source HASH` is the
   obvious gap for headless operation.

4. **Trash retention and restore.** Deletions move to `.trash/`, but there is no restore verb and no
   retention policy; the trash grows until a human empties it.

5. **Human edits to atoms.** The app and the agent own atom files; there is no rule for what happens
   when a human edits one by hand and the claim is derived again. Decide: preserved, overwritten, or
   refused (a status/lock in frontmatter).

6. **TypeSpec.** `spec/main.tsp` is deferred until the API settles. The endpoint surface is stable
   enough to start, but `docs/api.md` must remain the reference while there is no generated spec.

7. **Semantic lint pass (agent).** Deferred. It reuses the query tools plus `report_finding`;
   programmatic lint covers provenance, standalone-ness, vocabulary drift, empty bodies and
   duplicate ids.

8. **MCP tools.** Out of scope for v1 (see the non-goals). Revisit only when the claim workflow is
   stable enough that an external tool surface would not become a second write path.

9. **Cluster count in the Job Queue.** Progress reports attach/new/remaining; whether the reader
    needs a per-cluster counter is open — a cluster has no name, so "37 clusters" is already all
    there is to say.
10. **Cluster centroid cache.** `attach` still walks every claim once per pass to learn the
    document frequencies and the centroid sums — the stream made that walk CHEAP (a page at a
    time, nothing retained), but a per-cluster cache of the centroid's raw (term, tf) sums in
    `clusters/<...>.meta`, invalidated by the existing `Signature` and the claim-set fingerprint,
    would make it O(free + touched records) instead of O(all claims). It changes the RECORD
    format, so it belongs in `docs/storage.md` before the code — and it must keep the arithmetic
    of the stream: the cached sums are corpus-independent tf, the IDF weighting stays at pass
    time.
11. **poppler over a path, not stdin.** `capture` reads the object whole and pipes it to
    `pdftotext`/`pdftocairo` on stdin — per OCR'd page the WHOLE file travels again (a 36 MB PDF
    is held for the entire extraction). Handing poppler the object path removes the parent buffer;
    it trades away "the bytes are the object" at the tool boundary and the `pdf.max_bytes` check
    then belongs where the path is opened.
12. **`Atoms.Scan` reads every claim file, serially.** `reindex` walks 172k atom files (13.6 s warm,
    32 s cold on the reference vault) to answer "what does the vault hold". Nothing on a request path
    uses it any more — deletes answer from the index — so it is a repair-time cost, not a save-time
    one. Streaming it through a small worker pool, or reading only each file's frontmatter, would
    turn a reindex from a hang into a repair.
13. **Source search and tag facets are still scans.** The three source lists (Sources, Bookmarks,
    Attention) are windowed and server-filtered, but `q` uses `instr` over the metadata columns
    (ASCII case folding only) and the tag cloud counts tags by reading two JSON columns. An FTS
    index for source metadata and a cached tag-count table would make both independent of vault
    size.
14. **A record that lost ONLY its `bookmark` flag is not healed.** The tree build restores a
    bookmark's two skipped lights, and the writing path that dropped the flag (re-adding a URL
    recomputed the decision over the reader's) is fixed — but nothing writes `bookmark: true` back
    from the index, because a `false` in the record is a decision, not a hole. An old record still
    carrying the divergence stays that way, and a `reindex` would rebuild it as a document with
    skipped lights. Decide whether the consistency job may heal this one field from the index.

15. **The tag namespaces have no bounded write path.** `source-tags` carries 969 names against a
    target of 200, and neither the summary run nor the tag backfill reads a shelf:
    `sourceTagVocabulary` hands `Canonical` to the prompt, and `normalizeSourceAutoTags` maps only
    through `Absorbed`. The coarsening is what bounds them (it rewrites `Canonical`) and it now runs
    by itself, but the WRITE still grows the set faster than a periodic pass can file it, and the
    shelf refit skips these namespaces because a shelf they do not read would be a record with no
    effect. The follow-up is the topics treatment: prefer the shelf when one exists, and map a
    proposed tag onto the nearest shelf name — it changes the tag prompt's contract, not just a
    lookup.
16. **The assistant's topic digest reads the live catalog, not the shelf.** `topTopics`
    (command_run.go) sorts the catalog by uses — so it is not alphabetical, unlike `list_topics` was —
    but it still offers a catch-all the refit has not evicted and hides a shelf name that carries few
    claims. The `Commands` use case already holds the vocabulary record (`Vocab`) and the band
    (`TopicShelf`), so the fix is the same read `list_topics` now does.

## Open design questions

- **Topic namespace stability.** Topics are free names; two runs can invent `caching` and
  `cache-strategies`. The curation/retopic verbs are the repair; a *naming lock* (ask once per
  document for the topic set, the way tags are curated) is the candidate prevention. Growth makes
  this worse, never better.
- **The publication date has layers it does not read.** A listing card's own date is ignored (the
  article's page usually declares one), a sitemap's `<lastmod>` is a modification and stays unused,
  and a PDF's metadata (`CreationDate`) is not read. The text layer understands English and German
  month names and only a full date under the title, so a page in another language must declare its
  date in metadata to be seen.
- **Claim granularity.** "One claim per atom" is a judgement the model makes. Too fine and the
  Zettelkasten drowns; too coarse and provenance blurs. The audit bounds it from below, nothing
  bounds it from above.
- **Tree-builder heuristics for PDF.** The deterministic heuristic ships and is tested. Whether a
  model should correct tree *shape* stays open (it names the document title only).
- **OCR quality.** Languages, DPI, page limits and timeout are configurable; poppler + tesseract stay
  the default. The open part is measuring OCR harm, not adding engines.
- **Reading an authenticated page without the human's help.** Today a blocked URL is reported and the
  human attaches a saved page (`POST /sources/{hash}/attach`); the app never holds a credential. The
  three candidates, in the order they were weighed:
  - **Per-host headers/cookies** (`fetch.auth: [{host, headers}]`, env-expanded, redacted everywhere).
    Cheap, works for API-ish sites and long-lived tokens; cookies expire silently and an article
    behind a CSRF flow still fails. Would be opt-in, never the default path.
  - **A browser extension or bookmarklet** that posts the current page to the app. The app would need
    a token and an origin policy first — as it stands, any website could write into the vault.
  - **An archived copy** (Wayback) as a fallback for public paywalls and dead links. Only honest with
    the provenance recorded (`archived_from`), and useless for what was never public.
  Deliberately **not** candidates: a headless browser (the stack forbids CGO and it still cannot log in
  for you) and reading the browser's cookie database (encrypted per platform, silent credential use).
- **Paywall detection is a phrase list.** `internal/infrastructure/gateways/wall.go` recognizes the
  markers it knows; a site that gates its text without saying so still reaches the converter, and a
  teaser above `capture.min_text_chars` would be distilled. The honest fix is a per-site hint the
  human can set ("treat this host as paywalled"), not a longer list of phrases.
- **Feeds are XML-only.** RSS 2.0, RSS 1.0 (RDF) and Atom are read; **JSON Feed** is not, and a feed
  that paginates (`?page=2`) is read as the page it is. A feed source keeps the pages it once listed
  by design; whether a vault should offer "prune feed items older than N" is open — it would be a
  human action, never an automatic one.
- **EPUB is text-only.** A book's figures, cover and alt text are dropped (and counted in the source's
  log), because a claim cites text; a fixed-layout or image-only book is refused as
  `unsupported_source`. Whether alt text should become part of a part is open. So is a URL that
  answers with `application/epub+zip`: the fetch path stores a Markdown snapshot, so a book served
  over HTTP is not read as a book — it would need a fetch → object → capture path of its own.
- **The manual-addition precedence is per URL, not per host.** Adding `https://example.com/a` releases
  that page; a later sitemap refresh that no longer lists it will not delete it, but the sitemap's
  other pages stay owned. A "this site is mine, never own its URLs" rule is not implemented.

## Reader marks and interests (open work)

1. **"Watch this topic" is not a gesture yet.** An interest CAN be seeded from a source (its topics
   and labels become the draft's terms, `?interests=1&seed=<hash>`), but the Claims lens's topic
   chips only filter. A "watch" action there would reuse the same prefilled editor; no matcher
   change.
2. **The backfill runs on the save request.** "Queue the existing matches" walks the vault inside the
   `POST /interests` call. It is explicit and rare, but on a large vault it should become a job with
   a line in Status, like the summary backfill.
3. **The matcher is lexical, so a paraphrase is invisible.** An interest on "caching" catches
   "cache", "caches" and "caching", not "keeping a copy close". That is the house rule
   (`similarity ≠ relevance`), not a bug — but the editor's preview is the place to say it when a
   rule catches nothing.
4. **No per-interest volume guard.** A broad rule can fill the read-later queue; the answer today is
   pause, tighten the terms, or reject a source. Whether a rule needs a "at most N per day" knob is
   open — a silent cap would hide matches, which is worse than a long queue.
5. **Favorites stop at sources and wiki pages.** A claim has no star, because the atom file is the
   agent's and the queue is about reading. Whether "keep this claim" deserves a mark of its own (and
   where it would live) is open.

## Automations (open work)

1. **Automated answers have no retention policy.** A rule keeps producing `asks/<run-id>.md` files
   forever, and nothing prunes them; unlike the assistant's `commands/`, an Ask is a record the
   reader may still want. A retention rule (e.g. "keep the last N automated answers per rule") would
   need a record field naming the rule and a cleanup pass; for now the growth is intentional and the
   ask is kept like every other answer.
2. **A failed rule has no explicit retry button.** "Run now" re-serves the occurrence, and the next
   scheduled occurrence covers the failed gap; whether the manager needs a "retry the failed window"
   action of its own is open.
3. **The zone is fixed at creation.** The editor shows the rule's zone but the browser does not offer
   a picker beyond the stored value; a reader who moves to another time zone must edit the zone by
   hand to keep "18:00" meaning their local evening.


## Listings (open work)

1. **A declined card comes back.** A blog index declares more than articles: a pinned event, a promo
   banner, a job ad. The listing owns everything it declares, so deleting one card is refused
   (`dependent_source`) — the answer is a per-owner **skip list** in the parent's `.meta` that
   `QueueListing` (and `QueueFeed`, which has the same gap) honours, with "do not collect this" in
   the rail.
2. **A sitemap is sometimes the better list.** When the human adds a blog index, probe
   `robots.txt`/`/sitemap.xml` first: a sitemap that covers the same path is complete and needs no
   layout heuristic. Neither example here qualifies (agilealliance's is a mixed 500-URL list,
   beehiiv's a 29-URL site list), but many WordPress sites do.
3. **Heading-less cards without dates are not detected.** The rules need a heading, a date or a
   shared path prefix; a grid of plain title links is stored as a bookmark unless the reader forces
   `listing: true` through the API. There is no UI affordance for the forced path yet.
4. **The initial walk does not resume.** It runs in the background, page by page, and rewrites the
   listing's snapshot after each page — but a restart mid-walk leaves the rest of the archive
   unread, and nothing queues it again. A job in the URL queue would make it resumable.

## Ideas

- Wiki / Notes Overlay / Flyover to scribble with links
- Wiki Pages as basis for LLM suggestions (mixed document)
- Wiki Folders (with Hierarchy); or with labels (original GMail-style)
- Overarching "Groups" of sources (can already be marked in a Wiki Page), which will function as Ask contexts

## The assistant (open work)

1. **A command can be lost between windows.** The `command` event is a live frame: a window whose
   stream is reconnecting when a command is published misses it and does not follow. The record
   still exists and the Start lens lists it, but "the Pi navigated, the laptop did not" is the
   failure mode to close. The shape: a `since` read on reconnect (`GET /commands?limit=1` plus the
   `at` of the last frame this window applied), bounded to a short window so a cold start does not
   jump to an old command.
2. **`tag_scope` has no column.** Human tags and auto tags are one flat list in a command; "only my
   own tags" is not exact. A column plus a reindex backfill would make it a real dimension. A host
   is no longer missing: the lexical channel matches the URL, so "sources from heise.de" is a text
   filter.
3. **Cross-entity commands are one step, not a join.** "Claims from the sources I added last week"
   is not expressible: `claims` commands read claims, `sources` commands read sources. The join
   exists in the data (atoms cite a source hash); the DSL needs a `from_source` clause and a
   two-step resolution.
4. **The criteria are not editable in the UI.** The banner shows the reading; correcting it means
   typing a new command. An editable chip (drop "added last week", keep the rest) would make a bad
   parse a one-click fix and re-resolve the set.
5. **A person has no profile.** The vault stores no authors, so "from/by X" is read as "about X":
   the lexical channel finds direct mentions and the vocabulary adds the person's core ideas. A
   curated person profile (name → topics/tags) would make "about DHH" repeatable instead of relying
   on the model's term expansion.
6. **A mention that never became a claim is invisible.** The lexical channel reads `atoms_fts` and
   the source metadata; the outline's `source_nodes_fts` is not scanned. A name that lives only in
   an undistilled node needs that channel (or a distill pass).
7. **A time window lives only in the record.** The address does not carry it, so a bookmark on
   "added yesterday" dies with the record. A named `window` filter on the Sources/Claims/Wiki lists
   would make it durable, like a tag.
8. **Voice.** The input adapter is still the only missing piece: stage 2 records an utterance in the
   PWA (secure context via the TLS proxy) and posts the transcript to the same `POST /commands`.
   Nothing in the backend changes. The iOS fallback is the keyboard's own dictation
   (`SpeechRecognition` does not exist on iOS); the assistant field must say so instead of failing
   silently.
9. **`assistant.max_items` cuts a set silently for the LIST.** The banner says "showing 100 of 340",
   but the windowed list's count is the set's size — 100, not 340 — so the scrollbar is the size of
   the record, not of the vault. That is honest for a materialized set, but a reader who expected
   "all 340" needs the number in the banner to be the thing they see; consider raising the cap or
   paging the resolution.
10. **A mapped subject waits on the terms model.** The live runs took 9–13 s for the expansion, and
    the assistant is synchronous. Skip the call when the request's own words already produce a
    strong name, and cache the terms per subject for the retention window.

## Refresh and start-up cost

1. **A clean shutdown should skip the full start check.** The check now runs once instead of three
   times (a stale member is no longer a rebuild reason), but on a 359k-claim vault the remaining scan
   is still minutes of exclusive time on every start. A marker written at start and removed on a
   graceful shutdown would let a clean start skip it; only a crash (`kill -9`, power loss) needs the
   full check.
2. **A manifest for the cluster records.** `NeedsRepair` still opens all cluster `.meta` files and
   loads every membership into Go maps. A persisted `(cluster_id, size, mtime, signature)` would let
   it `stat` instead of parse, and compare signatures instead of whole membership sets.
3. **Tolerance beyond one percent.** The rebuild keeps a part's claims while at least 99 % of its
   words survive (after the whitespace normalization). That is a deliberate trade: a claim can survive
   a text it no longer exactly cites. Raising it needs a better diff (a changed number is one word)
   and a decision about provenance, not just a bigger threshold.
4. **Clusters as records, not as a cache.** `clusters/**/*.meta` is gitignored and a reindex may
   delete a record whose members the index cannot confirm. The association layer is the valuable
   artifact; the SQLite membership is the cache. Decide whether the record joins the vault's history
   and stops being removed on an unverified atom set.
5. **A page that drifts forever is never re-derived.** A change below the materiality threshold keeps
   the stored snapshot, so the drift accumulates — but a page that gains two words a week may take
   months to cross the floor, and until then its claims describe an old version. That is the intended
   trade (no model call for noise) and the per-source Refresh is the escape hatch. If it turns out to
   bite, a maximum age (`capture.change_max_stale`, e.g. 90 days, `0` = off) would force one event per
   period without turning the threshold back into a poll.

## Provisional feed copies

1. **Change records written before ADR 0008 are still on disk.** A feed copy replaced by its page used
   to be an event, so a vault from before 2026-11-20 carries `<hash>.changes.md` for sources that were
   a minute old, comparing a copy with its page (often a whitespace reflow). Nothing in the record
   says it was a handover — the only discriminator is the source log's
   `the page replaced the feed copy` around the record's time — so removing them needs a `reconcile`
   rule that reads the log, or a decision to leave them as history.

## Config

1. **`capture.dedupe_by_url` is inert.** No code reads it: URL identity is the hash (of the URL), so
   "one source per URL" is how the store works, not a switch. It is read-only in the overlay for that
   reason. Either give it a real meaning (e.g. merging two URLs that redirect to the same page) or
   drop it from the config and the example file.
2. **The apply is not in the Job Queue.** The PUT writes the file and queues a goroutine; the overlay
   polls until the file and the process agree. A long document step can make that poll time out (the
   overlay then shows the drift with Apply). A real job row in Status would name what the apply waits
   for, like the repair does.
3. **Restart automation, only if it is ever needed.** No writable knob needs a new process; the
   read-only knobs (vault/index paths, the listener, the tray) are deliberately not editable. If a
   future knob does, prefer `syscall.Exec` in-process on Unix over telling the reader to restart a
   remote instance — and check the tray and the endpoint file first.
