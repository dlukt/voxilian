package store

import (
	"context"
	"encoding/json"
	"math"

	"github.com/dlukt/voxilian/internal/store/gen"
)

// The immutable catalog quote is checked against the actual products
// under the catalog writer's lock order. No client can choose the bulk.
func (t VaultTree) validFee(o ServiceOrder, prods []gen.ServiceProduct) bool {
	if o.Kind == LedgerVaultRetrieve {
		if o.Scope == "mainland" {
			return o.Cost == 0
		}
		return o.Cost == 1
	}
	bulk := make(map[int32]int64, len(prods))
	for _, p := range prods {
		var d struct{ Bulk uint16 }
		if json.Unmarshal(p.Base, &d) != nil || p.Version < 1 {
			return false
		}
		bulk[p.ID] = int64(max(1, d.Bulk))
	}
	fee := int64(0)
	add := func(i PlayerBootstrapItemSnapshot) bool {
		if i.Qty < 1 || i.Qty > math.MaxUint16 || bulk[i.ProtoID] == 0 {
			return false
		}
		fee += bulk[i.ProtoID] * int64(i.Qty)
		return true
	}
	if !add(t.Root) {
		return false
	}
	for _, c := range t.Contents {
		if !add(c.Item) {
			return false
		}
	}
	if o.Scope == "island" {
		fee *= 2
	}
	return fee == o.Cost
}

func (t VaultTree) matches(o ServiceOrder, d lockedItemData, actual []ContainedItem) bool {
	r := t.Root
	current := d.items[r.ID]
	if current.ID != r.ID || current.Proto != r.ProtoID || current.Qty != r.Qty || current.Revision != r.Revision || r.Qty < 1 || r.Qty > math.MaxUint16 {
		return false
	}
	if o.Kind == LedgerVaultStore {
		if !d.located(r.ID, Place{Owner: o.CharacterID, Slot: r.Slot}) {
			return false
		}
	} else {
		loc := d.locations[r.ID]
		if loc.Kind != 3 || loc.CharacterID.Int64 != o.CharacterID || loc.VaultRegion.String != o.Scope || r.Slot != "vault" || loc.Slot.String != "vault" {
			return false
		}
	}
	if len(t.Contents) != len(actual) {
		return false
	}
	expected := make(map[int64]ContainedItem, len(t.Contents))
	for _, c := range t.Contents {
		expected[c.Item.ID] = c
	}
	for _, c := range actual {
		a, ok := expected[c.Item.ID]
		if !ok || a.RootID != c.RootID || a.ParentID != c.ParentID || a.Item.Revision != c.Item.Revision || a.Item.Qty != c.Item.Qty || a.Item.ProtoID != c.Item.ProtoID {
			return false
		}
	}
	return true
}

// CommitVault moves only the outer root. Descendants stay in their
// existing containers and all remain covered by protection and pricing.
// Return the replacement view from the very same transaction.
func (s *PGStore) CommitVault(ctx context.Context, r SettlementRequest, t VaultTree) (VaultSnapshot, error) {
	o, root := r.Order, t.Root
	if (o.Kind != LedgerVaultRetrieve && o.Kind != LedgerVaultStore) || r.Bank != (BankSnapshot{}) || r.Balance != 0 || root.ID <= 0 || root.ID != o.ItemID || len(t.Contents) >= vaultLimit {
		return VaultSnapshot{}, ErrInvalidService
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return VaultSnapshot{}, err
	}
	defer tx.Rollback(ctx)
	data, err := s.beginSettlement(ctx, tx, r, &t)
	if err != nil {
		return VaultSnapshot{}, err
	}
	q := gen.New(tx)
	contents, err := loadBoundedContents(ctx, q, []int64{root.ID}, vaultLimit)
	if err != nil {
		return VaultSnapshot{}, err
	}
	if !t.matches(o, data, contents) {
		s.recordStale("item")
		return VaultSnapshot{}, staleRevision("vault tree", root.ID, root.Revision)
	}
	dest := Place{Owner: o.CharacterID, Slot: "pack"}
	if o.Kind == LedgerVaultStore {
		dest.Region, dest.Slot = o.Scope, "vault"
	}
	i := data.items[root.ID]
	if _, err = saveItemSnapshotTx(ctx, tx, ItemSnapshot{ID: i.ID, ExpectedRevision: i.Revision, Qty: i.Qty, Hits: i.Hits, Enchants: i.Enchants, Location: dest.location()}); err != nil {
		return VaultSnapshot{}, err
	}
	if err = checkInventoryResult(ctx, q, o.CharacterID); err != nil {
		return VaultSnapshot{}, err
	}
	view, err := loadVault(ctx, q, o)
	if err != nil {
		return VaultSnapshot{}, err
	}
	if err = o.audit(ctx, q, o.Kind, i.ID, i.Qty, 0); err != nil {
		return VaultSnapshot{}, err
	}
	if o.Cost > 0 {
		if err = o.audit(ctx, q, LedgerVaultFee, i.ID, 0, -o.Cost); err != nil {
			return VaultSnapshot{}, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return VaultSnapshot{}, err
	}
	return view, nil
}
