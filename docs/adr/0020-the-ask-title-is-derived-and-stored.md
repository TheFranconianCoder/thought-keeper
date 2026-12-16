# ADR 0020: The Ask title is derived from the answer and stored

## Status

Accepted (2026-12-16)

## Context

A saved Ask showed the raw question as its title. The question is a prompt, not a statement of what
the answer established, so a list of saved answers read as a list of questions. A title also must
not be recomputed on every list read: that would call a model on read and let the same answer
appear under different titles over time.

## Rules & Solutions

- **The title is a stored field ->** `asks/<run-id>.md` carries an optional `title` in its
  frontmatter, and the API exposes it on summaries and details. The question remains the fallback
  while no title exists.
- **Derivation uses the answer, with the question as context ->** a separate short model call
  states what the answer establishes. It is plain text in the answer's language, never the raw
  question, and its tokens count toward the query run. Ask is an interactive read, so this call is
  not held by derivation windows.
- **The title is metadata, not an edit ->** writing it preserves `updated`. A failed call never
  fails the Ask: the answer is saved without a title and the question is shown.
- **Older asks backfill once on open ->** `POST /api/v1/asks/{id}/title` generates and stores a
  missing title from the stored answer. It is idempotent, keeps an existing title, and never
  recreates a deleted Ask.
- **The detail separates title and question ->** the title is the heading; the question sits below
  it as a smaller, muted subtitle. Every Ask surface uses the title when present, with the question
  as tooltip or fallback.
