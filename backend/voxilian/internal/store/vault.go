package store

import (
	"context"
	"errors"
	"math"

	"github.com/dlukt/voxilian/internal/store/gen"
	"github.com/jackc/pgx/v5"
)

const vaultLimit = 128

var ErrVaultFull = errors.New("store: vault exceeds regional capacity")

type VaultSnapshot struct {
	Owner    int64
	Region   string
	Roots    []PlayerBootstrapItemSnapshot
	Contents []ContainedItem
}

type VaultTree struct {
	Root     PlayerBootstrapItemSnapshot
	Contents []ContainedItem
}

// Tree never resolves a contained item as an independently retrievable
// root, even if the caller knows its durable identifier.
func (v VaultSnapshot) Tree(id int64) (VaultTree, bool) {
	for _, root := range v.Roots {
		if root.ID != id {
			continue
		}
		t := VaultTree{Root: root}
		for _, c := range v.Contents {
			if c.RootID == id {
				t.Contents = append(t.Contents, c)
			}
		}
		return t, true
	}
	return VaultTree{}, false
}

func (t VaultTree) Witnesses() []ItemWitness {
	out := make([]ItemWitness, len(t.Contents))
	for i, c := range t.Contents {
		out[i] = ItemWitness{ID: c.Item.ID, RootID: c.RootID, ParentID: c.ParentID, ExpectedRevision: c.Item.Revision}
	}
	return out
}

func loadVault(ctx context.Context, q *gen.Queries, o ServiceOrder) (VaultSnapshot, error) {
	rows, err := q.ListVaultRoots(ctx, gen.ListVaultRootsParams{Owner: o.CharacterID, Region: o.Scope})
	if err != nil {
		return VaultSnapshot{}, err
	}
	if len(rows) > vaultLimit {
		return VaultSnapshot{}, ErrVaultFull
	}
	v := VaultSnapshot{Owner: o.CharacterID, Region: o.Scope}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		if r.Slot.String != "vault" || r.Revision < 0 || r.Qty < 1 || r.Qty > math.MaxUint16 {
			return VaultSnapshot{}, ErrInvalidService
		}
		ids = append(ids, r.ID)
		v.Roots = append(v.Roots, PlayerBootstrapItemSnapshot{ID: r.ID, Revision: r.Revision, ProtoID: r.Proto, Hits: r.Hits, Qty: r.Qty, Enchants: r.Enchants, Slot: r.Slot.String})
	}
	v.Contents, err = loadBoundedContents(ctx, q, ids, int32(vaultLimit+1-len(ids)))
	if err != nil {
		return VaultSnapshot{}, err
	}
	if len(v.Roots)+len(v.Contents) > vaultLimit {
		return VaultSnapshot{}, ErrVaultFull
	}
	return v, nil
}

// LoadVault checks the banker's region and materializes all roots,
// parent links and revisions from a single PostgreSQL snapshot.
func (s *PGStore) LoadVault(ctx context.Context, o ServiceOrder) (VaultSnapshot, error) {
	if o.Kind != ServiceVaultList && o.Kind != LedgerVaultRetrieve && o.Kind != LedgerVaultStore {
		return VaultSnapshot{}, ErrInvalidService
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return VaultSnapshot{}, err
	}
	defer tx.Rollback(ctx)
	q := gen.New(tx)
	flags, err := q.LockServiceCustomer(ctx, o.CharacterID)
	if err != nil {
		return VaultSnapshot{}, serviceError(err)
	}
	if err = lockService(ctx, q, o, flags); err != nil {
		return VaultSnapshot{}, err
	}
	v, err := loadVault(ctx, q, o)
	if err != nil {
		return VaultSnapshot{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return VaultSnapshot{}, err
	}
	return v, nil
}
