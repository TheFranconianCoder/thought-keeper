# Thought Keeper — data model and index

Entities, identifiers, the SQLite schema and the derived values that are never stored. The vault
files themselves are described in `storage.md`; the index is a **cache** and never decides what is
true.

## 1. Entities

| Entity | Meaning |
| --- | --- |
| `Source` | An immutable input: `id`, `hash`, `kind`, `ext`, `path`, `url`, `title`, `original_name`, `tags` (human labels), `auto_tags` (derived labels) and `auto_tags_at`, the reader's marks (`favorite_at`, `read_later_at`, `read_later_done_at`, `read_later_manual`, `read_later_via`), `bytes`, `pages`, `tree_state`, `steps`, `url_status`, `url_checked_at`, `url_changed_at` (the last time the stored snapshot's BODY was REPLACED — the event threshold is `capture.change_min_words` / `change_min_percent` / `change_min_word_length`; a drift below it keeps the bytes, a title change is a correction and never touches this column, and `url_checked_at` is only the last fetch), `bookmark`, `meta`. |
| `SourceNode` | A tree node: `node_id`, `parent_id`, `depth`, `ord`, `title`, `summary`, `start_page`, `end_page`, `text_hash`. |
| `Atom` | One claim: `id`, `topic`, `claim`, `type`, `status`, `body`, `sources`. |
| `WikiPage` | User-authored Markdown: `id`, `title`, `tags` (human), `auto_tags` (derived), `urls`, `source` (stable `WikiHash`), `favorite_at`, timestamps, body. |
| `Cluster` | A titleless association: `id`, `atoms`, `signature`, `created`, `updated`. |
| `ClusterMembership` | One cluster→atom edge. |
| `Link` | An atom edge: `from_id`, `raw_target`, `to_id`, `alias`, `heading`, `occurrences`, `position`. |
| `PartState` | How far one part has been derived: `node_id`, `state`, `reason`, `atoms`, `run_id`. |
| `LintFinding` | Health result: `layer`, `kind`, `severity`, `subject_kind` (atom/cluster/source), `subject_id`, `message`. |
| `StepStatus` | One step's state for one source, persisted in the source's `.meta`. |
| `Vocabulary` | A namespace's canonical names and what they absorbed. Three namespaces: `topics`, `wiki-tags` and `source-tags`. |
| `Interest` | One standing rule: `slug` (identity), `name`, `terms`, `exclude`, `kinds`, `enabled`, `rejected` (source hashes), `created`, `updated`. A FILE record (`interests/<slug>.md`), not an index entity; its matches are computed on demand. |
| `Automation` | One standing question: `slug` (identity), `name`, `question`, optional `source` scope, `schedule` (`kind`, `time`, `weekday`, `day`), `zone`, `enabled`, `created`, `updated`, and the scheduler's run block (`last_due_at`, `last_run_at`, `last_run_id`, `last_status`, `last_error`, `last_ok_at`). A FILE record (`automations/<slug>.md`), not an index entity; occurrences and the window are pure arithmetic over it. |
| `ReaderState` | The **seen watermarks**: ONE instant per batch. `sources_seen_at` bounds the source batch (arrivals and content changes); `asks_seen_at` bounds the answer batch (finished answers). Only the matching list moves its instant; Start only summarizes. A FILE record (`.thought-keeper/reader/seen.md`), one per vault, never per client, with **no index table** — `reindex` leaves it alone. |
| `Run` | One run: `op` (`pipeline` \| `query` \| `lint` \| `vocabulary` \| `tag` \| `summary`), `step` (capture/outline/distill/cluster), model, tokens, status, and the question for a query. |
| `StepRecord` | One tool call of a run: `tool`, argument/result digests, error flag, duration. |
| `Command` | One assistant request: `id`, `text`, `lens`, `criteria`, `items` (the materialized set, in order), `total`/`vault`/`scanned`, `url`, `generated`, `created`. A FILE record (`commands/<id>.md`), short-lived, with **no index table** — the directory is read directly, like `asks/`, and `reindex` leaves it alone. |

## 2. Identifiers

- **Atoms, clusters, wiki pages and runs use ULID** (16-byte `BLOB`), Crockford Base32 on the wire.
- **Sources are addressed by SHA-256** (hex `TEXT`, unique). A URL's address is
  `sha256("url:" + url)`; a wiki page's representation is `WikiHash(id)`.
- **Topics and tags are names**, not ids.

## 3. Index schema

`index.db` lives in the vault root and belongs to exactly one vault. It is derived: `reindex` +
`rebuild-trees` rebuild it from `sources/`, `atoms/`, `wiki/`, `clusters/` and the vocabulary. The
index is disposable — deleting it loses nothing but time.

### Migrations

| File | What it does |
| --- | --- |
| `00001_initial_schema.sql` | the whole shape: tables, indexes, FTS5 tables, `PRAGMA user_version = 20261022` |
| `00002_run_op_tag.sql` | rebuilds `runs` so `op` also accepts `tag` (SQLite cannot alter a CHECK in place) |
| `00003_atoms_updated_index.sql` | an index on `atoms(updated_at)` for the incremental reads |
| `00004_run_op_summary.sql` | rebuilds `runs` so `op` also accepts `summary` |
| `00005_source_tags.sql` | adds `sources.tags` (a JSON array): the mirror of the human labels in the source record |
| `00006_source_auto_tags.sql` | adds `sources.auto_tags` and `auto_tags_at` (the agent's labels and the backfill marker) |
| `00007_drop_atom_links.sql` | drops `atom_links` (a claim body has no links) and raises the shape marker |
| `00008_sources_imported_at.sql` | an index on `sources(imported_at)` for the recency window |
| `00009_sources_kind_epub.sql` | rebuilds `sources` so `kind` also accepts `epub` (a book's chapters are captured like a PDF's pages) |
| `00010_sources_shelf.sql` | adds the reader's marks to `sources` (`favorite_at`, `read_later_at`, `read_later_done_at`, `read_later_manual`, `read_later_via`) plus the two indexes the queue and the star filter read |
| `00011_sources_published_at.sql` | adds `published_at` and `published_from`: the date a source declares for itself and the layer that found it (a record, restored by a reindex) |
| `00012_sources_url_changed.sql` | adds `url_changed_at`: the last time a URL snapshot's readable content actually changed (a record, restored by a reindex) plus the activity index the Sources list orders by and the partial index the "updated" filter reads |
| `00013_sources_url_checked_index.sql` | a partial index on `sources(url_checked_at)` for URL sources: the paced refresh asks "which page has waited longest?" once per gap, and without it every ask would sort the whole URL set |
| `00014_sources_bookmark_index.sql` | a partial index on `sources(bookmark)` for bookmarked rows: the bookmark badge and the Bookmarks lens read that count on every doctor report, and without it each read scans the whole source table |
| `00015_runs_truncated.sql` | adds `runs.truncated`: a run that answered from what it had read because its research budget was spent, so a partial answer never reads as a complete one |

A schema change is a **new** migration; a change of vocabulary is done in the initial file with the
database thrown away. The initial file writes the shape marker (`PRAGMA user_version`), and
`persistence.Open` compares it with `persistence.SchemaVersion` (20261022).

A mismatch is a state the app **reports and never repairs**: the index lives in the user's vault.
The start-up log, `GET /api/v1/status` (`index.outdated`) and `thought-keeper status` carry the
sentence — which file it is and what to do ("delete it and reindex; the vault is the truth").

### Tables

```sql
sources(id, hash, kind, ext, path, url, title, original_name, bytes, pages,
        tree_state, steps, url_status, url_checked_at, url_changed_at, bookmark, imported_at, meta,
        published_at, published_from,
        tags, auto_tags, auto_tags_at,
        favorite_at, read_later_at, read_later_done_at, read_later_manual, read_later_via)
source_nodes(source_id, node_id, parent_id, depth, ord, title, summary,
             start_page, end_page, text_hash)
atoms(id, topic, path, claim, body, frontmatter, type, status, body_hash,
      size, mtime, created_at, updated_at, indexed_at)
atom_sources(atom_id, source_id, node_id, ocr)
clusters(id, signature, created_at, updated_at)
cluster_atoms(cluster_id, atom_id)
runs(id, op, step, model, target_id, status, prompt_tokens, completion_tokens,
     total_tokens, iterations, truncated, answer, question, error, started_at, ended_at)
run_steps(run_id, seq, tool, args_digest, result_digest, is_error, duration_ms)
distill_parts(source_id, node_id, state, reason, atoms, run_id, updated_at)
lint_findings(id, run_id, layer, kind, severity, subject_kind, subject_id, message, created_at)
atoms_fts        -- external content over atoms(claim, body)
source_nodes_fts -- external content over source_nodes(title, summary)
```

Notes that matter:

- **`source_nodes.text_hash`** is non-empty exactly for a node that carries text: one such node is
  one **part**, so this column decides "how many parts does this source have".
- **`sources.pages` is the format's own sequence**, never a part count: a PDF's pages, an EPUB's
  **chapters** (one spine document each). The reader labels it by kind.
- **`sources.tags`** and **`sources.auto_tags`** are JSON arrays mirroring the human and derived
  labels in the source's `.meta` record. The record is the truth; `reindex` restores the columns from
  it, and the source-tags vocabulary reads them instead of opening one file per source.
  `auto_tags_at` (NULL = never tagged) is the backfill marker: a completely distilled source without
  it is owed one derivation pass, and an empty answer still stamps it so the pass does not repeat.
- **`sources.url_checked_at` and `sources.url_changed_at` are different facts.** The first is when
  the page was last FETCHED; the second is when its readable BODY last actually differed, and it
  is a record (`changed_at` in `<hash>.meta`) restored by a reindex. A title change is a **correction**,
  not a change: it lives in `sources.title` (mirrored from the record with `SetTitle`) and in the
  snapshot's frontmatter, and it never sets `url_changed_at`. The Sources list orders by
  **activity** — `COALESCE(url_changed_at, imported_at)` — so a materially rewritten page takes its change time
  and rises like an arrival does, while a check that answered the same page moves nothing, and a
  retitled row keeps its place. The `changed=1` filter selects exactly the non-NULL rows.
- **A source window bounds exactly ONE timestamp.** `activity` chooses it: `added` (arrival,
  `imported_at`, the zero value), `updated` (the last material body change, `url_changed_at`) or
  `any` (either). `since` is inclusive, `until` exclusive, and a zero bound is open. **New wins:** a
  source that arrived inside the window is new even when its page also changed, so the `updated`
  half excludes arrivals inside the window and the two sets are disjoint. Only a URL page can be
  updated, and only the LAST change is stored — an earlier change inside the window is invisible
  once a later one is recorded. `published_at` is shown, never ordered or filtered on.
- **`sources.favorite_at` / `read_later_*`** mirror the reader's marks from the source record. The
  record is the truth; `reindex` restores the columns from it. The queue is "open" exactly when
  `read_later_at IS NOT NULL AND read_later_done_at IS NULL`, and it is ordered by `read_later_at`
  (oldest first), not by arrival. `read_later_via` is a JSON array of interest slugs.
- **There is no interest table.** A rule is a file (`interests/<slug>.md`) and its matches are a
  pure function of the source's claims, topics, title and labels read at the moment somebody asks —
  so an edit never leaves a stale membership behind, and a reindex has nothing to rebuild.
- **There is no automation table.** A rule is a file (`automations/<slug>.md`); its occurrences and
  the window it covers are computed from the rule's `schedule`, `zone` and run block. The answers it
  produces are ordinary `asks/` records whose `automation` block names the slug and the absolute
  `from`/`to` window; the rule's name is resolved at read time and never stored.
- **`runs` is append-only audit.** `op` names the class of work, `step` names which of the four steps
  a pipeline run executed. `tag` is a wiki-page tagging run, `summary` a source's overview run.
  Nothing rebuilds it.
- **`distill_parts` is a record, not a cache.** "Has claims" is not "finished": a run can stop
  mid-part, and a resumed run must redo such a part, never skip it. The same records are mirrored in
  the source's `.meta`.
- **The doctor report's counts are index reads.** `failed` uses the same
  `instr(steps, '"state":"failed"')` predicate as the Sources list's filter (`steps` is compact
  `json.Marshal` output, so no JSON parse per row), `unclustered` is "claims minus clustered claims"
  over `idx_cluster_atoms_atom` rather than a correlated `NOT EXISTS` per claim, and `bookmarks` is a
  partial-index count. The Status lens, the badges and the Start pulse all read these on every
  `/status`; they must stay in the milliseconds on a six-figure vault.
- **FTS5 is external-content**; triggers (created and rebuilt by `persistence.EnsureFTS`) maintain it.
  If the bundled SQLite lacks FTS5, `status` shows `search: degraded` and search falls back to
  `LIKE`.
- **The page layer is gone:** no `notes`, `note_tags`, `note_links`, `note_atoms`,
  `note_successors`, `notes_fts`. There is no tag table and no page address. Wiki pages are files,
  and clusters have no prose.

### PRAGMAs

Set per connection in the DSN: `journal_mode=WAL`, `busy_timeout=5000`, `foreign_keys=ON`,
`synchronous=NORMAL`. The pool is small (4), not one connection: WAL lets readers and the writer work
at the same time, and a single connection let one slow aggregate stall every write. An in-memory
index keeps **one** connection — every connection to `:memory:` is a separate database.

## 4. Derived values (never stored, always computed)

- `clusters_of(atom) = cluster_atoms WHERE atom_id = atom.id`
- `atoms_of(cluster) = cluster_atoms WHERE cluster_id = cluster.id`
- `topic_counts` (claim topics, with claim counts)
- `unclustered = atoms with no cluster_atoms row` — the backlog of step 4
- `read_later` = open queue count; `read_later_interests` = open entries with a non-empty
  `read_later_via`; `favorites` = starred sources. The queue's per-interest slice is
  `read_later_via` matching a slug
- `interest_match(source, rule)` = the lexical evaluation of `interests.ForSource` + `Evaluate`;
  never stored, never a tag
- **new** = a source whose `imported_at` is later than the sources watermark; **updated** = a source
  whose `url_changed_at` is later (and that did not also just arrive). The watermark is one file
  record that only the Sources visit advances, to the newest activity — the change time when there is
  one, otherwise the arrival; the Start statistic counts the same two windows, so the summary and the
  marks agree. `imported_at` is a record in `<hash>.meta` as well as an index column, so a reindex
  restores the arrival instead of stamping now on every source; the index column is the cache.
  The comparison is client-side on the instants the payload already carries
- **activity roots** = the MAIN sources a Start batch touches: each source in the two windows
  (`arrived_since`, `changed_since`) counted once under the source that owns it
  (`json_extract(meta,'$.parent_hash')`), an owner-less child as itself. The statistic's number is
  the batch; the chips are these roots
- `graph` = cluster membership + provenance edges (source node → atom)
- `atom_count` of a source counts **resolvable** claims, never provenance rows alone
- the fourth light of a source is derived from its claims and their memberships, never stored

## 5. Reindex

`reindex` rebuilds the index from the vault:

- **sources** from the content-addressed store, with identity from `<hash>.meta` (kind, URL,
  bookmark, original name, title, language, origin, wiki page, parent hash, sitemap marker, feed
  marker, listing marker, from-feed copy marker and its `text_chars`, wall, the render engine when a
  browser read the page, attachment: `attached`/`attached_from`/`attached_hash`);
- **atoms** from their Markdown files; a claim whose every source is gone is trashed, a partial
  provenance is pruned and the file rewritten;
- **clusters** from their records; a member that no longer exists is dropped, an empty record is
  removed, and a row without a record is deleted;
- **`source_nodes`** from the `.outline` sidecars; **`distill_parts`** from the `.meta` records;
  **FTS** from the content.

It never decides from the index alone: the vault is the truth and the index is the cache. The
append-only audit (`runs`, `run_steps`, `lint_findings`) is not touched.

**A rebuild must not destroy what it cannot read.** Three rules hold it to that, and they exist
because one timed-out rebuild once trashed thousands of claims:

- **An unreadable claim file aborts the pass.** A file that cannot be decoded (or carries no id) is
  reported, never skipped — a missing row must never be mistaken for a lost claim.
- **A failed lookup is not a missing source.** A source is gone only when neither its record nor its
  object is there. Any other error (a canceled context included) aborts the rebuild.
- **A partial atom phase never re-arms parts.** If any claim could not be indexed, the part records
  are left alone: re-arming them would make the pipeline re-distill a document whose claims are
  still on disk.

The rebuild never deletes a claim FILE: a row whose file is gone is dropped, and that is all.
