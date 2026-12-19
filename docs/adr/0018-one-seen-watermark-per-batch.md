# ADR 0018: One seen watermark per batch

## Status

Accepted (2026-12-11). Superseded in part by
[0019](0019-only-ask-keeps-an-unseen-batch.md): only the Ask batch keeps an unseen watermark.
Superseded by [0021](0021-unread-is-a-flag-on-the-answer.md): unread is a flag on the answer.

## Context

[ADR 0001](0001-the-two-seen-watermarks-point-one-way.md) gave Start and Sources one watermark each
over the **same** batch of source activity, and the two disagreed until
[ADR 0007](0007-one-seen-watermark-the-front-door-summarizes.md) collapsed them into one instant.
Finished answers are a different batch with a different list, so one instant cannot describe them
without repeating the contradiction 0007 removed.

## Rules & Solutions

- **One instant per batch ->** `.thought-keeper/reader/seen.md` carries `sources_seen_at` and
  `asks_seen_at`. Neither batch borrows the other's instant, and no client keeps one.
- **The list settles, the front door summarizes ->** only the Sources list moves
  `sources_seen_at`; only the Ask list moves `asks_seen_at`; `scope=start` writes nothing.
- **A view that shows only the reading pane settles nothing ->** opening one answer on a narrow
  layout, where the list is not rendered, drops that row's mark in memory, exactly as opening a
  source page does.
- **Every finished answer counts ->** an ask whose stored creation is later than `asks_seen_at` is
  unseen, whether a person or an automation asked it. The mark is the answer's creation, never the
  run's start.
- **The acknowledgment lands on a stored creation ->** the record stores RFC3339 seconds, so the
  target is the newest stored creation and the comparison uses the same precision. "Now" is used
  only for the first acknowledgment.
- **A missing record marks nothing ->** the first acknowledgment initializes the instant to now,
  exactly like the source batch, so a restored vault does not flag its whole history.
- **The watermark only moves forward ->** an acknowledgment with nothing newer writes nothing and
  publishes nothing.
- **Events name their batch ->** a `reader` frame carries `scope` (`sources` or `asks`); a client
  applies each instant only forward and only to its own batch.
- **This is not ADR 0001 ->** 0001 split one batch by lens; this ADR adds a second batch and keeps
  every batch single.
