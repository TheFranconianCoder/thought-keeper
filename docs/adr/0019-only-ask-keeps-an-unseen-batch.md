# ADR 0019: Only Ask keeps an unseen batch

## Status

Accepted (2026-12-16). Superseded by [0021](0021-unread-is-a-flag-on-the-answer.md): unread is a
flag on the answer.

## Context

[ADR 0018](0018-one-seen-watermark-per-batch.md) kept two unseen batches: sources (arrivals and
material content changes) and finished answers. In use, the source **new** and **updated** marks
and the Start card that counted them were redundant with the Sources list itself, whose order
already reflects activity and whose **Updated** filter still selects changed pages. The answer
batch remains valuable because a finished answer can land while the reader is elsewhere.

## Rules & Solutions

- **Only Ask has an unseen batch ->** `.thought-keeper/reader/seen.md` carries only
  `asks_seen_at`. The endpoint, use case, store and client track one watermark, not two.
- **Sources have no unseen marks ->** the Sources list shows no **new** or **updated** tag, no
  accent line and no source watermark. A source's recorded content change, its change record and
  the **Updated** filter remain.
- **The Ask contract stays single ->** `POST /api/v1/reader/active` acknowledges the answer batch
  without a scope, and the `reader` event carries `{seen_at, first?}`.
- **Legacy records are tolerated, not preserved ->** `sources_seen_at`, `seen_at` and
  `start_seen_at` are ignored on read and dropped by the next write. A source-only record has no
  Ask baseline.
- **The front door marks and settles nothing ->** Start's recent-ask rows carry the same unread
  dot from the shared baseline; only opening the Ask list moves the watermark. There is no separate
  unseen-answer card.
