# ADR 0015: A source window bounds one timestamp

## Status

Accepted (2026-12-07)

## Context

Ask could bound a source digest only by arrival (`imported_at`). The vault already records when a
URL page's stored body last materially changed (`url_changed_at`, `changed_at` in `<hash>.meta`, and
the `<hash>.changes.md` record), and the Sources list uses that fact for its "updated" mark and its
activity order. A question such as "what came in or changed last week" therefore had no honest
answer: the Ask tool ignored changes, and the assistant read the same sentence as an arrival window.
Three surfaces would otherwise define "updated" differently, and their counts would disagree.

## Rules & Solutions

- **One timestamp per window ->** A source window bounds exactly one timestamp: arrival
  (`imported_at`, the default and the zero value), the last material body change
  (`url_changed_at`), or either. The mode is `added`, `updated` or `any`.
- **New wins ->** A source that arrived inside the window is new even when its page also changed.
  The `updated` set excludes arrivals inside the window, so `new` and `updated` are disjoint and
  their counts add.
- **Only a material replacement is a change ->** `url_changed_at` is written only when the stored
  readable body was replaced above `capture.change_min_words` / `change_min_percent` /
  `change_min_word_length`. A fetch that answered the same page, a title correction, a wiki page
  edit and a feed copy completed by its page (ADR 0008) are never changes. Only the last change is
  stored, so an earlier change inside the window is invisible once a later one is recorded.
- **Only URL pages change ->** A Markdown, PDF, TXT or EPUB source is immutable after intake and can
  never be updated. Bookmarks and sitemap/feed/listing containers are navigation: the recent list
  counts them in the window but never lists them.
- **Ask rolls, the assistant keeps the calendar ->** Ask has no reader timezone and reads `since` as
  a rolling window (`7d` is the last seven days). The assistant resolves calendar terms such as
  `last-week` (Monday to Sunday) in the reader's timezone and hands the list absolute instants.
- **The window is never publication ->** `published_at` is the date a source declares for itself; it
  is shown beside the arrival, never ordered or filtered on.
- **The change record is bounded ->** `read_source_change` reads `<hash>.changes.md` at most 4 000
  bytes on a rune boundary. A missing record answers `record: false` with the known change time; the
  tool never reconstructs a difference from the new text alone.
