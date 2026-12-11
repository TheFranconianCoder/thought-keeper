# ADR 0017: A scheduled answer covers the gap, not a rolling phrase

## Status

Accepted (2026-12-11)

## Context

`list_sources` resolves a duration such as `24h` against the moment of the tool call. A digest
written as "summarize the last 24 hours" is therefore wrong after downtime (the missed days are
invisible), drifts with a late run and a DST change, and cannot say which batch it actually covered.
The same tool already accepts an RFC3339 `since`, so an absolute window needs no new retrieval.

## Rules & Solutions

- **The window is absolute and belongs to the run ->** at enqueue, `from` is the end of the last
  successful run and `to` is this run's start. The prompt names both instants and binds
  `list_sources` to `since=<from>`.
- **The first run covers one period ->** `24h` for a daily rule, `7d` for a weekly rule and one
  calendar month (day clamped) for a monthly rule. A fresh rule produces a useful first digest, and
  a rule paused for months cannot produce a months-long digest on its first run.
- **The period is calendar-based in the rule's zone ->** "one month" means the previous month, not
  30 days.
- **Success moves the baseline, not the attempt ->** a failed run leaves `from` at the last success,
  so the next run covers the failed gap. Recorded windows therefore meet at the end of the previous
  run, never at its start; a source that arrives while a run is reading may appear in two answers,
  which is better than a gap.
- **The window is recorded on the answer ->** the saved ask carries `automation.from` and
  `automation.to`, and the detail renders it, so a reader can always tell which batch an answer
  describes.
- **The question stays prose ->** the window is never parsed out of the question text, and the agent
  neither widens nor narrows it silently.
