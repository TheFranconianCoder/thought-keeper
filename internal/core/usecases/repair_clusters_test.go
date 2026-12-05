package usecases

import (
	"context"
	"errors"
	"io/fs"
	"testing"

	"github.com/oklog/ulid/v2"

	"github.com/TheFranconianCoder/thought-keeper/internal/core/entities"
	"github.com/TheFranconianCoder/thought-keeper/internal/core/usecases/interfaces"
)

type repairAtoms struct {
	interfaces.AtomRepository
	ids []ulid.ULID
	err error
}

func (a *repairAtoms) AtomIDs(context.Context) ([]ulid.ULID, error) { return a.ids, a.err }

type repairStore struct {
	interfaces.ClusterStore
	records  []entities.Cluster
	err      error
	readMeta func(ulid.ULID) (entities.Cluster, error)
}

func (s *repairStore) ScanMetas(context.Context) ([]entities.Cluster, error) {
	return s.records, s.err
}

func (s *repairStore) ReadMeta(_ context.Context, id ulid.ULID) (entities.Cluster, error) {
	if s.readMeta != nil {
		return s.readMeta(id)
	}
	for _, rec := range s.records {
		if rec.ID == id {
			return rec, nil
		}
	}
	return entities.Cluster{}, fs.ErrNotExist
}

type repairRepo struct {
	interfaces.ClusterRepository
	rows      map[ulid.ULID][]ulid.ULID
	saved     []entities.Cluster
	deleted   []ulid.ULID
	saveErr   error
	deleteErr error
	listErr   error
}

func (r *repairRepo) ListClusters(_ context.Context, _, _ int) ([]entities.Cluster, error) {
	if r.listErr != nil {
		return nil, r.listErr
	}
	out := make([]entities.Cluster, 0, len(r.rows))
	for id, atoms := range r.rows {
		out = append(out, entities.Cluster{ID: id, Atoms: atoms})
	}
	return out, nil
}

func (r *repairRepo) SaveCluster(_ context.Context, c entities.Cluster) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	r.saved = append(r.saved, c)
	return nil
}

func (r *repairRepo) DeleteCluster(_ context.Context, id ulid.ULID) error {
	if r.deleteErr != nil {
		return r.deleteErr
	}
	r.deleted = append(r.deleted, id)
	return nil
}

func repairFixture(records []entities.Cluster, rows map[ulid.ULID][]ulid.ULID, live []ulid.ULID) (Maintenance, *repairRepo) {
	repo := &repairRepo{rows: rows}
	return Maintenance{
		Atoms:        &repairAtoms{ids: live},
		ClusterStore: &repairStore{records: records},
		ClusterRepo:  repo,
	}, repo
}

// TestRepairClustersRewritesOnlyTheDisagreeingRow: one broken cluster is repaired from its record;
// a cluster whose row already matches is left alone.
func TestRepairClustersRewritesOnlyTheDisagreeingRow(t *testing.T) {
	member := ulid.Make()
	good := ulid.Make()
	bad := ulid.Make()
	other := ulid.Make()
	uc, repo := repairFixture(
		[]entities.Cluster{
			{ID: good, Atoms: []ulid.ULID{member}},
			{ID: bad, Atoms: []ulid.ULID{other}},
		},
		map[ulid.ULID][]ulid.ULID{
			good: {member},
			bad:  {member},
		},
		[]ulid.ULID{member, other},
	)

	res, err := uc.RepairClusters(context.Background())
	if err != nil {
		t.Fatalf("repair: %v", err)
	}
	if res.Repaired != 1 || res.Removed != 0 {
		t.Fatalf("res = %+v, want one repaired row", res)
	}
	if len(repo.saved) != 1 || repo.saved[0].ID != bad {
		t.Fatalf("saved = %v, want only the disagreeing cluster", repo.saved)
	}
	if len(repo.saved[0].Atoms) != 1 || repo.saved[0].Atoms[0] != other {
		t.Fatalf("membership = %v, want the record's member", repo.saved[0].Atoms)
	}
}

// TestRepairClustersRestoresARecordWithoutARow and TestRepairClustersDeletesARowWithoutARecord cover
// the two one-sided cases the consistency check also reports.
func TestRepairClustersRestoresARecordWithoutARow(t *testing.T) {
	member := ulid.Make()
	id := ulid.Make()
	uc, repo := repairFixture(
		[]entities.Cluster{{ID: id, Atoms: []ulid.ULID{member}}},
		map[ulid.ULID][]ulid.ULID{},
		[]ulid.ULID{member},
	)

	res, err := uc.RepairClusters(context.Background())
	if err != nil {
		t.Fatalf("repair: %v", err)
	}
	if res.Repaired != 1 || len(repo.saved) != 1 || repo.saved[0].ID != id {
		t.Fatalf("res = %+v saved = %v, want the missing row restored", res, repo.saved)
	}
}

func TestRepairClustersDeletesARowWithoutARecord(t *testing.T) {
	id := ulid.Make()
	uc, repo := repairFixture(nil, map[ulid.ULID][]ulid.ULID{id: nil}, nil)

	res, err := uc.RepairClusters(context.Background())
	if err != nil {
		t.Fatalf("repair: %v", err)
	}
	if res.Removed != 1 || len(repo.deleted) != 1 || repo.deleted[0] != id {
		t.Fatalf("res = %+v deleted = %v, want the orphaned row removed", res, repo.deleted)
	}
}

// TestRepairClustersExcludesDeadMembersFromMembership: a claim file that is gone is not written into
// the index, but the RECORD keeps it for the cluster pass to prune.
func TestRepairClustersExcludesDeadMembersFromMembership(t *testing.T) {
	live := ulid.Make()
	dead := ulid.Make()
	id := ulid.Make()
	uc, repo := repairFixture(
		[]entities.Cluster{{ID: id, Atoms: []ulid.ULID{live, dead}}},
		map[ulid.ULID][]ulid.ULID{id: {live, dead}},
		[]ulid.ULID{live},
	)

	if _, err := uc.RepairClusters(context.Background()); err != nil {
		t.Fatalf("repair: %v", err)
	}
	if len(repo.saved) != 1 || len(repo.saved[0].Atoms) != 1 || repo.saved[0].Atoms[0] != live {
		t.Fatalf("membership = %v, want only the live claim", repo.saved)
	}
}

// TestRepairClustersWritesEmptyMembershipWhenEveryMemberIsDead: a record whose claims are all gone
// keeps its file for the cluster pass, but its index membership becomes empty.
func TestRepairClustersWritesEmptyMembershipWhenEveryMemberIsDead(t *testing.T) {
	dead := ulid.Make()
	id := ulid.Make()
	uc, repo := repairFixture(
		[]entities.Cluster{{ID: id, Atoms: []ulid.ULID{dead}}},
		map[ulid.ULID][]ulid.ULID{id: {dead}},
		nil,
	)

	if _, err := uc.RepairClusters(context.Background()); err != nil {
		t.Fatalf("repair: %v", err)
	}
	if len(repo.saved) != 1 || len(repo.saved[0].Atoms) != 0 {
		t.Fatalf("membership = %v, want an empty membership", repo.saved)
	}
}

// TestRepairClustersStopsOnAFailedWrite: a failed membership write or delete aborts the pass, so a
// later cluster is not silently left half-repaired.
func TestRepairClustersStopsOnAFailedWrite(t *testing.T) {
	member := ulid.Make()
	bad := ulid.Make()
	uc, repo := repairFixture(
		[]entities.Cluster{{ID: bad, Atoms: []ulid.ULID{member}}},
		map[ulid.ULID][]ulid.ULID{bad: nil},
		[]ulid.ULID{member},
	)
	repo.saveErr = errors.New("database is locked")
	if _, err := uc.RepairClusters(context.Background()); err == nil {
		t.Fatal("a failed membership write did not abort the repair")
	}

	uc, repo = repairFixture(nil, map[ulid.ULID][]ulid.ULID{ulid.Make(): nil}, nil)
	repo.deleteErr = errors.New("database is locked")
	if _, err := uc.RepairClusters(context.Background()); err == nil {
		t.Fatal("a failed row delete did not abort the repair")
	}
}

// TestRepairClustersKeepsAnUnreadableRecord: ScanMetas skips broken .meta files, so a row whose file
// is unreadable must NOT be deleted. The check aborts and leaves the row for a full rebuild.
func TestRepairClustersKeepsAnUnreadableRecord(t *testing.T) {
	id := ulid.Make()
	uc, repo := repairFixture(nil, map[ulid.ULID][]ulid.ULID{id: nil}, nil)
	store := uc.ClusterStore.(*repairStore)
	store.readMeta = func(ulid.ULID) (entities.Cluster, error) {
		return entities.Cluster{}, fs.ErrPermission
	}

	if _, err := uc.RepairClusters(context.Background()); err == nil {
		t.Fatal("an unreadable record did not abort the repair")
	}
	if len(repo.deleted) != 0 || len(repo.saved) != 0 {
		t.Fatalf("an unreadable record still wrote: saved=%d deleted=%d", len(repo.saved), len(repo.deleted))
	}
}

// TestRepairClustersKeepsTheRowId: a malformed record can carry a different id than its file name.
// Mirroring it must write the membership under the ROW's id, or the orphan row stays and the next
// start asks for another repair.
func TestRepairClustersKeepsTheRowId(t *testing.T) {
	rowID := ulid.Make()
	member := ulid.Make()
	foreign := entities.Cluster{ID: ulid.Make(), Atoms: []ulid.ULID{member}}
	uc, repo := repairFixture(nil, map[ulid.ULID][]ulid.ULID{rowID: nil}, []ulid.ULID{member})
	uc.ClusterStore.(*repairStore).readMeta = func(ulid.ULID) (entities.Cluster, error) {
		return foreign, nil
	}

	if _, err := uc.RepairClusters(context.Background()); err != nil {
		t.Fatalf("repair: %v", err)
	}
	if len(repo.saved) != 1 || repo.saved[0].ID != rowID {
		t.Fatalf("saved = %v, want membership under row %s", repo.saved, rowID)
	}
	if len(repo.deleted) != 0 {
		t.Fatalf("a record that exists was deleted: %v", repo.deleted)
	}
}

// TestRepairClustersAbortsOnAFailedRead: a failed lookup must not turn into a deletion or a rewrite.
func TestRepairClustersAbortsOnAFailedRead(t *testing.T) {
	id := ulid.Make()
	uc, repo := repairFixture(nil, map[ulid.ULID][]ulid.ULID{id: nil}, nil)
	uc.Atoms = &repairAtoms{err: errors.New("database is locked")}

	if _, err := uc.RepairClusters(context.Background()); err == nil {
		t.Fatal("repair continued after a failed claim lookup")
	}
	if len(repo.deleted) != 0 || len(repo.saved) != 0 {
		t.Fatalf("a failed lookup still wrote: saved=%d deleted=%d", len(repo.saved), len(repo.deleted))
	}

	uc, repo = repairFixture(nil, nil, nil)
	uc.ClusterRepo = &repairRepo{listErr: errors.New("database is locked")}
	if _, err := uc.RepairClusters(context.Background()); err == nil {
		t.Fatal("repair continued after a failed membership read")
	}
	if len(repo.deleted) != 0 || len(repo.saved) != 0 {
		t.Fatalf("a failed read still wrote: saved=%d deleted=%d", len(repo.saved), len(repo.deleted))
	}
}
