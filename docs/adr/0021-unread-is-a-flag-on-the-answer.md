# 0021: Unread is a flag on the answer

## Status

Accepted (2026-12-19). Supersedes [0018](0018-one-seen-watermark-per-batch.md) and
[0019](0019-only-ask-keeps-an-unseen-batch.md), and the Ask-batch watermark portion of
[0007](0007-one-seen-watermark-the-front-door-summarizes.md).

## Context

The seen watermark was built when two batches (sources and finished answers) shared one reader
state. After 0019 only Ask results remain, yet the single instant still required active phases,
idle timers, presence handling, a primary-window election, an in-memory opened-row list and
baseline race handling to decide whether one answer was still unread. The requirement is simpler:
a finished answer stays unread until that answer is opened.

## Rules & Solutions

- **Unread belongs to the answer ->** each Ask record carries `unread: true` from creation until
  it is opened. A record without the key is read, so an existing archive is never flagged.
- **Opening an answer marks only that answer ->** opening the detail view sends
  `POST /api/v1/asks/{id}/read` only when the freshly loaded detail is still unread. The store
  clears the flag without moving `updated`, and an already read or deleted answer is untouched.
- **The flag is shared ->** the response clears the row in the calling window; one targeted `ask`
  SSE frame (`{id, unread: false}`) clears it in every other window. Opening the Ask list or
  viewing Start changes nothing.
- **No watermark and no client phases ->** `.thought-keeper/reader/seen.md`, the reader endpoints,
  the `reader` event, the unseen-batch endpoint and the client presence machinery are gone. The
  single-window guard remains for the duplicate-window warning only.
- **The clock does not decide read state ->** no creation timestamp is compared with an
  acknowledgment instant, and no first-visit special case is needed.

## Consequences

- The unread dot on Start and in the Ask list reads the same field, so the two views cannot
  disagree.
- Opening an answer writes one metadata field in its record and announces only that row; it does
  not invalidate any source list.
- An older answer saved before this rule has no flag and appears read.
