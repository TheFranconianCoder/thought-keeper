# ADR 0012: The title is a correction, not an event

## Status

Accepted (2026-12-03). Amends
[ADR 0003](0003-the-snapshot-moves-only-on-an-event.md) ("a change is an event when the title moved")
and [ADR 0002](0002-paced-refresh-and-change-records.md) ("a title-only change replaces an older diff
with `Body: unchanged`"). The word-shift measurement, the accumulation of a below-threshold drift and
the provenance handovers stand unchanged.

## Context

Sites retitle constantly: a separator, a site suffix, a live badge, an editorial rewrite of the
headline. On this vault those were the most common "changes" a weekly pass reported, and each one was
a **full event**: the snapshot was replaced, `changed_at` moved (so the row was marked **updated** and
rose to the top of the activity order), `<hash>.changes.md` was written with `Body: unchanged.` — a
whole-body diff for a text that had not moved — and the app asked for a cluster pass because
`RefreshResult.Material` was non-zero. None of it re-derived a claim, and none of it was information
the reader wanted.

The costly half was worse than noise. A node's text is an ABSOLUTE byte range into the snapshot,
frontmatter included (`build_tree.go` locates the parts in the whole object; `node_texts.go` slices
it). Replacing the snapshot with a longer or shorter title moved the body by the difference while the
outline was deliberately left alone ("a title-only change touches no claim"), so every node's
reference pointed at the wrong slice from that moment on. `distill` only noticed a range that ran past
the end of the file; a range that stayed inside it resolved to shifted text and was derived as if it
were the part. That is a silent corruption, not a cosmetic one.

Three facts shaped the answer. The title the reader sees comes from the source's record and its index
mirror, not from the snapshot's frontmatter (nothing parses `title:` back out of a snapshot). The
snapshot's body is the baseline of the whole derivation, so it must not move for a rename. And the
title is a fact the site declares, so a refresh that learns it must apply it or the reader keeps
reading the old headline.

## Rules & Solutions

- **The body decides an event ->** `materialChange` measures the word shift of the readable body
  only. The title is never an event, in any path: a scheduled check, a sub-threshold drift, or the
  human's per-source **Refresh**. A page whose title moved and whose text did not is a
  **correction**: `RefreshResult.Retitled` counts it, the source log names it, `url_checked_at`
  moves — and nothing else. No `changed_at`, no **updated** mark, no `<hash>.changes.md`, no cluster
  pass, no outline rebuild, no model call.
- **The record is the title's home ->** a correction is applied with `SetTitle` (the `<hash>.meta`
  record plus its index mirror), so a reindex restores the new title instead of the one a previous
  outline build named. An empty title never corrects: `conv.Title == ""` falls back to the URL for
  the snapshot's frontmatter, and a fallback is not a rename.
- **The snapshot is retitled, the body is not ->** the correction rewrites only the `title:` line
  inside the snapshot's frontmatter. The readable body stays byte-identical, so the accumulated drift,
  the node texts and the claims are untouched, and `fetched_at` still names the capture those bytes
  came from. A snapshot without frontmatter is not rewritten; the record still carries the title.
- **Every reference moves with it ->** because node text is an absolute range into the object, a
  frontmatter delta must shift `TextStart`/`TextEnd` of every text-bearing node by the SAME delta. A
  retitle therefore writes the object and the outline sidecar TOGETHER, under the EXCLUSIVE gate: the
  refresh reports the correction and the app schedules it after the pass. A shared-gate write would
  let a concurrent distill read the new object with the old references.
- **A stale reference is detected, never derived ->** `nodeTexts` compares the hash of the slice it
  resolved with the node's `TextHash`. A mismatch leaves the node without text, which `distill`
  already answers with `ErrOutlineStale` and the app with an outline rebuild. Garbled text must never
  reach a model.
- **`content_hash` still fingerprints the bytes ->** it keeps covering title and body and is written
  only when the bytes are written. It is no longer the trigger: a check whose content hash differs
  reads the stored body to tell a retitle (the body is identical) from a real drift. A retitle leaves
  the field as it was even though the correction rewrites the snapshot's `title:` line: the hash
  deliberately keeps describing the bytes as they were captured, and the next check compares the
  declared title against the record, not the hash.
- **Corrections are batched ->** one exclusive job applies every correction of a pass; the app
  publishes each corrected row and pumps nothing, requests no interest match and requests no cluster
  pass. A retitle is not an arrival and not a change.
- **A retitle is not a reading ->** a bookmark is never retitled by a check (its refresh reads only
  the status), and a sitemap, feed or listing never was: their snapshot is a list and they never
  produced a change time in the first place.

## Consequences

- A retitle costs one local read, one object write and one sidecar write. No model, no diff, no
  cluster pass, no list churn. A vault that is retitled daily stays quiet.
- The latent corruption is closed by construction: the body offset of a snapshot only moves when the
  body does, and every reference moves with it.
- A title change is not a **change** the reader can revisit: there is no Changes entry and no history
  of titles, only the source log's line. That is the point — a rename is not knowledge.
- A retitle that coincides with a below-threshold drift applies the title and keeps the drift: the two
  are independent facts, and neither is an event.
- A `changed_at` written before this decision stays. It is a record, not a recomputation, so those
  rows keep their **updated** mark until the watermark passes them.
- `retitled` joins the refresh result; the PWA ignores the count and simply shows the new title,
  which the existing `source` event already publishes.
- The per-vault answer to "how much drift is worth a derivation" is untouched. This decision removes
  a class of false events; it does not lower the threshold for real ones.
