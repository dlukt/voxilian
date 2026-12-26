package sim

import (
	"context"
	"slices"
)

// VaultView is a single private, materialized region. Revisions and
// durable IDs remain server-side even when the items are projected.
type VaultView struct {
	Owner     CharacterID
	Region    string
	Roots     []PlayerInventoryItemState
	Contents  []ContainedItem
	Revisions map[int64]int64
}

type VaultMark struct{ ID, ParentID, Revision int64 }
type VaultClaim struct {
	Owner   CharacterID
	Region  string
	Entries []VaultMark
}

func (v VaultView) Valid() bool {
	n := len(v.Roots) + len(v.Contents)
	if v.Owner <= 0 || v.Region != "mainland" && v.Region != "island" || n > VaultLimit || len(v.Revisions) != n || ValidateInventory(v.Roots, v.Contents) != nil {
		return false
	}
	known := func(id int64) bool { r, ok := v.Revisions[id]; return ok && r >= 0 }
	for _, i := range v.Roots {
		if i.Slot != "vault" || !known(i.ID) {
			return false
		}
	}
	for _, c := range v.Contents {
		if !known(c.Item.ID) {
			return false
		}
	}
	return true
}

// Claim binds the root handle to all revisions and edges the viewer saw.
// Moving across branches of the same region preserves the authority.
func (v VaultView) Claim(id int64) (VaultClaim, bool) {
	if !v.Valid() {
		return VaultClaim{}, false
	}
	for _, root := range v.Roots {
		if root.ID != id {
			continue
		}
		claim := VaultClaim{Owner: v.Owner, Region: v.Region, Entries: []VaultMark{{ID: id, Revision: v.Revisions[id]}}}
		for _, c := range v.Contents {
			if c.RootID == id {
				claim.Entries = append(claim.Entries, VaultMark{ID: c.Item.ID, ParentID: c.ParentID, Revision: v.Revisions[c.Item.ID]})
			}
		}
		return claim, true
	}
	return VaultClaim{}, false
}

type VaultTree struct {
	Root     PlayerInventoryItemState
	Contents []ContainedItem
}
type VaultSettlement struct {
	Cash Settlement
	Tree VaultTree
}

func (e *Engine) BeginVault(q Quote, v VaultView, claim VaultClaim) (VaultSettlement, error) {
	live, err := e.Quote(q.Input)
	if err != nil {
		return VaultSettlement{}, err
	}
	if live != q || v.Owner != q.Owner || v.Region != q.Scope || !v.Valid() {
		return VaultSettlement{}, ErrActionDenied
	}
	p, err := e.itemParticipant(q.Input.Actor)
	if err != nil {
		return VaultSettlement{}, err
	}
	after := p.view()
	debits, err := q.Payment(after)
	if err != nil {
		return VaultSettlement{}, err
	}
	applyDebits(&after.Durable, debits)
	var tree parcel
	switch q.Input.Kind {
	case VaultStore:
		if claim.Owner != 0 || claim.Region != "" || len(claim.Entries) > 0 {
			return VaultSettlement{}, ErrActionDenied
		}
		tree, err = after.extractRoot(q.Input.Item)
		if err != nil || len(v.Roots)+len(v.Contents)+len(tree.contents)+1 > VaultLimit {
			return VaultSettlement{}, ErrActionDenied
		}
		if _, ok := v.Revisions[tree.item.ID]; ok {
			return VaultSettlement{}, ErrActionDenied
		}
		for _, c := range tree.contents {
			if _, ok := v.Revisions[c.Item.ID]; ok {
				return VaultSettlement{}, ErrActionDenied
			}
		}
	case VaultRetrieve:
		fresh, ok := v.Claim(q.Input.Item)
		if !ok || fresh.Region != claim.Region || fresh.Owner != claim.Owner || !slices.Equal(fresh.Entries, claim.Entries) {
			return VaultSettlement{}, ErrActionDenied
		}
		source := PlayerView{Durable: freezePlayerDurableState(PlayerDurableState{Items: v.Roots}), Contents: cloneContents(v.Contents)}
		tree, err = source.extractRoot(q.Input.Item)
		if err != nil || inventorySpace(after) < len(tree.contents)+1 {
			return VaultSettlement{}, ErrActionDenied
		}
		after.addPack(tree)
		if ValidateInventory(after.Durable.Items, after.Contents) != nil {
			return VaultSettlement{}, ErrActionDenied
		}
	default:
		return VaultSettlement{}, ErrActionDenied
	}
	cash, err := e.holdSettlement(p, after, debits, q, 0)
	if err != nil {
		return VaultSettlement{}, err
	}
	tree.item.Enchants = slices.Clone(tree.item.Enchants)
	return VaultSettlement{Cash: cash, Tree: VaultTree{Root: tree.item, Contents: cloneContents(tree.contents)}}, nil
}

type beginVault struct {
	q     Quote
	v     VaultView
	claim VaultClaim
}

func (r beginVault) apply(e *Engine) (VaultSettlement, error) { return e.BeginVault(r.q, r.v, r.claim) }
func (e *Engine) EnqueueBeginVault(ctx context.Context, q Quote, v VaultView, claim VaultClaim) (VaultSettlement, error) {
	return submitOwner(ctx, e, beginVault{q, v, claim})
}
