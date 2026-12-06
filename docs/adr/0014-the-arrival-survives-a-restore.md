# ADR 0014: The arrival survives a restore

## Status

Accepted (2026-12-06)

## Context

Backups deliberately exclude `index.db` because it is a cache. A source's arrival (`imported_at`),
however, lived only in that cache: `Maintenance.sources()` assigned `Clock.Now()` to every source a
reindex rebuilt. After restoring a vault without the index, all 4,078 sources were newer than the
seen watermark and appeared as **new**, and their step lights looked stale until the claim phase
finished. The source files and their `.meta` records were intact, so the vault was not damaged; only
the derived index had lost a fact it did not own.

## Rules & Solutions

- **The arrival is a record ->** `<hash>.meta` carries `imported_at`, written once at intake and never
  moved by a deduped intake, a refresh or a reindex. `SetImported` only fills an empty value.
- **A reindex reconstructs, it does not restamp ->** It reads the arrival from the record, then from
  the first line of `<hash>.log` (a record that is backed up), then from the earliest recorded step
  or declared date. A derived value is written back into the record, so the fallback runs once.
- **The index column stays a cache ->** `sources.imported_at` is restored from the record on every
  rebuild; no backup of `index.db` is needed for the reader's new/updated marks to stay correct.
