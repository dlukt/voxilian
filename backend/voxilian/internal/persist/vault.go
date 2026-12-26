package persist

import (
	"context"
	"errors"
	"time"

	"github.com/dlukt/voxilian/internal/sim"
	"github.com/dlukt/voxilian/internal/store"
)

func mappedVault(v store.VaultSnapshot) (sim.VaultView, error) {
	out := sim.VaultView{Owner: sim.CharacterID(v.Owner), Region: v.Region, Contents: mapContents(v.Contents), Revisions: make(map[int64]int64, len(v.Roots)+len(v.Contents))}
	for _, r := range v.Roots {
		out.Roots = append(out.Roots, sim.PlayerInventoryItemState{ID: r.ID, ProtoID: r.ProtoID, Qty: r.Qty, Hits: r.Hits, Enchants: append([]byte(nil), r.Enchants...), Slot: r.Slot})
		out.Revisions[r.ID] = r.Revision
	}
	for _, c := range v.Contents {
		out.Revisions[c.Item.ID] = c.Item.Revision
	}
	if !out.Valid() {
		return sim.VaultView{}, sim.ErrActionDenied
	}
	return out, nil
}

// A vault read never registers the displayed items in the player's
// carried inventory. Admission compares the previous view to a fresh
// read. A move returns the replacement snapshot from its own commit.
func (p *Players) Vault(ctx context.Context, r sim.ServiceRequest, claim sim.VaultClaim) (sim.VaultView, error) {
	if r.Kind != sim.VaultList && r.Kind != sim.VaultStore && r.Kind != sim.VaultRetrieve {
		return sim.VaultView{}, sim.ErrActionDenied
	}
	release, err := p.reserveService(r.Actor)
	if err != nil {
		return sim.VaultView{}, err
	}
	defer release()
	q, err := p.engine.EnqueueQuote(ctx, r)
	if err != nil {
		return sim.VaultView{}, err
	}
	snapshot, err := p.store.LoadVault(ctx, serviceOrder(q))
	if errors.Is(err, store.ErrInvalidService) || errors.Is(err, store.ErrVaultFull) {
		return sim.VaultView{}, sim.ErrActionDenied
	}
	if err != nil {
		return sim.VaultView{}, err
	}
	v, err := mappedVault(snapshot)
	if err != nil {
		return sim.VaultView{}, err
	}
	if r.Kind == sim.VaultList {
		again, err := p.engine.EnqueueQuote(ctx, r)
		if err != nil {
			return sim.VaultView{}, err
		}
		if again != q {
			return sim.VaultView{}, sim.ErrActionDenied
		}
		return v, nil
	}
	s, err := p.engine.EnqueueBeginVault(ctx, q, v, claim)
	if err != nil {
		return sim.VaultView{}, err
	}
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	next, err := p.moveVault(work, s, v)
	if err = p.finishService(s.Cash, 0, err); err != nil {
		return sim.VaultView{}, err
	}
	return next, nil
}

func vaultItem(i sim.PlayerInventoryItemState, rev int64) store.PlayerBootstrapItemSnapshot {
	return store.PlayerBootstrapItemSnapshot{ID: i.ID, Revision: rev, ProtoID: i.ProtoID, Qty: i.Qty, Hits: i.Hits, Slot: i.Slot, Enchants: i.Enchants}
}

func (p *Players) moveVault(ctx context.Context, s sim.VaultSettlement, v sim.VaultView) (sim.VaultView, error) {
	root := s.Tree.Root
	key := deathItemKey(root.ID)
	owner := int64(v.Owner)
	retrieve := s.Cash.Quote.Input.Kind == sim.VaultRetrieve
	tree := store.VaultTree{Root: vaultItem(root, 0)}
	for _, c := range s.Tree.Contents {
		rev := v.Revisions[c.Item.ID]
		if !retrieve {
			state, err := p.saver.Inspect(deathItemKey(c.Item.ID))
			if err != nil {
				return sim.VaultView{}, err
			}
			if state.Blocked {
				return sim.VaultView{}, sim.ErrSaverReconcileRequired
			}
			if state.InFlight || state.Dirty {
				return sim.VaultView{}, sim.ErrPlayerBusy
			}
			rev = state.KnownRevision
		}
		tree.Contents = append(tree.Contents, store.ContainedItem{RootID: c.RootID, ParentID: c.ParentID, Item: vaultItem(c.Item, rev)})
	}
	if retrieve {
		if err := p.trackKey(owner, key, v.Revisions[root.ID]); err != nil {
			return sim.VaultView{}, err
		}
	}
	var next store.VaultSnapshot
	_, err := p.writeService(ctx, s.Cash, []sim.AggregateKey{key}, func(r store.SettlementRequest, rev map[sim.AggregateKey]int64) (int64, error) {
		tree.Root.Revision = rev[key]
		var err error
		next, err = p.store.CommitVault(ctx, r, tree)
		return 0, err
	})
	if err != nil {
		if retrieve && !errors.Is(err, sim.ErrSaverReconcileRequired) {
			if drop := p.retireKey(owner, key); drop != nil {
				return sim.VaultView{}, errors.Join(err, drop, sim.ErrPlayerRecoveryRequired)
			}
		}
		return sim.VaultView{}, err
	}
	// No write is allowed between changing registration ownership and
	// installing the committed image on the held player.
	if !retrieve {
		err = p.retireKey(owner, key)
	}
	for _, c := range tree.Contents {
		if err != nil {
			break
		}
		child := deathItemKey(c.Item.ID)
		if retrieve {
			err = p.trackKey(owner, child, c.Item.Revision)
		} else {
			err = p.retireKey(owner, child)
		}
	}
	if err != nil {
		return sim.VaultView{}, errors.Join(err, sim.ErrPlayerRecoveryRequired)
	}
	out, err := mappedVault(next)
	if err != nil {
		return sim.VaultView{}, errors.Join(err, sim.ErrPlayerRecoveryRequired)
	}
	return out, nil
}
