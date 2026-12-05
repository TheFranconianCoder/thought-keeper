package usecases

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"github.com/oklog/ulid/v2"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
)

// clusterRepairPage bounds one membership read. A vault holds tens of thousands of clusters; one
// statement for all of them would either hit a bound-variable limit or hold a long read open.
const clusterRepairPage = 10_000

// ClusterRepairResult reports what the local repair wrote. Repaired counts membership rows rewritten
// from their record; Removed counts rows whose record file is actually gone.
type ClusterRepairResult struct {
	Repaired int
	Removed  int
}

// RepairClusters settles a record/membership disagreement at start. The cluster record is the truth
// and cluster_atoms is its cache, so one interrupted cluster write is repaired in place: there is no
// reason to rebuild a 439,000-claim index for one bad row.
//
// Dead members in a RECORD are left alone — the cluster pass prunes them. They are excluded from the
// membership written here, which is what the consistency check compares. A row is deleted ONLY when
// its record file is provably absent: ScanMetas skips unreadable records, so a missing entry in its
// result is not evidence that the file is gone. A failed lookup aborts the repair.
func (uc Maintenance) RepairClusters(ctx context.Context) (ClusterRepairResult, error) {
	var res ClusterRepairResult
	if err := ctx.Err(); err != nil {
		return res, err
	}
	if uc.ClusterStore == nil || uc.ClusterRepo == nil || uc.Atoms == nil {
		return res, nil
	}
	records, err := uc.ClusterStore.ScanMetas(ctx)
	if err != nil {
		return res, fmt.Errorf("cluster repair: scan records: %w", err)
	}
	ids, err := uc.Atoms.AtomIDs(ctx)
	if err != nil {
		return res, fmt.Errorf("cluster repair: list claims: %w", err)
	}
	exists := make(map[ulid.ULID]bool, len(ids))
	for _, id := range ids {
		exists[id] = true
	}

	rows := make(map[ulid.ULID][]ulid.ULID, len(records))
	for offset := 0; ; offset += clusterRepairPage {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		page, pErr := uc.ClusterRepo.ListClusters(ctx, clusterRepairPage, offset)
		if pErr != nil {
			return res, fmt.Errorf("cluster repair: list membership rows: %w", pErr)
		}
		for _, row := range page {
			rows[row.ID] = row.Atoms
		}
		if len(page) < clusterRepairPage {
			break
		}
	}
	// One monotonically rising count across both loops: the reader's bar must not jump from 100%
	// back to 0% when the orphan pass begins, and the watchdog sees real work in that pass too.
	total := len(records) + len(rows)
	want := make(map[ulid.ULID]bool, len(records))
	for i, rec := range records {
		if i%100 == 0 {
			if err := ctx.Err(); err != nil {
				return res, err
			}
			uc.progress("checking", i, total)
		}
		want[rec.ID] = true
		live := make([]ulid.ULID, 0, len(rec.Atoms))
		for _, id := range rec.Atoms {
			if exists[id] {
				live = append(live, id)
			}
		}
		row, ok := rows[rec.ID]
		if ok && sameULIDSet(row, live) {
			continue
		}
		reason := "membership does not match the record"
		if !ok {
			reason = "the record has no membership row"
		}
		if err := uc.mirrorClusterRecord(ctx, rec.ID, rec, exists); err != nil {
			return res, fmt.Errorf("cluster repair: rewrite %s: %w", rec.ID, err)
		}
		res.Repaired++
		if uc.Log != nil {
			uc.Log.Info("cluster repair: wrote membership from the record",
				"cluster", rec.ID, "reason", reason, "members", len(live))
		}
	}

	// ScanMetas skips an unreadable or malformed .meta file. A row for such a file is NOT orphaned,
	// so read the file directly before deciding: a real record is mirrored, a missing one may have
	// its row removed, and any other read error stops the repair without a write.
	j := 0
	for id := range rows {
		if want[id] {
			continue
		}
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if j%100 == 0 {
			uc.progress("checking", len(records)+j, total)
		}
		rec, rErr := uc.ClusterStore.ReadMeta(ctx, id)
		j++
		switch {
		case rErr == nil:
			if err := uc.mirrorClusterRecord(ctx, id, rec, exists); err != nil {
				return res, fmt.Errorf("cluster repair: rewrite scanned-missing record %s: %w", id, err)
			}
			res.Repaired++
			if uc.Log != nil {
				uc.Log.Info("cluster repair: wrote membership from a record the scan skipped", "cluster", id)
			}
		case errors.Is(rErr, fs.ErrNotExist):
			if err := uc.ClusterRepo.DeleteCluster(ctx, id); err != nil {
				return res, fmt.Errorf("cluster repair: delete row %s: %w", id, err)
			}
			res.Removed++
			if uc.Log != nil {
				uc.Log.Info("cluster repair: removed a row without a record", "cluster", id)
			}
		default:
			return res, fmt.Errorf("cluster repair: read record %s: %w", id, rErr)
		}
	}
	uc.progress("checking", total, total)
	return res, nil
}

// mirrorClusterRecord writes one record's live membership to the index. The row id is passed in
// explicitly: a malformed record file can carry a different id, and writing under that id would
// leave the orphaned row in place so the next start demands another repair. Dead members stay in
// the record file for the cluster pass to prune; they are never written back as live rows.
func (uc Maintenance) mirrorClusterRecord(ctx context.Context, id ulid.ULID, rec entities.Cluster, exists map[ulid.ULID]bool) error {
	fixed := rec
	fixed.ID = id
	fixed.Atoms = make([]ulid.ULID, 0, len(rec.Atoms))
	for _, id := range rec.Atoms {
		if exists[id] {
			fixed.Atoms = append(fixed.Atoms, id)
		}
	}
	return uc.ClusterRepo.SaveCluster(ctx, fixed)
}
