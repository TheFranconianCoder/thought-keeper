-- name: UpsertSource :exec
-- The INSERT carries the source's own date; the DO UPDATE deliberately does NOT. A date is set by the
-- reader of the page or the feed (SetSourcePublished), and a later plain upsert with a zero date must
-- not wipe it.
INSERT INTO sources (
    id, hash, kind, ext, path, url, title, bytes, pages, tree_state, imported_at, meta, bookmark, original_name,
    published_at, published_from
) VALUES (
    ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
)
ON CONFLICT(hash) DO UPDATE SET
    kind = excluded.kind,
    ext = excluded.ext,
    path = excluded.path,
    bytes = excluded.bytes;

-- name: SetSourcePublished :exec
-- The date a source declares for itself, mirrored from its <hash>.meta record. Nothing is inferred
-- here: the caller already decided which layer found it.
UPDATE sources SET published_at = ?, published_from = ? WHERE hash = ?;

-- name: GetSourceByHash :one
SELECT * FROM sources WHERE hash = ?;

-- name: SetSourceSteps :exec
-- The mirror of the source's .meta file: which of the four steps are done, running or failed.
UPDATE sources SET steps = ? WHERE hash = ?;

-- name: SourceDerivedCounts :one
-- The derived numbers of ONE source, in the same shape the list computes for every source: the
-- detail view is opened FROM a row, so it has to show the same state that row showed instead of
-- zeros (a status label built on zeros reads "pending distill" for a derived source).
-- The five aggregates of one Sources page: claims, parts, finished parts, claims left for the
-- association layer, and raw provenance rows. Each is the same aggregate the list used to compute
-- over the whole table, restricted to the page's ids.
SELECT
    (SELECT count(DISTINCT a.id)
       FROM atom_sources s JOIN atoms a ON a.id = s.atom_id
      WHERE s.source_id = src.id) AS atom_count,
    (SELECT count(*)
       FROM atom_sources s
      WHERE s.source_id = src.id) AS provenance_rows,
    (SELECT count(*)
       FROM source_nodes n
      WHERE n.source_id = src.id AND n.text_hash != '') AS parts_total,
    (SELECT count(*)
       FROM distill_parts p
      WHERE p.source_id = src.id AND p.state = 'done') AS parts_done,
    (SELECT count(*)
       FROM distill_parts p
      WHERE p.source_id = src.id AND p.state = 'done'
        AND p.reason <> 'source_relative') AS parts_derived,
    (SELECT count(DISTINCT a.id)
       FROM atom_sources s
       JOIN atoms a ON a.id = s.atom_id
      WHERE s.source_id = src.id
        AND NOT EXISTS (SELECT 1 FROM cluster_atoms ca WHERE ca.atom_id = a.id)) AS atoms_left
FROM sources src
WHERE src.hash = ?;

-- name: CountSources :one
SELECT count(*) FROM sources;

-- name: CountSourcesByKind :one
SELECT count(*) FROM sources WHERE kind = ?;

-- name: ListSources :many
SELECT * FROM sources ORDER BY imported_at DESC LIMIT ? OFFSET ?;

-- name: ListSourcesByKind :many
SELECT * FROM sources WHERE kind = ? ORDER BY imported_at DESC LIMIT ? OFFSET ?;

-- name: ListRecentContentSources :many
-- The query agent's recency window: the newest CONTENT sources (bookmarks and sitemap/feed/listing
-- CONTAINERS excluded) that entered the vault at or after `since`, newest first, paged so the
-- agent can cover a whole day without one tool answer hitting the transcript cap. `meta` holds
-- the container flags as the strings "true" (withMetaFields writes strings); the CAST also accepts
-- a JSON boolean on an older row, and CASE keeps json_extract away from damaged JSON.
-- `win` gives the ordering a real column to read: sqlc rewrites the activity macro in a CTE
-- SELECT list but leaves it literal inside ORDER BY, so the CASE reads `win.activity` instead.
WITH win AS (SELECT sqlc.arg(activity) AS activity)
SELECT sources.* FROM sources, win
WHERE ((NOT (sqlc.arg(activity) = 'updated' OR sqlc.arg(activity) = 'any')
         AND (sqlc.arg(since) = 0 OR imported_at >= sqlc.arg(since))
         AND (sqlc.arg(until) = 0 OR imported_at < sqlc.arg(until)))
   OR (sqlc.arg(activity) = 'updated'
       AND url_changed_at IS NOT NULL
       AND (sqlc.arg(since) = 0
            OR (url_changed_at >= sqlc.arg(since) AND imported_at < sqlc.arg(since)))
       AND (sqlc.arg(until) = 0 OR url_changed_at < sqlc.arg(until)))
   OR (sqlc.arg(activity) = 'any'
       AND (((sqlc.arg(since) = 0 OR imported_at >= sqlc.arg(since))
             AND (sqlc.arg(until) = 0 OR imported_at < sqlc.arg(until)))
            OR (url_changed_at IS NOT NULL
                AND (sqlc.arg(since) = 0
                     OR (url_changed_at >= sqlc.arg(since) AND imported_at < sqlc.arg(since)))
                AND (sqlc.arg(until) = 0 OR url_changed_at < sqlc.arg(until))))))
  AND bookmark = 0
  AND (CASE WHEN json_valid(meta) THEN
              COALESCE(CAST(json_extract(meta, '$.sitemap') AS TEXT), '')
            ELSE '' END) NOT IN ('true', '1')
  AND (CASE WHEN json_valid(meta) THEN
              COALESCE(CAST(json_extract(meta, '$.rss') AS TEXT), '')
            ELSE '' END) NOT IN ('true', '1')
  AND (CASE WHEN json_valid(meta) THEN
              COALESCE(CAST(json_extract(meta, '$.listing') AS TEXT), '')
            ELSE '' END) NOT IN ('true', '1')
ORDER BY (CASE win.activity
            WHEN 'updated' THEN url_changed_at
            WHEN 'added' THEN imported_at
            ELSE COALESCE(url_changed_at, imported_at)
          END) DESC,
         imported_at DESC, hash DESC
LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: CountRecentContentSources :one
-- The window's total and its two disjoint halves. `added` counts arrivals, `updated` counts body
-- changes of sources that did not also arrive inside the window, so the halves add up to the
-- window and a source that arrived and changed is new only.
SELECT
    CAST(COALESCE(SUM(CASE WHEN (sqlc.arg(since) = 0 OR imported_at >= sqlc.arg(since))
                         AND (sqlc.arg(until) = 0 OR imported_at < sqlc.arg(until))
                    THEN 1 ELSE 0 END), 0) AS INTEGER) AS added,
    -- New wins: no source that arrived inside the window is counted as updated. An `any` query
    -- without a lower bound has no "already present" side, so its whole window is arrivals and the
    -- updated half is zero; that keeps its two halves disjoint and adding up to the total.
    CAST(COALESCE(SUM(CASE WHEN url_changed_at IS NOT NULL
                         AND (sqlc.arg(since) = 0 OR url_changed_at >= sqlc.arg(since))
                         AND (sqlc.arg(until) = 0 OR url_changed_at < sqlc.arg(until))
                         AND ((sqlc.arg(activity) = 'any'
                               AND sqlc.arg(since) != 0
                               AND imported_at < sqlc.arg(since))
                              OR (sqlc.arg(activity) != 'any'
                                  AND (sqlc.arg(since) = 0 OR imported_at < sqlc.arg(since))))
                    THEN 1 ELSE 0 END), 0) AS INTEGER) AS updated,
    CAST(count(*) AS INTEGER) AS total
FROM sources
WHERE ((NOT (sqlc.arg(activity) = 'updated' OR sqlc.arg(activity) = 'any')
         AND (sqlc.arg(since) = 0 OR imported_at >= sqlc.arg(since))
         AND (sqlc.arg(until) = 0 OR imported_at < sqlc.arg(until)))
   OR (sqlc.arg(activity) = 'updated'
       AND url_changed_at IS NOT NULL
       AND (sqlc.arg(since) = 0
            OR (url_changed_at >= sqlc.arg(since) AND imported_at < sqlc.arg(since)))
       AND (sqlc.arg(until) = 0 OR url_changed_at < sqlc.arg(until)))
   OR (sqlc.arg(activity) = 'any'
       AND (((sqlc.arg(since) = 0 OR imported_at >= sqlc.arg(since))
             AND (sqlc.arg(until) = 0 OR imported_at < sqlc.arg(until)))
            OR (url_changed_at IS NOT NULL
                AND (sqlc.arg(since) = 0
                     OR (url_changed_at >= sqlc.arg(since) AND imported_at < sqlc.arg(since)))
                AND (sqlc.arg(until) = 0 OR url_changed_at < sqlc.arg(until))))))
  AND bookmark = 0
  AND (CASE WHEN json_valid(meta) THEN
              COALESCE(CAST(json_extract(meta, '$.sitemap') AS TEXT), '')
            ELSE '' END) NOT IN ('true', '1')
  AND (CASE WHEN json_valid(meta) THEN
              COALESCE(CAST(json_extract(meta, '$.rss') AS TEXT), '')
            ELSE '' END) NOT IN ('true', '1')
  AND (CASE WHEN json_valid(meta) THEN
              COALESCE(CAST(json_extract(meta, '$.listing') AS TEXT), '')
            ELSE '' END) NOT IN ('true', '1');

-- name: CountRecentExcludedSources :one
-- What the recency window holds but does not list: collected links and the sitemap/feed/listing containers
-- that are navigation rather than content. A bookmark that is also a container counts as a bookmark.
-- It uses the SAME window predicate as the list, so the counts and the rows cannot disagree.
SELECT
    CAST(COALESCE(SUM(CASE WHEN bookmark != 0 THEN 1 ELSE 0 END), 0) AS INTEGER) AS bookmarks,
    CAST(COALESCE(SUM(CASE WHEN bookmark = 0
        AND (
            (CASE WHEN json_valid(meta) THEN COALESCE(CAST(json_extract(meta, '$.sitemap') AS TEXT), '') ELSE '' END) IN ('true', '1')
            OR
            (CASE WHEN json_valid(meta) THEN COALESCE(CAST(json_extract(meta, '$.rss') AS TEXT), '') ELSE '' END) IN ('true', '1')
            OR
            (CASE WHEN json_valid(meta) THEN COALESCE(CAST(json_extract(meta, '$.listing') AS TEXT), '') ELSE '' END) IN ('true', '1')
        )
        THEN 1 ELSE 0 END), 0) AS INTEGER) AS containers
FROM sources
WHERE ((NOT (sqlc.arg(activity) = 'updated' OR sqlc.arg(activity) = 'any')
         AND (sqlc.arg(since) = 0 OR imported_at >= sqlc.arg(since))
         AND (sqlc.arg(until) = 0 OR imported_at < sqlc.arg(until)))
   OR (sqlc.arg(activity) = 'updated'
       AND url_changed_at IS NOT NULL
       AND (sqlc.arg(since) = 0
            OR (url_changed_at >= sqlc.arg(since) AND imported_at < sqlc.arg(since)))
       AND (sqlc.arg(until) = 0 OR url_changed_at < sqlc.arg(until)))
   OR (sqlc.arg(activity) = 'any'
       AND (((sqlc.arg(since) = 0 OR imported_at >= sqlc.arg(since))
             AND (sqlc.arg(until) = 0 OR imported_at < sqlc.arg(until)))
            OR (url_changed_at IS NOT NULL
                AND (sqlc.arg(since) = 0
                     OR (url_changed_at >= sqlc.arg(since) AND imported_at < sqlc.arg(since)))
                AND (sqlc.arg(until) = 0 OR url_changed_at < sqlc.arg(until))))));

-- name: ListSourcesByParent :many
-- The sources one source OWNS: the pages a sitemap declared. The owner fields are part of the
-- source's meta JSON (they are identity, not columns), so the read extracts them. Ordered by title so a tab reads like a
-- table of contents, not like an import log.
SELECT * FROM sources
WHERE json_valid(meta) AND json_extract(meta, '$.parent_hash') = sqlc.arg(parent_hash)
ORDER BY title COLLATE NOCASE, hash;

-- name: ListSourcesByWikiPage :many
-- The sources one WIKI PAGE brought into the vault: its linked URLs. The page's source representation
-- owns nothing itself; the page id is the owner it was recorded under.
SELECT * FROM sources
WHERE json_valid(meta) AND json_extract(meta, '$.wiki_page') = sqlc.arg(wiki_page)
ORDER BY title COLLATE NOCASE, hash;

-- name: CountSourcesByParent :one
SELECT count(*) FROM sources WHERE json_valid(meta) AND json_extract(meta, '$.parent_hash') = ?;

-- name: CountSourcesByWikiPage :one
SELECT count(*) FROM sources WHERE json_valid(meta) AND json_extract(meta, '$.wiki_page') = ?;

-- name: SetSourceTags :exec
UPDATE sources SET tags = sqlc.arg(tags) WHERE hash = sqlc.arg(hash);

-- name: ListSourceTags :many
-- The source-tags vocabulary observes every source's labels (human and derived). Ordered for a stable
-- report.
SELECT hash, tags, auto_tags FROM sources ORDER BY hash;

-- name: SetSourceAutoTags :exec
UPDATE sources SET auto_tags = sqlc.arg(auto_tags), auto_tags_at = sqlc.arg(auto_tags_at)
WHERE hash = sqlc.arg(hash);

-- name: DeleteSourceByHash :exec
DELETE FROM sources WHERE hash = ?;

-- name: ListSourceHashes :many
SELECT hash FROM sources;

-- name: ListSourceKinds :many
-- What every indexed source IS: the reindex needs the kind because a source's record may predate the
-- identity being recorded there, and the file name cannot tell a URL snapshot from a Markdown source.
SELECT hash, kind FROM sources;

-- name: SetSourceKindURL :exec
-- Repair a source's kind: a URL snapshot is stored as a plain .md, and its kind can be lost when the
-- index is rebuilt from the vault alone. The snapshot's own frontmatter says where it came from.
UPDATE sources SET kind = 'url', url = ? WHERE hash = ?;

-- name: FillURLSource :exec
-- A QUEUED url source (a wiki link whose fetch is still owed) has a row and a record but no object.
-- The fetch fills that row in place: the title the document named itself, the bookmark decision and
-- the snapshot metadata all arrive with the first successful fetch, and the address stays what it
-- was, so every reference to the link keeps working. This is deliberately NOT UpsertSource: that one
-- keeps the row's first identity (right for a reindex, wrong for a row that was never more than a
-- claim on a URL).
UPDATE sources SET kind = 'url', ext = ?, path = ?, bytes = ?, title = ?, original_name = ?, bookmark = ?, meta = ? WHERE hash = ?;

-- name: SetSourceURLState :exec
UPDATE sources SET url_status = ?, url_checked_at = ? WHERE hash = ?;

-- name: SetSourceURLChanged :exec
-- The last time the stored snapshot's readable content actually changed. NULL means "never changed";
-- a later fetch that answers the same page leaves the value alone.
UPDATE sources SET url_changed_at = ? WHERE hash = ?;

-- name: SetSourceBookmark :exec
-- A bookmark that a rendered read finally made readable stops being one; a page that was readable and
-- is not any more becomes one. The column is the list's filter, so the fetch that read the page owns it.
UPDATE sources SET bookmark = ? WHERE hash = ?;

-- name: ListURLSources :many
SELECT * FROM sources WHERE kind = 'url' ORDER BY imported_at DESC;

-- name: ListRefreshCandidates :many
-- The scheduled refresh's candidate window: URL sources ordered by the last CHECK, oldest first
-- (never checked sorts first). Which of them is DUE is decided in Go (the cadence rule lives there,
-- once), so this query only brings the least recently checked rows to the front. An attached
-- snapshot is excluded here: the cadence never fetches one, and its check time never advances, so
-- left in it would sit at the top of the window forever.
SELECT * FROM sources
WHERE kind = 'url'
  AND url <> ''
  AND NOT (json_valid(meta) AND COALESCE(CAST(json_extract(meta, '$.attached') AS TEXT), '') IN ('true', '1'))
ORDER BY url_checked_at ASC, imported_at ASC
LIMIT sqlc.arg(limit);

-- name: LatestSourceByURL :one
SELECT * FROM sources WHERE url = ? ORDER BY imported_at DESC LIMIT 1;

-- name: ListSourceLinksByURLs :many
-- The source each known URL already has: one read for the links a page renders, never one per link.
-- The caller compares by URL KEY (fragment and trailing slash ignored), so the address a page
-- links to and the address a source was captured from may differ there. Newest first, so a URL the
-- vault holds twice resolves to its latest snapshot.
SELECT hash, url FROM sources
WHERE kind = 'url' AND url IN (sqlc.slice('urls'))
ORDER BY imported_at DESC;

-- name: SourceAtomCount :one
SELECT count(*)
FROM atom_sources s
JOIN sources src ON src.id = s.source_id
WHERE src.hash = ?;

-- name: ListSourcesWithoutAtoms :many
SELECT s.* FROM sources s
WHERE s.bookmark = 0
  AND s.tree_state = 'built'
  AND NOT EXISTS (SELECT 1 FROM atom_sources a WHERE a.source_id = s.id)
ORDER BY s.imported_at DESC;

-- name: ListSourcesWithUnclustered :many
-- Sources that still have claims no cluster owns yet. This is the association backlog: the pump and
-- the reconcile tick ask exactly this to decide whether step 4 has work.
SELECT s.* FROM sources s
WHERE s.bookmark = 0
  AND s.tree_state = 'built'
  AND EXISTS (SELECT 1 FROM atom_sources a WHERE a.source_id = s.id)
  AND EXISTS (
        SELECT 1 FROM atom_sources a
        JOIN atoms at ON at.id = a.atom_id
        WHERE a.source_id = s.id
          AND NOT EXISTS (SELECT 1 FROM cluster_atoms ca WHERE ca.atom_id = at.id)
  )
ORDER BY s.imported_at DESC;

-- name: ListSourcesWithOpenParts :many
-- Sources whose derivation is unfinished: they have text parts (nodes with text) that no recorded
-- done covers. This is what a long book looks like between runs; without it a restart would leave
-- the book half-derived, because "has no atoms" is only true before the FIRST run.
SELECT s.* FROM sources s
WHERE s.bookmark = 0
  AND s.tree_state = 'built'
  AND EXISTS (
        SELECT 1 FROM source_nodes n
        WHERE n.source_id = s.id
          AND n.text_hash != ''
          AND (
                -- no DONE record yet (no record at all, or an incomplete one)
                NOT EXISTS (
                  SELECT 1 FROM distill_parts t
                  WHERE t.source_id = s.id AND t.node_id = n.node_id AND t.state = 'done'
                )
                -- a part recorded done but with no claim citing it: its claims were lost, so the
                -- "done" record hangs on a derivation that is gone. A source_relative part is the
                -- exception: it correctly has no claim, so it is not open work.
                OR EXISTS (
                  SELECT 1 FROM distill_parts t
                  WHERE t.source_id = s.id AND t.node_id = n.node_id
                    AND t.state = 'done'
                    AND t.reason != 'source_relative'
                    AND NOT EXISTS (
                      SELECT 1 FROM atom_sources a
                      WHERE a.source_id = s.id AND a.node_id = n.node_id
                    )
                )
          )
  )
ORDER BY s.imported_at DESC;

-- name: CountSourceOpenParts :one
-- The per-source form of ListSourcesWithOpenParts. The pipeline asks it only when a step record is
-- ambiguous (distill ok, no claims, no recorded parts): one source's lost bookkeeping must not
-- decide the whole vault's place in the four steps.
SELECT count(*) FROM source_nodes n
WHERE n.source_id = (SELECT id FROM sources WHERE hash = sqlc.arg(hash))
  AND n.text_hash != ''
  AND (
        NOT EXISTS (
          SELECT 1 FROM distill_parts t
          WHERE t.source_id = n.source_id AND t.node_id = n.node_id AND t.state = 'done'
        )
        OR EXISTS (
          SELECT 1 FROM distill_parts t
          WHERE t.source_id = n.source_id AND t.node_id = n.node_id
            AND t.state = 'done'
            AND t.reason != 'source_relative'
            AND NOT EXISTS (
              SELECT 1 FROM atom_sources a
              WHERE a.source_id = n.source_id AND a.node_id = n.node_id
            )
        )
  );

-- name: ListSourcesWithNoTree :many
SELECT s.* FROM sources s
WHERE s.bookmark = 0
  AND s.tree_state = 'none'
ORDER BY s.imported_at DESC;

-- name: ResetSourceDerived :exec
-- A reset puts the derived source fields back where an intake leaves them: the title is the
-- file name again until the title step derives a new one, and the page count is unknown.
UPDATE sources SET title = ?, pages = NULL WHERE hash = ?;

-- name: SourceAtomCountsForSources :many
-- Claim counts for EXACTLY these sources. One list page must not pay for the GROUP BY over every
-- provenance row in the index.
SELECT s.source_id AS source_id, count(DISTINCT a.id) AS count
FROM atom_sources s
JOIN atoms a ON a.id = s.atom_id
WHERE s.source_id IN (sqlc.slice('ids'))
GROUP BY s.source_id;

-- name: SourceProvenanceCountsForSources :many
-- Raw provenance rows for EXACTLY these sources: when they exceed the resolvable claims, the index
-- is damaged and the UI can say so.
SELECT source_id, count(*) AS count FROM atom_sources
WHERE source_id IN (sqlc.slice('ids'))
GROUP BY source_id;

-- name: SourcePartTotalsForSources :many
SELECT source_id, count(*) AS count FROM source_nodes
WHERE text_hash != '' AND source_id IN (sqlc.slice('ids'))
GROUP BY source_id;

-- name: SourcePartsDoneForSources :many
SELECT source_id, count(*) AS count,
       count(CASE WHEN reason <> 'source_relative' THEN 1 END) AS derived
FROM distill_parts WHERE state = 'done' AND source_id IN (sqlc.slice('ids')) GROUP BY source_id;

-- name: SourceAtomsLeftForSources :many
SELECT s.source_id AS source_id, count(DISTINCT a.id) AS count
FROM atom_sources s
JOIN atoms a ON a.id = s.atom_id
WHERE NOT EXISTS (SELECT 1 FROM cluster_atoms ca WHERE ca.atom_id = a.id)
  AND s.source_id IN (sqlc.slice('ids'))
GROUP BY s.source_id;

-- name: ListSourcesFiltered :many
-- `win` gives the ordering a real column to read: sqlc rewrites the activity macro in a CTE
-- SELECT list but leaves it literal inside ORDER BY, so the CASE reads `win.activity` instead.
WITH win AS (SELECT sqlc.arg(activity) AS activity)
SELECT sources.* FROM sources, win
WHERE (sqlc.arg(kind) = '' OR kind = sqlc.arg(kind))
  AND (sqlc.arg(query) = ''
       OR instr(lower(title), lower(sqlc.arg(query))) > 0
       OR instr(lower(original_name), lower(sqlc.arg(query))) > 0
       OR instr(lower(COALESCE(url, '')), lower(sqlc.arg(query))) > 0
       OR instr(lower(tags), lower(sqlc.arg(query))) > 0
       OR instr(lower(auto_tags), lower(sqlc.arg(query))) > 0
       OR instr(hash, lower(sqlc.arg(query))) > 0)
  AND (sqlc.arg(tag) = ''
       OR instr(tags, '"' || sqlc.arg(tag) || '"') > 0
       OR instr(auto_tags, '"' || sqlc.arg(tag) || '"') > 0)
  AND (sqlc.arg(attached) = 0
       OR (CASE WHEN json_valid(meta)
                THEN COALESCE(CAST(json_extract(meta, '$.attached') AS TEXT), '')
                ELSE '' END) IN ('true', '1'))
  -- A page whose readable content actually changed. This is a fact of the source, not of the last
  -- fetch: a page that answered the same has no change time and is not in this list.
  AND (sqlc.arg(changed) = 0 OR url_changed_at IS NOT NULL)
  AND (sqlc.arg(bookmarks) = 0 OR bookmark = 1)
  AND (sqlc.arg(failed) = 0 OR instr(steps, '"state":"failed"') > 0)
  -- Stale: the distill step STOPPED with work left (a recorded pending). Not failed (that is the
  -- failed list) and not running (that is work in flight): the other half of Attention.
  AND (COALESCE(sqlc.arg(stale), 0) = 0
       OR (CASE WHEN json_valid(steps)
                THEN json_extract(steps, '$.distill.state')
                ELSE '' END) = 'pending')
  AND (sqlc.arg(favorite) = 0 OR favorite_at IS NOT NULL)
  AND (sqlc.arg(read_later) = 0
       OR (read_later_at IS NOT NULL AND read_later_done_at IS NULL))
  AND (sqlc.arg(interest) = ''
       OR instr(read_later_via, '"' || sqlc.arg(interest) || '"') > 0)
  -- Roots only: the sources no sitemap, feed or wiki page declared. An owned page is a child, not
  -- an arrival; "recently arrived" asks this question so a crawl cannot flood it.
  AND (sqlc.arg(roots) = 0
       OR NOT (json_valid(meta) AND json_extract(meta, '$.parent_hash') IS NOT NULL))
  -- The source window bounds ONE timestamp: arrival by default, the last material body change for
  -- 'updated', either for 'any'. A source that arrived inside the window is new, never updated, so
  -- the change half excludes an arrival at or after `since`. 0 means "no bound"; until is exclusive.
  -- It lives in SQL so a window over an older part of the vault is not lost to the scan limit.
  AND (
        (NOT (sqlc.arg(activity) = 'updated' OR sqlc.arg(activity) = 'any')
         AND (sqlc.arg(since) = 0 OR imported_at >= sqlc.arg(since))
         AND (sqlc.arg(until) = 0 OR imported_at < sqlc.arg(until)))
     OR (sqlc.arg(activity) = 'updated'
         AND url_changed_at IS NOT NULL
         AND (sqlc.arg(since) = 0
              OR (url_changed_at >= sqlc.arg(since) AND imported_at < sqlc.arg(since)))
         AND (sqlc.arg(until) = 0 OR url_changed_at < sqlc.arg(until)))
     OR (sqlc.arg(activity) = 'any'
         AND (((sqlc.arg(since) = 0 OR imported_at >= sqlc.arg(since))
               AND (sqlc.arg(until) = 0 OR imported_at < sqlc.arg(until)))
              OR (url_changed_at IS NOT NULL
                  AND (sqlc.arg(since) = 0
                       OR (url_changed_at >= sqlc.arg(since) AND imported_at < sqlc.arg(since)))
                  AND (sqlc.arg(until) = 0 OR url_changed_at < sqlc.arg(until)))))
  )
  -- The Start statistic has two windows against its own watermark: an arrival strictly after it,
  -- and a page whose content changed after it but that did not also just arrive.
  AND (sqlc.arg(arrived_since) = 0 OR imported_at > sqlc.arg(arrived_since))
  AND (sqlc.arg(changed_since) = 0
       OR (url_changed_at > sqlc.arg(changed_since) AND imported_at <= sqlc.arg(changed_since)))
-- ORDER BY THE WINDOW'S OWN INSTANT: arrival for 'added', the last change for 'updated', either
-- otherwise. With no activity the list keeps its established ACTIVITY order (the last real change,
-- otherwise the arrival), so nothing a reader sees today moves. The index expressions match these.
ORDER BY (CASE win.activity
            WHEN 'added' THEN imported_at
            WHEN 'updated' THEN url_changed_at
            ELSE COALESCE(url_changed_at, imported_at)
          END) DESC,
         imported_at DESC, hash DESC
LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: ListSourcesQueue :many
-- The read-later queue, worked front to back. It is the SAME list with the same filters, ordered by
-- when the source entered the queue instead of when the vault received it; a queue that grows at the
-- wrong end is a stack.
SELECT * FROM sources
WHERE (sqlc.arg(kind) = '' OR kind = sqlc.arg(kind))
  AND (sqlc.arg(query) = ''
       OR instr(lower(title), lower(sqlc.arg(query))) > 0
       OR instr(lower(original_name), lower(sqlc.arg(query))) > 0
       OR instr(lower(COALESCE(url, '')), lower(sqlc.arg(query))) > 0
       OR instr(lower(tags), lower(sqlc.arg(query))) > 0
       OR instr(lower(auto_tags), lower(sqlc.arg(query))) > 0
       OR instr(hash, lower(sqlc.arg(query))) > 0)
  AND (sqlc.arg(tag) = ''
       OR instr(tags, '"' || sqlc.arg(tag) || '"') > 0
       OR instr(auto_tags, '"' || sqlc.arg(tag) || '"') > 0)
  AND (sqlc.arg(attached) = 0
       OR (CASE WHEN json_valid(meta)
                THEN COALESCE(CAST(json_extract(meta, '$.attached') AS TEXT), '')
                ELSE '' END) IN ('true', '1'))
  -- A page whose readable content actually changed. This is a fact of the source, not of the last
  -- fetch: a page that answered the same has no change time and is not in this list.
  AND (sqlc.arg(changed) = 0 OR url_changed_at IS NOT NULL)
  AND (sqlc.arg(bookmarks) = 0 OR bookmark = 1)
  AND (sqlc.arg(failed) = 0 OR instr(steps, '"state":"failed"') > 0)
  -- Stale: the distill step STOPPED with work left (a recorded pending). Not failed (that is the
  -- failed list) and not running (that is work in flight): the other half of Attention.
  AND (COALESCE(sqlc.arg(stale), 0) = 0
       OR (CASE WHEN json_valid(steps)
                THEN json_extract(steps, '$.distill.state')
                ELSE '' END) = 'pending')
  AND (sqlc.arg(favorite) = 0 OR favorite_at IS NOT NULL)
  AND read_later_at IS NOT NULL AND read_later_done_at IS NULL
  AND (sqlc.arg(interest) = ''
       OR instr(read_later_via, '"' || sqlc.arg(interest) || '"') > 0)
  AND (sqlc.arg(roots) = 0
       OR NOT (json_valid(meta) AND json_extract(meta, '$.parent_hash') IS NOT NULL))
  -- The same source window as the list: one timestamp, chosen by `activity`.
  AND (
        (NOT (sqlc.arg(activity) = 'updated' OR sqlc.arg(activity) = 'any')
         AND (sqlc.arg(since) = 0 OR imported_at >= sqlc.arg(since))
         AND (sqlc.arg(until) = 0 OR imported_at < sqlc.arg(until)))
     OR (sqlc.arg(activity) = 'updated'
         AND url_changed_at IS NOT NULL
         AND (sqlc.arg(since) = 0
              OR (url_changed_at >= sqlc.arg(since) AND imported_at < sqlc.arg(since)))
         AND (sqlc.arg(until) = 0 OR url_changed_at < sqlc.arg(until)))
     OR (sqlc.arg(activity) = 'any'
         AND (((sqlc.arg(since) = 0 OR imported_at >= sqlc.arg(since))
               AND (sqlc.arg(until) = 0 OR imported_at < sqlc.arg(until)))
              OR (url_changed_at IS NOT NULL
                  AND (sqlc.arg(since) = 0
                       OR (url_changed_at >= sqlc.arg(since) AND imported_at < sqlc.arg(since)))
                  AND (sqlc.arg(until) = 0 OR url_changed_at < sqlc.arg(until)))))
  )
  -- The Start statistic has two windows against its own watermark: an arrival strictly after it,
  -- and a page whose content changed after it but that did not also just arrive.
  AND (sqlc.arg(arrived_since) = 0 OR imported_at > sqlc.arg(arrived_since))
  AND (sqlc.arg(changed_since) = 0
       OR (url_changed_at > sqlc.arg(changed_since) AND imported_at <= sqlc.arg(changed_since)))
ORDER BY read_later_at ASC, imported_at DESC
LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: CountSourcesFiltered :one
SELECT COUNT(*) FROM sources
WHERE (sqlc.arg(kind) = '' OR kind = sqlc.arg(kind))
  AND (sqlc.arg(query) = ''
       OR instr(lower(title), lower(sqlc.arg(query))) > 0
       OR instr(lower(original_name), lower(sqlc.arg(query))) > 0
       OR instr(lower(COALESCE(url, '')), lower(sqlc.arg(query))) > 0
       OR instr(lower(tags), lower(sqlc.arg(query))) > 0
       OR instr(lower(auto_tags), lower(sqlc.arg(query))) > 0
       OR instr(hash, lower(sqlc.arg(query))) > 0)
  AND (sqlc.arg(tag) = ''
       OR instr(tags, '"' || sqlc.arg(tag) || '"') > 0
       OR instr(auto_tags, '"' || sqlc.arg(tag) || '"') > 0)
  AND (sqlc.arg(attached) = 0
       OR (CASE WHEN json_valid(meta)
                THEN COALESCE(CAST(json_extract(meta, '$.attached') AS TEXT), '')
                ELSE '' END) IN ('true', '1'))
  -- A page whose readable content actually changed. This is a fact of the source, not of the last
  -- fetch: a page that answered the same has no change time and is not in this list.
  AND (sqlc.arg(changed) = 0 OR url_changed_at IS NOT NULL)
  AND (sqlc.arg(bookmarks) = 0 OR bookmark = 1)
  AND (sqlc.arg(failed) = 0 OR instr(steps, '"state":"failed"') > 0)
  -- Stale: the distill step STOPPED with work left (a recorded pending). Not failed (that is the
  -- failed list) and not running (that is work in flight): the other half of Attention.
  AND (COALESCE(sqlc.arg(stale), 0) = 0
       OR (CASE WHEN json_valid(steps)
                THEN json_extract(steps, '$.distill.state')
                ELSE '' END) = 'pending')
  AND (sqlc.arg(favorite) = 0 OR favorite_at IS NOT NULL)
  AND (sqlc.arg(read_later) = 0
       OR (read_later_at IS NOT NULL AND read_later_done_at IS NULL))
  AND (sqlc.arg(interest) = ''
       OR instr(read_later_via, '"' || sqlc.arg(interest) || '"') > 0)
  AND (sqlc.arg(roots) = 0
       OR NOT (json_valid(meta) AND json_extract(meta, '$.parent_hash') IS NOT NULL))
  -- The same source window as the list: one timestamp, chosen by `activity`.
  AND (
        (NOT (sqlc.arg(activity) = 'updated' OR sqlc.arg(activity) = 'any')
         AND (sqlc.arg(since) = 0 OR imported_at >= sqlc.arg(since))
         AND (sqlc.arg(until) = 0 OR imported_at < sqlc.arg(until)))
     OR (sqlc.arg(activity) = 'updated'
         AND url_changed_at IS NOT NULL
         AND (sqlc.arg(since) = 0
              OR (url_changed_at >= sqlc.arg(since) AND imported_at < sqlc.arg(since)))
         AND (sqlc.arg(until) = 0 OR url_changed_at < sqlc.arg(until)))
     OR (sqlc.arg(activity) = 'any'
         AND (((sqlc.arg(since) = 0 OR imported_at >= sqlc.arg(since))
               AND (sqlc.arg(until) = 0 OR imported_at < sqlc.arg(until)))
              OR (url_changed_at IS NOT NULL
                  AND (sqlc.arg(since) = 0
                       OR (url_changed_at >= sqlc.arg(since) AND imported_at < sqlc.arg(since)))
                  AND (sqlc.arg(until) = 0 OR url_changed_at < sqlc.arg(until)))))
  )
  -- The Start statistic has two windows against its own watermark: an arrival strictly after it,
  -- and a page whose content changed after it but that did not also just arrive.
  AND (sqlc.arg(arrived_since) = 0 OR imported_at > sqlc.arg(arrived_since))
  AND (sqlc.arg(changed_since) = 0
       OR (url_changed_at > sqlc.arg(changed_since) AND imported_at <= sqlc.arg(changed_since)));

-- name: SetSourceFavorite :exec
UPDATE sources SET favorite_at = sqlc.arg(favorite_at) WHERE hash = sqlc.arg(hash);

-- name: SetSourceReadLater :exec
UPDATE sources SET
    read_later_at = sqlc.arg(read_later_at),
    read_later_done_at = sqlc.arg(read_later_done_at),
    read_later_manual = sqlc.arg(read_later_manual),
    read_later_via = sqlc.arg(read_later_via)
WHERE hash = sqlc.arg(hash);

-- name: CountReadLater :one
-- The open queue: the number the Start line and the Sources filter chip show.
SELECT COUNT(*) FROM sources
WHERE read_later_at IS NOT NULL AND read_later_done_at IS NULL;

-- name: CountReadLaterFromInterests :one
-- How much of the open queue the interests put there, so the queue can say "4 von deinen Interessen".
SELECT COUNT(*) FROM sources
WHERE read_later_at IS NOT NULL AND read_later_done_at IS NULL
  AND read_later_via <> '[]';

-- name: ListReadLaterVia :many
-- The rules that put entries into the OPEN queue, one JSON array per row: the Start line names
-- them, so it reads the queue itself and never the whole vault.
SELECT read_later_via FROM sources
WHERE read_later_at IS NOT NULL AND read_later_done_at IS NULL;

-- name: CountReadLaterVia :one
-- One interest's share of the open queue (the manager's count).
SELECT COUNT(*) FROM sources
WHERE read_later_at IS NOT NULL AND read_later_done_at IS NULL
  AND instr(read_later_via, '"' || sqlc.arg(interest) || '"') > 0;

-- name: CountFavorites :one
SELECT COUNT(*) FROM sources WHERE favorite_at IS NOT NULL;

-- name: CountAttachedSources :one
SELECT COUNT(*) FROM sources
WHERE (CASE WHEN json_valid(meta)
           THEN COALESCE(CAST(json_extract(meta, '$.attached') AS TEXT), '')
           ELSE '' END) IN ('true', '1');

-- name: MaxSourceActivityAt :one
-- The newest ACTIVITY in the vault, in Unix milliseconds; 0 when the vault is empty. Activity is the
-- same instant the list orders by: the last real content change of a page, otherwise the arrival.
-- A reader watermark moves to it, so one acknowledgment settles both the "new" and the "updated"
-- mark, and no client clock is compared with a server clock: both sides of either mark are the
-- instants the index stores.
SELECT CAST(COALESCE(MAX(COALESCE(url_changed_at, imported_at)), 0) AS INTEGER) AS max_activity_at
FROM sources;

-- name: CountSourceActivityRoots :one
-- How many MAIN sources a Start batch touches: every matching source counts under the source that
-- OWNS it (its feed, sitemap or listing), once. A child whose owner is not in the index (a wiki
-- page's representation, a parent already gone) stands for itself, so nothing disappears from the
-- statistic.
--
-- The batch itself is the same two windows the list uses: an arrival strictly after the instant, and
-- a page whose content changed after it that did not also just arrive.
SELECT COUNT(*) FROM (
    SELECT COALESCE(owner.id, s.id) AS root_id
    FROM sources s
    LEFT JOIN sources owner
           ON json_valid(s.meta) AND owner.hash = json_extract(s.meta, '$.parent_hash')
    WHERE (sqlc.arg(arrived_since) > 0 AND s.imported_at > sqlc.arg(arrived_since))
       OR (sqlc.arg(changed_since) > 0
           AND s.url_changed_at > sqlc.arg(changed_since)
           AND s.imported_at <= sqlc.arg(changed_since))
    GROUP BY root_id
);

-- name: ListSourceActivityRoots :many
-- The MAIN sources themselves, most recently active first, at most a handful: the statistic shows a
-- few chips, and the number beside them counts the batch, not the owners.
SELECT * FROM sources root
WHERE root.id IN (
    SELECT COALESCE(owner.id, s.id)
    FROM sources s
    LEFT JOIN sources owner
           ON json_valid(s.meta) AND owner.hash = json_extract(s.meta, '$.parent_hash')
    WHERE (sqlc.arg(arrived_since) > 0 AND s.imported_at > sqlc.arg(arrived_since))
       OR (sqlc.arg(changed_since) > 0
           AND s.url_changed_at > sqlc.arg(changed_since)
           AND s.imported_at <= sqlc.arg(changed_since))
)
ORDER BY COALESCE(root.url_changed_at, root.imported_at) DESC, root.imported_at DESC, root.hash DESC
LIMIT sqlc.arg(lim);
