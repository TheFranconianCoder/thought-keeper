# ADR 0013: A cluster disagreement is repaired in place

## Status

Accepted (2026-12-05)

## Context

Cluster records are files and are the truth; `cluster_atoms` rows are the queryable cache. The cluster
pass writes the record first and the membership rows second. A process stopped between the two writes
leaves one record whose members do not match the index. On a live vault this happened with a single
cluster and 11 runs left from the previous process.

The start's consistency check reported that one disagreement and answered with a full reindex. On a
439,700-claim vault the claim phase wrote every claim through its own transaction with FTS triggers and
a provenance rewrite, at about 16 claims per second: more than six hours of read-only operation for a
one-cluster repair. `Reconcile` does not touch clusters, so no targeted repair existed.

## Rules & Solutions

- **The record decides ->** When a cluster record and its membership rows disagree, rewrite membership
  from the record in one transaction; delete a row whose record is gone. Leave dead record members to
  the cluster pass, which prunes them.
- **A local disagreement is local ->** Repair it in place after the consistency check finds it, then
  run the check again. A full reindex stays a deliberate rebuild, never the automatic answer to one
  mismatched cluster. A failed check or repair fails closed: the vault stays read-only until a
  restart, because writing to a half-repaired index is a guess.
- **A rebuild writes in batches ->** The claim phase of a reindex writes up to 500 claims per
  transaction and resolves every claim's provenance before the batch writes anything. A failed lookup
  rolls the batch back instead of dropping provenance.
- **Progress means completed work ->** The start watchdog's context covers the consistency check, the
  local repair and the rebuild, and the stall timer resets only when the completed count rises.
