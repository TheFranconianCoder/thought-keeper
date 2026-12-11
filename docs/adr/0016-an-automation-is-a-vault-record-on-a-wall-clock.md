# ADR 0016: An automation is a vault record on a wall clock

## Status

Accepted (2026-12-11)

## Context

An Ask run starts when a person types a question. A standing question must survive restarts, a vault
restore and a second machine, and "every evening at 18:00" must stay 18:00 through a DST change. The
app is a desktop application that is often closed at the scheduled minute, so an occurrence can be
missed. The vault already stores reader decisions as files (`interests/`, `vocabulary/`), while the
machine's configuration does not travel with it.

## Rules & Solutions

- **The file is the truth ->** a rule lives in `automations/<slug>.md` as YAML frontmatter; there is
  no index table, and `reindex` never touches it.
- **The slug is the identity ->** it is derived from the name once and never moves, so a rename does
  not orphan the answers whose provenance names it. A second rule on the same slug is refused.
- **Two owners, one file ->** the editor owns the definition (name, question, source scope, schedule,
  zone, enabled); the scheduler owns the run state (`last_due_at`, `last_run_at`, `last_run_id`,
  `last_status`, `last_error`, `last_ok_at`). A definition save is a read-modify-write under the
  slug's lock and preserves the run block, so neither can lose the other's write.
- **The schedule is a wall clock ->** the rule stores `HH:MM` and an IANA `zone`, and every
  occurrence is constructed in that zone with `time.Date`. A fixed UTC offset is forbidden, because
  it drifts by an hour twice a year.
- **A nonexistent or ambiguous wall time follows Go's normalization ->** no custom DST arithmetic:
  `time.Date` shifts a skipped time forward and picks one offset of a repeated time.
- **A monthly day past the month's length runs on the last day ->** day 31 in February means the
  28th or 29th, not March.
- **The zone database is embedded ->** the binary imports `time/tzdata`. A Windows build or a bare
  container must resolve the zone a rule names; relying on the host's zoneinfo makes the vault's
  schedule machine-dependent.
- **A missed occurrence is served once ->** the owed check compares the latest occurrence at or
  before now with `max(created, last_run_at)`. Seven days of downtime produce one run, never seven.
- **An attempt settles the occurrence ->** `last_run_at` moves when the run is enqueued, whatever
  the outcome, so a failure is reported once and retried at the next occurrence instead of every
  look. `last_status` and `last_error` carry the outcome.
- **A crash does not leave a rule "running" ->** startup rewrites a leftover `running` status to
  `aborted` at the same moment it abandons leftover run rows.
- **An automation is not a pipeline step ->** it queues an ordinary query run: no gate, no deferral
  by `openai.blocked_windows`, and parallel with other questions. If the query queue is full the
  occurrence stays owed and the next look tries again.
- **It creates no second kind of record ->** the answer is an `asks/<run-id>.md` with an
  `automation` provenance block. There is no inbox, no automation lens, no delivery state and no
  unread table. Deleting the rule keeps every answer it produced, and "ask again" produces a
  person-asked question without provenance.
