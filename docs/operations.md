# Thought Keeper — operations

Running the app, configuration, the CLI and the operating rules that keep the vault and the pipeline
consistent. The domain model is in `AGENTS.md`, the steps in `pipeline.md`, the UI in `pwa.md`.

## 1. Running the app

- **One binary, launched by the user.** `thought-keeper` (or `app`, or `serve`) brings up the
  in-process services (HTTP on loopback, the inbox watcher, the agent workers) and a **tray icon**.
- **The UI is the PWA.** On start the app hands its address to the operating system, preferring the
  installed PWA's own launcher (browser-written) over the plain URL handler (`app.smart_open`).
  `--no-open` only logs the address; `--headless` runs without a tray and without opening anything.
- **Single instance.** A second launch cannot take the vault flock; it reads the runtime endpoint,
  pings the running instance (`GET /api/v1/status`) and opens that instance's UI (exit `0`). The UI
  itself owns the one-window rule (a BroadcastChannel election).
- **Port discovery.** `server.addr` is fixed (default `127.0.0.1:9210`) or ephemeral
  (`127.0.0.1:0`). The running instance writes its address and a lock to a runtime file so the CLI
  finds it.
- **Loopback only, no token, no CORS.** Secrets come from the environment.
- **Graceful shutdown.** Quit finishes or aborts running runs, flushes the index and releases the
  vault lock. The tray offers *Open* / *Pause watcher* / *Quit*; autostart is opt-in.

## 2. Configuration

Two YAML files, one effective configuration. The **machine's config** is `--config PATH` (default
`$XDG_CONFIG_HOME/thought-keeper/config.yaml`), with `${ENV}` expansion; in development a `.env` is
loaded automatically (cwd, next to `--config`, `$XDG_CONFIG_HOME/thought-keeper/.env`) and **never
overrides real environment variables**. The **vault's config** is `<vault>/vault.yaml` (optional,
next to `index.db`).

The effective value is: the code's default, then the machine's file, then the vault's file. A vault
key the vault file declares **wins**, so it travels with the vault and a vault moved to another
machine keeps its content settings; a key the file leaves out falls back to the machine, so a vault
without `vault.yaml` behaves exactly as before. The machine's line for a key the vault now declares
is not deleted: it stays as the fallback if the vault stops declaring that key. Only the knobs that
describe the corpus live there:
`language.claims`, `language.summary`, the `capture.*` cadences and thresholds, `ocr.languages`,
`assistant.retention` and every `cluster.*` value. Everything else — paths, the listener, models,
parallelism, tools, the assistant prune cadence — belongs to the machine and is refused in
`vault.yaml`.

**`config.example.yaml` is the reference.** Every section carries comments; keep it and this doc in
sync when a knob changes. Sections:

| Section | Holds |
| --- | --- |
| `app` | `tray`, `autostart`, `smart_open`, `memory_limit_mb` (soft heap ceiling, 0 = none) |
| `server` | `addr` (loopback, fixed or `:0`) |
| `vault` | root, sources, inbox, atoms, wiki, clusters, asks, automations, vocabulary, interests, trash, `git.ignore_derived` |
| `index` | `path` (vault-root-relative), `favicons` |
| `openai` | base URL, key, per-phase base URL/key (`base_url_compile`, `api_key_compile`, `base_url_reason`, `api_key_reason`), `model_compile`, `model_reason`, reasoning efforts, retries, timeout, headers |
| `pipeline` | auto, auto_distill, debounce, run/cluster timeouts, parts per run, parallel parts/runs/queries, auto_continue, reconcile interval/batch |
| `cluster` | the quality gates of the claim graph (no model) |
| `assistant` | command `retention` (`168h`), `prune_interval` (`24h`), `max_items` per materialized set, `scan_limit` per resolution |
| `capture` | URL dedupe, refresh interval (default `168h` — weekly for pages/sitemaps), feed/listing interval (default `24h` — daily), `refresh_min_gap` (default `1m` — the whole update path takes one source in per gap: a due refresh, a discovered page, a feed's copy, an inbox drop, and that source's fetch plus its document steps; empty or `0s` = a burst), `min_text_chars`, `listing_max_pages` (default 100 — the initial walk of a listing's pagination), `change_min_words` / `change_min_percent` / `change_min_word_length` (default 40 / 1 / 5 — how many words a page change must move, how large a share of the stored page it must be, and how long those words must be on average, before it counts as an event and replaces the snapshot; `0` words = every difference counts, `0` percent = only the floor) |
| `fetch` | timeout, max bytes, user agent, `allow_private` (SSRF guard) |
| `browser` | the OPTIONAL local renderer: `path` (empty = `lightpanda` from PATH), `timeout`, `wait`, `wait_until` (default `networkidle` — `load` dumps the shell of a single-page app), `load_stylesheets`, `obey_robots` |
| `pdf` | text tool, max bytes, max pages |
| `ocr` | enabled, rasterizer, tesseract, languages, dpi, per-page threshold, max pages, timeout |
| `language` | `ui` (the PWA's default language), `claims` and `summary` (the language the agent writes in); every one defaults to `en` |

**Optional local tools.** `pdf`, `ocr` and `browser` are tools, not bundled code: the app starts
without them, names them in `status` (`tools.pdf`, `tools.ocr`, `tools.browser`) and degrades
honestly. A PDF without poppler is flagged `unsupported_source`; a JavaScript page without the
browser stays a **bookmark** and is re-read with **Try the page again** once the engine is installed.
Lightpanda is AGPL-3.0 and is **never shipped** with the app: install it from the project's releases
(`mise install` picks it up through the `lightpanda` entry in `mise.toml`) or point `browser.path` at
the binary. There is no Windows build, so a Windows install reads pages from the plain HTTP response.

The UI language is only a default: a reader who switches it in the top bar keeps that choice in the
browser. The PWA ships **English and German**; another `language.ui` value falls back to English.The content languages are the vault's: a claim is written in `language.claims` and an
overview in `language.summary`, whatever language each source arrived in. A value is an ISO 639-1
code (ISO 639-3 when no 639-1 exists). Changing a content language affects **new** runs: existing
claims and overviews are records written in the old language and are never rewritten behind the
reader's back; a reset / rewrite is the explicit way to derive them again.

**The configuration in the app.** The gear in the top bar opens the **Config overlay**
(`?config=1`). It shows the **running process**: every section and knob in file order, the origin of
each value — the config file, the environment (with the variable's name, e.g. `OPENAI_MODEL`) or the
code's default — and whether a change applies in the running process. A path or tool knob shows the
absolute path the process uses (a bare `pdftotext` is resolved on PATH, and *not found* is said
plainly). The overlay re-reads the file on every request: when it no longer matches what the process
runs (an edit over SSH), it says so.

Two sets are writable. The **curated set** is shown unasked: language, the models and reasoning
efforts, `openai.blocked_windows` (the derivation's UTC windows), the inbox / auto-distill / debounce
knobs, parallel runs/queries/parts, the capture cadences, `browser.path`, OCR enable/languages, the
vocabulary shelf ceilings (`vocabulary.topics.max_names` 1,000, `.source_tags`/`.wiki_tags` 200),
`vocabulary.coarsen.automatic` and `vocabulary.retopic.automatic` (the reduction to the shelf runs by
itself) and the heap ceiling. The **Advanced** set is behind
a reveal in the toolbar: the request and fetch timeouts, `openai.retries`/`retry_backoff`/
`max_iterations`/`max_concurrent` (the calls in flight at once), `ask.max_iterations` (the turns one
answer may take: 32 by default, separate from the derivation's ceiling), `pipeline.audit_every` (one part in
n is read against its claims), the run/cluster ceilings, `auto_continue`, the reconcile cadence and batch, the
capture thresholds, the whole `cluster.*` arithmetic, the assistant retention/prune/limits, the
browser switches, the PDF/OCR tools and page ceilings, `app.smart_open`, the shelf's share limits
(`vocabulary.shelf.max_share` 0.02, `vocabulary.shelf.min_share` 0.0001: a topic above or below them is
judged by its share of all claims, see ADR 0009), how long one automatic vocabulary pass may hold the
exclusive gate (`vocabulary.coarsen.budget`, `vocabulary.retopic.budget`, 15m each) and the shelf's
refit cadence (`vocabulary.shelf.refit_interval`, 24h). A search shows a match whichever set it
belongs to.

Saving writes the right file first: a vault-scoped key goes to `<vault>/vault.yaml` (created on the
first such save, carrying only the keys that save touched), everything else to the machine's config.
Comments are preserved, a `${VAR}` stays a reference, each file keeps its old bytes as `<file>.bak`,
and the merged result is revalidated before either file is replaced. Then the configuration is
**applied in the running process**: the wiring is rebuilt and
swapped behind the exclusive gate, so a running document or cluster step finishes first and no use
case is mutated under a run. The answer says the apply is queued; the overlay follows the read until
the file and the process agree. A change made over SSH is applied with **Apply the file**. The
overlay shows the vault's file under the machine's config once it exists, and its rows carry the
source chip `VAULT` instead of `CONFIG`.

An advanced value takes effect where it is read: a timeout, a retry or a capture threshold applies
to **new** work (a run already in flight keeps what it started with), and a `cluster.*` value applies
on the **next cluster pass** — the overlay never starts a pass by itself. The assistant prune cadence
is read on the consistency worker's tick (and checked every minute even when the consistency pass is
off), so turning it on or off needs no restart.

**The derivation's hours.** `openai.blocked_windows` lists UTC ranges (`HH:MM-HH:MM`, start
inclusive; `23:00-02:00` wraps midnight) in which the derivation may not call the model: outline
naming, distill, summaries, source and wiki auto tags, the vocabulary curation, the coarsening and the
retopic. Ask, the assistant, capture (fetch, extract, OCR) and the cluster step are not held. The default is
DeepSeek's pair, `01:00-04:00` and `06:00-10:00`; write `[]` to derive around the clock. The running
process reads the list on every decision, and a call that is in flight when a window opens is cut at
the boundary: its run says `aborted` (deferred, not failed), the work already derived is kept, and
the opening resumes it. While a window is closed the Status lens says so and names the opening, and
a pressed derivation answers `409` with that instant. The windows are always UTC — the provider's
clock, not the reader's zone — and the knob is the MACHINE's (the provider's hours are not a property
of the vault, so it does not travel in `vault.yaml`). The Status note shows that instant in the
reader's local zone (the browser's): the server keeps the instant in UTC and the PWA formats it. The
refusal text keeps UTC because it travels to logs and API clients, not to the lens.

The rest stays read-only: `vault.*`, `index.*`, `server.addr`, `app.tray`/`autostart`,
`openai.api_key`/`headers`/`base_url` (and their per-phase `_compile`/`_reason` pairs),
`fetch.allow_private`, `capture.dedupe_by_url` (URL identity is
the hash, so the behaviour is not a switch) and the non-implemented git switches. Secrets stay where
they are: the API key is reported as *set* or *not set*, never as a value, and `openai.headers`
reveals only the header names.

Models resolve **env → yaml → default**: `OPENAI_MODEL` sets both, `OPENAI_MODEL_COMPILE` /
`OPENAI_MODEL_REASON` override one. The key and the endpoint follow the same rule: `OPENAI_API_KEY` /
`OPENAI_BASE_URL` are shared, `OPENAI_API_KEY_COMPILE` / `OPENAI_BASE_URL_COMPILE` and the `_REASON`
pair override one phase, and a phase that sets neither inherits the shared value — after the
environment has been read, so a `.env`-only key reaches both phases. The patience knobs
(`OPENAI_REASONING_EFFORT_DISTILL`, `OPENAI_TIMEOUT`, `OPENAI_RETRIES`, `OPENAI_RETRY_BACKOFF`) are
environment-reachable too.
`vault.git.enabled` and `commit_on_write` are **not implemented** — the app never runs git; only
`ignore_derived` is real.

## 3. CLI

One binary, two roles: launching it (or `app`) starts the desktop application; every content verb is
a **client of the running instance**. The instance is found through the runtime file or
`THOUGHT_KEEPER_URL`; `status` and `open` also accept `--url`.

| Command | stdout |
| --- | --- |
| `app [--headless] [--no-open] [--config PATH] [--log-level LEVEL]` | log lines (HTTP + watcher; tray unless headless) |
| `open [--url URL]` | opens the running instance's UI |
| `status` (alias `doctor`) `[--url URL] [--json]` | doctor report |
| `new-id` | one ULID |
| `add --path FILE \| --url URL [--bookmark]` | source hash |
| `attach --url URL \| --source HASH --file FILE` | the source's hash, title and size |
| `refetch (--source HASH \| --url URL)` | whether the attached snapshot was replaced, or why it was kept |
| `sources` (alias `list-sources`) `[--kind K] [--limit N]` | one source per line |
| `tree --source HASH` | the tree outline |
| `claim-topics` (alias `branches`) | claim topics with claim counts |
| `atoms [--topic T] [--limit N]` | one claim per line |
| `distill --source HASH [--reset]` | run id |
| `reset --source HASH` | the reset result (tree, claims, parts) |
| `run --id ULID [--json]` | one run (status, tokens, answer) |
| `search --query Q [--layer atoms\|sources] [--limit N]` | matches with snippets |
| `query --question Q [--wait]` | run id, or the cited answer with `--wait` |
| `cluster` | queues the cluster step |
| `lint [--wait] [--kind K]` | run id, or the findings summary with `--wait` |
| `reindex` | counts of indexed/added/removed |
| `rebuild-trees` | count of trees (re)built |
| `models [--config PATH]` | models the endpoint serves |
| `version` | version string |
| `help` | usage |

**Exit codes:** `0` on success, `1` on any error (usage, not found, conflict, rejected, connection,
server, agent). The message on stderr names the cause.

## 4. Task commands

```bash
task build             # CGO-free static binary incl. PWA
task build:linux-arm64 # the same for linux/arm64 (homelab)
task web:install       # install the PWA toolchain (pnpm)
task web:build         # build the Svelte PWA into internal/web/dist
task web:dev           # Vite dev server with HMR; proxies /api
task web:check         # svelte-check + TypeScript
task web:test          # unit tests (SSE parser, source state)
task icons             # render app icons from web/icons/pictogram.svg
task run               # go run ./cmd/thought-keeper app --config config.yaml
task run:open          # run and hand the address to the OS
task run:headless      # no tray (CI, WSL)
task cross             # static binaries (CGO off) for the five release targets
task format:go         # gofumpt -w .
task lint:go           # golangci-lint run
task lint-fix:go       # go mod tidy + go get -u + golangci-lint --fix (upgrades dependencies)
task modernize         # go fix ./...
task unit-tests        # go test -short ./...
task integration-tests # httptest + :memory: SQLite + temp-dir vault
task check             # modernize → format → lint-fix → unit + integration → sqlc:verify → web:check
task sqlc:generate     # sqlc generate
task sqlc:verify       # sqlc vet + sqlc diff
task migrate:up|down|status   # DB=path/to/index.db
task audit             # syft + grype + grant
task hooks             # lefthook install
```

`task audit` builds a CycloneDX SBOM with `syft`, scans it with `grype` (configured in
`.grype.yaml`; fails on high and critical findings) and checks dependency licenses against
`.grant.yaml` with `grant`. The tool versions are pinned in `mise.toml`; `mise install` provisions
them. A finding is tolerated only through an `ignore` rule in `.grype.yaml` scoped to the advisory
ID (and the package, where that narrows it) with its reason written next to it — a withdrawn
advisory or an unreachable fix is the usual case. The stale-database rule of thumb: refresh the
database before adding an ignore, and delete the ignore once the finding is gone.

### Releases

Releases are cut from `main` with the `release` skill in `.opencode/skills/release/`. Each release
ships five static binaries and `SHA256SUMS`:

```text
thought-keeper-linux-amd64
thought-keeper-linux-arm64
thought-keeper-darwin-amd64
thought-keeper-darwin-arm64
thought-keeper-windows-amd64.exe
SHA256SUMS
```

```bash
.opencode/skills/release/scripts/preflight.sh                    # branch, tree, auth, last tag
.opencode/skills/release/scripts/changes.sh                      # commits since the last tag
.opencode/skills/release/scripts/release.sh X.Y.Z
```

The skill writes `.release/title.txt` and `.release/notes.md` (git-ignored) from the commit log.
`release.sh` re-runs the preflight, builds the PWA, cross-builds the five targets with CGO off,
stamps the version, the commit and the build time into `internal/version` via `-ldflags`, verifies
the binary reports the tag, writes `dist/SHA256SUMS` and publishes everything through
`gh release create`. It does **not** commit: the tag points at a commit already on `origin/main`,
and the script mirrors it locally afterwards. Requires `gh auth login`. The macOS binaries are
unsigned, so Gatekeeper may need an explicit allow.

Every release before the first binary release was source-only. `release-commit.sh X.Y.Z <commit>
[--prerelease]` still reproduces that history: it uploads no assets and only creates the tag at the
given commit.

## 5. Debugging

- **Debugging lives in the terminal.** `app --log-level debug` logs every API request, every LLM
  turn, every agent tool call and each run's start/finish. At info, only **writes and failed
  requests** are logged: a successful read is not an event, and an event-driven UI re-reads its
  containers often enough that logging reads at info buried the pipeline in HTTP lines. There are
  two deliberate exceptions: `GET /api/v1/events` stays at info — a stream that opens and closes is
  a disconnect worth seeing — and a missing favicon stays at debug, because a source without one is
  expected. Static assets are debug.
- **Memory is a number, not a feeling.** `GET /api/v1/status` carries `memory` (`heap_mb` live,
  `heap_peak_mb` the high watermark since start sampled every 2 s, named by `peak_work` and
  `peak_at`, `sys_mb`, `num_gc`), the CLI `status` prints the same line, and every cluster pass logs
  its heap at the end. A peak that never rises is idle; a peak that names "the vocabulary curation"
  says which pass to look at — the number without the name starts an argument, the name ends it.
  `app.memory_limit_mb` sets the Go heap ceiling (`GOMEMLIMIT`): the runtime then collects sooner
  and returns memory to the OS on the way down. It is a SOFT target — set below a pass's real
  working set it only buys GC thrashing; 0 (default) leaves the runtime to itself.
- **A document run is bounded** by `pipeline.run_timeout`, the cluster pass by
  `pipeline.cluster_timeout`.
- **Per source**, `<hash>.log` is the story: steps, tool calls, OCR pages, dropped furniture.
- **What the app is doing is listed, not just counted.** `GET /pipeline` carries `jobs`: each source
  a document step holds, the cluster pass, every ask and lint, and what each run reports while it
  works. `running` means EXECUTING; a worker blocked by the gate is `waiting` with the reason — and
  the reason names the REAL holder (the cluster pass, the consistency job, a curation), never a
  guess. A step is marked executing BEFORE the status is published, and running rows come first.
- **The Running list shows EVERY piece of work**, including maintenance passes (reindex, reconcile,
  rebuild outlines, URL refresh, curation).

## 6. The gate, scheduling and runs

- **The API serves before the vault is ready to be written.** Opening the vault, migrating the
  index and building the handler is all that runs before the listener; the FTS triggers and index,
  the consistency check and any rebuild run afterwards. The server is up, reads answer from the
  vault, and every mutation is refused with `503 repairing` plus a `Retry-After` until the index is
  consistent. A cluster record whose membership rows disagree is repaired in place from its record
  file after the check finds the disagreement, and the check runs again; only damage that remains
  leads to a full rebuild (ADR 0013).
  The repair reports its phase and counts (`repair` in `/status` and `/pipeline`:
  search index → checking → sources → steps → claims → clusters → meta), so the top bar and the Status lens
  show a progress bar instead of a connection that looks hung. No deadline bounds the pass: a stall
  watchdog covers the whole start sequence and aborts when the completed count stops rising, and a
  partial pass never re-arms parts or deletes a file. The workers that write start only after the
  repair. A full rebuild writes claims in batches of 500 per transaction.
- **The Status lens's reports are warmed after the start.** The vocabulary health and the duplicate
  scan are full vault reads (hundreds of milliseconds each on a six-figure vault). The start builds
  them in the background — one after the other, so two scans never hold the pool at once — and a
  report older than its TTL is served as it is and rebuilt behind the reader. No visit to Status
  waits for a scan.
- **One gate.** Document steps take the SHARED side of one `sync.RWMutex` (including the outline);
  the cluster step, a vocabulary curation or coarsening, a reset, a delete and every synchronous vault writer take
  it EXCLUSIVELY for its short write batch. The automatic coarsening and retopic passes ask the model
  OUTSIDE the gate and take it only per apply batch, so a slow model cannot block other vault writes.
  A waiting writer blocks new readers. **Ask is never gated.**
- **The barrier is enforced.** `capture` must be complete (or skipped) for every source before any
  outline starts; every outline before any distill; every distill before `cluster`. The rule is one
  function (`entities.StepSet.Ready`) and the scheduler (`App.pumpPipeline`); the workers re-check
  the barrier on the way in. A failure is a barrier, not an invitation to run the next step for the
  other sources.
- **Runs are parallel across operations.** Document runs, queries, lints and tag runs each have
  their own worker; within one operation runs are serialized.
- **A user-initiated run goes first.** Its own queue is looked at before automatic runs; queueing
  never blocks the caller.
- **The automatic re-derivation is bounded.** Progress is a NEW claim or LESS work left; after two
  consecutive runs without progress the app stops and says why.
- **A pump pass claims only what the workers can take** (`2 × parallel_runs + 2`). Claiming the
  whole backlog filled the run queue, blocked one goroutine per overflow and let the watchdog expire
  claims that were only waiting. The pump runs after every finished run.
- **A wait is per STEP, not per source.** "Queued for the outline" and "queued for the distill" are
  two different waits; one flag per source let the outline worker erase the distill's, and the
  watchdog read a live claim as stale (observed: 160 claims released at once).
- **The watchdog never releases a run that is executing.** A claim is stale when nothing is queued,
  no step is executing and it is older than a whole run budget.
- **A run row is closed when its claim is released.** The row is created before the queue hand-off;
  `StartRun.AbandonLeftovers` closes rows a previous process left behind.
- **The pump is coalesced.** `pumpPipeline` only *asks* for a pass; one worker runs it after a quiet
  moment (350 ms) and folds a burst into one pass. The pass reads the index for "which hashes exist"
  instead of a full detail read per hash and step — 154 links used to cost 154 passes of ~780 ms.
- **When the document steps run (automatic).** On add and on start. The start-up consistency check
  runs after the listener is up and before the workers start (writes wait), and always logs its
  outcome (`vault consistency ok`, or the reason it rebuilt): a missing index is rebuilt; a cluster
  record with live members but no row, a row with live members but no record, or a membership that
  contradicts its record triggers a reindex. A record that names a claim the vault no longer holds is
  the normal residue of a re-derivation: it is counted (`stale`) and left for the cluster pass, whose
  first step prunes it — it does not trigger a rebuild, a cleanup or a second scan. A step recorded
  `running` is cleared; a distill `ok` with no claims is open again. The check reads ids, rows and
  memberships — never claim bodies — and it runs ONCE.
- **Missing summaries are filled in the background.** The consistency check reports sources whose
  derivation is complete but whose `<hash>.summary.md` is gone; the app queues two per pass on the
  summary worker (a model call each), so a vault from before the summary existed drains gradually. A
  single source can be written immediately from its Summary tab. The walk measures the backlog; while
  the backfill runs, Status shows **missing / queued / running** (`summary` in `GET /status`), and a
  completed summary leaves the backlog at once.
- **Source auto tags are filled the same way.** A completely distilled source that was never tagged
  (`auto_tags_at` empty) is queued on the tag worker, two per pass; a source tagged with an empty
  answer is not asked again. The human tags are never touched by this pass.
- **A background job keeps the vault honest.** The consistency job walks the vault on
  `pipeline.reconcile_interval` (`pipeline.reconcile_batch` sources per pass) and checks that step
  records match disk; a missing artefact invalidates everything after it. It also asks step 4 for a
  pass when claims are unclustered. The walk runs in TWO phases: the CHECK is read-only and takes no
  gate (a check that queued behind a running document would hold the writer slot and stop every new
  reader); only when it found something does the real pass run, under the exclusive gate. It reopens
  a stopped `distill` step — and clears the stall counter so the pump really tries again — but it
  leaves a `failed` step whose parts say `no_claims` or `max_iterations` alone: that verdict was
  already made, and reopening it on every tick would hold the cluster barrier for ever.

## 7. Vault writes and consistency

- **Two writers, one record — and never a shared temp file.** A source's `<hash>.meta` is written
  through a per-hash lock (read → change → write) and into a UNIQUE temp file that is then renamed.
  Writing into `<hash>.meta.tmp` made two concurrent writers publish each other's half-written
  bytes: a truncated record reads as "never recorded" and takes the source's identity with it. The
  same rule holds for objects. A record that lost its identity is repaired by the consistency job
  from the index (kind, URL, language, ownership) — never invented. The other direction too: a ROW
  that lost its owner (a snapshot write rebuilt the meta JSON without `origin`/`wiki_page`) is
  restored **from the record** in the same pass, and the source's own log says so. No source is
  derived again to repair it.
- **Content addressing and atomic writes** everywhere: temp file → `fsync` → `rename`.
- **Trash, not delete.** `DELETE /api/v1/sources/{hash}` moves the object to `.trash/`, drops every
  sidecar and removes any claim that cited only this source. The claims are found in the **vault**
  as well as in the index.
- **The index is a cache, and it never decides what is true.** `reindex` prunes orphaned rows and
  rebuilds clusters from their records. A deleted index or revision is rebuilt from the vault.
- **An index from another shape is reported, never rebuilt behind the user's back.**
- **The pipeline is COMPLETE, or nothing at the back hangs on it.** A claim whose every source is
  gone is trashed; a partial provenance is pruned and the file rewritten.
- **A write that cannot be recorded leaves nothing behind.** The file is written first, the index row
  second; if the row fails, the file is removed.
- **The four steps never overlap where they must not**, and **a reset never deletes a cluster**: the
  records are a cache, and the next pass prunes dead members.
- **Counts never lie.** A source's `atom_count` counts resolvable claims. A light that disagrees with
  its own numbers is amber.
- **UTC everywhere.** Stored as Unix milliseconds; frontmatter renders RFC 3339.

## 8. Network and URLs

- **URL sources are local snapshots.** A changed page is written **through the source that is
  already there** (one source per URL); its old derivation is thrown away and derived again from the
  new bytes (capture survives).
- **A save never fetches.** Writing a page (or adding a source) ends at the vault: links go to a
  queue.
- **Fetch guards.** Only http/https, a User-Agent, timeouts, max bytes, an SSRF guard
  (`fetch.allow_private`, off by default). A login form is a wall only when the page carries no
  substantial article text of its own: a header login form on a readable article is navigation.
- **No crawling.** The agent fetches the URLs you give it, one at a time (plus refresh), every page a
  sitemap you added declares, every article a feed announces, and every article a listing you
  confirmed declares — including that listing's own pagination, bounded by
  `capture.listing_max_pages` and followed once, on capture.
- **Pages and sitemaps are refreshed weekly, feeds and listings daily.**
  `capture.refresh_interval: '168h'` is the cadence one page or sitemap may be revisited;
  `capture.feed_refresh_interval: '24h'` is the cadence of a feed's item list and of a listing;
  either empty means manual only for that kind. The cadence is stored per source
  (`url_checked_at`), so restarting the app neither postpones nor doubles a refresh. The **pace** of
  the whole update path is `capture.refresh_min_gap` (default `1m`): one source is taken in per gap —
  a due check (the one that has waited longest), a page a sitemap, feed or listing declared, a wiki
  page's link, a feed's own copy, an inbox drop — and that source's fetch belongs to that turn. Its
  document steps (capture, outline, distill, including a long document's continuation runs) do NOT
  spend another turn: once a source is in the vault, its derivation is queued at worker speed. A
  sweep over N sources therefore takes N × gap (empty or `0s` restores the burst: every source at
  once). A pipeline pass that is waiting for a turn gets it: the paced refresh yields instead of
  spending every turn on itself while already-captured sources wait for their outline or distill.
  The fetch queue is memory, not a record: on start the app re-derives every pending capture from the
  source record, whatever detail the previous process wrote. An orphaned promise would otherwise hold
  the global capture barrier and stop outline and distill for the whole vault. A manual action — `POST /api/v1/refresh-urls`, the **Refresh** button
  (`POST /api/v1/sources/{hash}/refresh`), a single add, a pasted batch, a run, a reset — is not paced
  and acts at once; the Refresh button still checks ONE source now, under the exclusive side of the
  gate: it replaces the snapshot and resets the derivation, so
  it waits for the document steps like any other rewrite of the vault. A source with a **human-supplied snapshot** is not fetched by the cadence; the source page can
  **Try the URL again** (`POST /api/v1/sources/{hash}/refetch`), which replaces it only when the page
  is readable. A **blocked** page (a login, a paywall, a consent gate) is attempted again on the same
  cadence, because it may become readable.
- **A refresh keeps parents honest.** A sitemap is reconciled 1:1 (new pages claimed, pages it no
  longer lists removed with their claims); an RSS/Atom feed and a listing only ever extend (new
  articles claimed, articles that left kept). A listing is refreshed through its **first page** only:
  new articles appear there first, and walking the archive again every day would fetch everything to
  learn nothing. Page 1 is merged into the articles the listing already declares, so its snapshot
  keeps the archive the initial walk collected. A page the human added by hand is never removed by either — it was released
  from its owner. A page whose snapshot came from the feed's copy keeps that copy while the page
  yields no readable text or carries less of it; a readable page that is at least as rich replaces it.
- **A confirmed delete finishes.** The delete detaches from the request context, so a browser that
  navigates away cannot leave a half-deleted feed or sitemap behind. The atom lookup is the INDEX's
  answer (`ListAtomsBySource`), never a walk of `atoms/`: that walk is O(vault) — 8–30 seconds per
  deleted source on a 172k-claim vault — and it ran once per child of a sitemap. Finding atom files
  the index never saw is `reindex`'s job: it trashes a claim whose every source is gone. The request
  still WAITS for the gate — a delete rewrites sources and claims and must not race a running
  document step or the cluster pass — but the UI returns to the list immediately and drops the row
  optimistically; a failure reloads the list and brings it back.
- **A wall is reported, never read.** A login form or a paywall teaser is not the page: the capture
  light turns red with the reason, and outline/distill are skipped. The human's way in is
  `thought-keeper attach --url URL --file page.html|page.pdf` (or **Attach snapshot…** in the source
  page): the app does not authenticate and never reads your cookies. An attached snapshot is
  replaced in the same rail (**Replace snapshot…**) or retried with **Try the URL again**
  (`thought-keeper refetch`): a readable page replaces it and clears the marker, a wall keeps it.
- **A refresh never loses a source's icon.** A new snapshot carries the previous icon when the site
  cannot be fetched.

## 9. Index, search and SQLite

- **A small pool (4), not one connection.** WAL lets readers and the writer work at the same time;
  a single connection let one slow aggregate stall every write. An in-memory index keeps ONE
  connection.
- **`PRAGMA` on open**, per connection, in the DSN: `journal_mode=WAL`, `busy_timeout=5000`,
  `foreign_keys=ON`, `synchronous=NORMAL`.
- **FTS5 capability check.** If absent, `status` shows `search: degraded`, and search falls back to
  `LIKE`.
- **`reindex` never scores anything**: it is a file walk, not a model call.

## 10. The drop zone

Files land in `inbox/` and are hashed into the store by the watcher (or `POST /add`), then removed
from the inbox.

- **The drop zone survives an exhausted inotify budget.** `ENOSPC` from `inotify_add_watch` is the
  kernel's per-user WATCH budget (`fs.inotify.max_user_watches`, shared with editors and browsers),
  never the disk. When a watch is refused the inbox is **polled** (5 s, settled files only, one
  intake per file) and the watch is retried every 30 s, so the drop zone keeps working and returns to
  inotify by itself. `status` and the Status page say `inbox: polling — <reason>`.

## 11. Maintenance and recovery

Status → Vault offers the repairs as a **button that says what it will do** before it is pressed:

| Action | What it does |
| --- | --- |
| `POST /reconcile` | check step records against disk, invalidate what is missing, restore a row's lost owner from its record |
| `POST /reindex` | rebuild the index from the vault |
| `POST /rebuild-trees` | rebuild every outline from captured sources |
| `POST /refresh-urls` | check every known URL now (attached snapshots are left alone; `POST /sources/{hash}/refetch` is the explicit per-source retry) |
| `POST /atoms/collapse` | keep one copy of each duplicate — offered only while the duplicate report has a group |

**The vocabulary passes are not a button.** The curate, coarsen and retopic verbs have no control on
Status: the reconcile tick asks for each of them, and the job queue shows the pass working. Their
endpoints (`POST /vocabulary/curate`, `/coarsen`, `/retopic`) and `thought-keeper coarsen` remain as
"run one now" for tooling.

**The rest is automatic.** A finished cluster pass settles itself: dead members are pruned and the
programmatic findings are refreshed, so that pass has no button of its own. A write that fails there
fails the pass — a half-pruned layer is returned as an error, never logged and swallowed, because it
is exactly the disagreement the next start repairs in place from the record (ADR 0013). The findings
are read in **Attention**, and `thought-keeper lint` (`POST /lint`) re-runs the programmatic check
when a human wants a fresh report.

A claim body that quotes bracket syntax is written as inline code by the distill, and the URL address
of a source is the URL's hash by construction — there is nothing left to migrate.

**Backup.** The real backup is the vault: `sources/` + `atoms/` + `wiki/` + `clusters/` +
`interests/` + `automations/` + `vault.yaml` (or git history). The index is rebuildable, so it does
not need a backup. For a live copy, use SQLite's
`VACUUM INTO` rather than copying `index.db` while the app runs.
