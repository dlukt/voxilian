package sim

import (
	"context"
	"math"
)

type Commerce struct {
	Coins   int32
	Product func(int32) (Product, bool)
}

type Product struct {
	UnitPrice     uint32
	Hits, Version int32
	Bulk          uint16
	Currency      bool
}

type ServiceKind int16

// Write operations use the corresponding audit kind in §9.8.3.
const (
	BankDeposit   ServiceKind = 10
	BankWithdraw  ServiceKind = 11
	VaultStore    ServiceKind = 12
	VaultRetrieve ServiceKind = 13
	Purchase      ServiceKind = 15
	BankBalance   ServiceKind = 17
	VaultList     ServiceKind = 18
)

const VaultLimit = 128

type ServiceRequest struct {
	Kind         ServiceKind
	Actor, NPC   EntityID
	Item         int64
	Listing, Qty uint16
}

// Quote carries only server-derived pricing and catalog identities.
// It has no authority to commit. Admission recomputes it on the owner.
type Quote struct {
	Input                   ServiceRequest
	Owner                   CharacterID
	Service                 uint16
	Scope                   string
	Version, ProductVersion int32
	Coins, Proto, Hits, Qty int32
	Cost                    int64
}

func (m MobProfile) validService() bool {
	valid := func(name string) bool { return name == "" || name == "mainland" || name == "island" }
	if m.Role == "banker" {
		return valid(m.Bank) && valid(m.Vault) && (m.Bank != "" || m.Vault != "") && len(m.Listings) == 0
	}
	if m.Bank != "" || m.Vault != "" || m.Role != "vendor" && len(m.Listings) != 0 {
		return false
	}
	seen := make(map[uint16]bool)
	for _, l := range m.Listings {
		if l.ID == 0 || l.Item == 0 || l.Qty == 0 || l.Price == 0 || seen[l.ID] {
			return false
		}
		seen[l.ID] = true
	}
	return true
}

func (e *Engine) serviceContact(p, npc *entity) bool {
	d2 := distanceSquared(p.position, npc.position)
	if p.trance != nil || p.portalInFlight || d2 > 9 || !e.clearSight(p.position, npc.position, d2) {
		return false
	}
	return npc.mob == nil || npc.mob.slot.profile.Flags&MobLawful == 0 || p.durable.Flags&FlagMurderer == 0
}

func (e *Engine) Quote(r ServiceRequest) (Quote, error) {
	p, err := e.itemParticipant(r.Actor)
	if err != nil {
		return Quote{}, err
	}
	npc, err := e.registry.lookup(r.NPC)
	if err != nil {
		return Quote{}, err
	}
	if npc.mob == nil || !e.serviceContact(p, npc) || e.commerce.Product == nil || e.commerce.Coins <= 0 {
		return Quote{}, ErrActionDenied
	}
	m := npc.mob.slot.profile
	if m.Version <= 0 {
		return Quote{}, ErrActionDenied
	}
	q := Quote{Input: r, Owner: p.characterID, Service: m.ID, Version: m.Version, Coins: e.commerce.Coins}
	switch r.Kind {
	case BankBalance, BankDeposit, BankWithdraw:
		if m.Role != "banker" || m.Bank == "" || r.Item != 0 || r.Listing != 0 || (r.Kind == BankBalance) != (r.Qty == 0) {
			return Quote{}, ErrActionDenied
		}
		currency, ok := e.commerce.Product(q.Coins)
		if !ok || !currency.Currency || currency.Version < 1 {
			return Quote{}, ErrActionDenied
		}
		q.Scope, q.Qty, q.Proto, q.ProductVersion = m.Bank, int32(r.Qty), q.Coins, currency.Version
		if r.Kind == BankDeposit {
			q.Cost = int64(r.Qty)
		}
	case VaultList, VaultStore, VaultRetrieve:
		if m.Role != "banker" || m.Vault == "" || r.Qty != 0 || r.Listing != 0 || r.Item < 0 || (r.Kind == VaultList) != (r.Item == 0) {
			return Quote{}, ErrActionDenied
		}
		q.Scope = m.Vault
		if r.Kind == VaultStore {
			v := p.view()
			tree, err := v.extractRoot(r.Item)
			if err != nil {
				return Quote{}, err
			}
			if tree.item.directOnly() || e.curseLocked(tree.item) {
				return Quote{}, ErrActionDenied
			}
			q.Cost, err = e.commerce.storageFee(tree, q.Scope)
			if err != nil {
				return Quote{}, err
			}
		} else if r.Kind == VaultRetrieve && q.Scope == "island" {
			q.Cost = 1
		}
	case Purchase:
		if m.Role != "vendor" || r.Listing == 0 || r.Qty == 0 || r.Item != 0 {
			return Quote{}, ErrActionDenied
		}
		for _, l := range m.Listings {
			if l.ID != r.Listing {
				continue
			}
			qty := uint32(l.Qty) * uint32(r.Qty)
			prod, ok := e.commerce.Product(int32(l.Item))
			if !ok || prod.Currency || prod.Version < 1 || prod.Hits < 0 || qty > math.MaxUint16 {
				return Quote{}, ErrActionDenied
			}
			q.Cost = int64(l.Price) * int64(r.Qty)
			q.Proto, q.Qty, q.Hits, q.ProductVersion = int32(l.Item), int32(qty), prod.Hits, prod.Version
			return q, nil
		}
		return Quote{}, ErrActionDenied
	default:
		return Quote{}, ErrActionDenied
	}
	return q, nil
}

// At most 128 items, each with u16 quantity and bulk, charged at
// most twice per unit. The upper bound fits in an int64.
func (c Commerce) storageFee(tree parcel, region string) (int64, error) {
	if 1+len(tree.contents) > VaultLimit {
		return 0, ErrActionDenied
	}
	var fee int64
	add := func(i PlayerInventoryItemState) bool {
		prod, ok := c.Product(i.ProtoID)
		if !ok || prod.Bulk == 0 || i.Qty < 1 || i.Qty > math.MaxUint16 {
			return false
		}
		fee += int64(prod.Bulk) * int64(i.Qty)
		return true
	}
	if !add(tree.item) {
		return 0, ErrActionDenied
	}
	for _, child := range tree.contents {
		if !add(child.Item) {
			return 0, ErrActionDenied
		}
	}
	if region == "island" {
		fee *= 2
	}
	return fee, nil
}

// Payment uses only eligible coin stacks. The reagent allocator already
// provides stable ID order and all-or-nothing payment without a ring.
func (q Quote) Payment(v PlayerView) ([]StackDebit, error) {
	if q.Cost == 0 {
		return nil, nil
	}
	if q.Cost < 0 || q.Cost > InventoryLimit*math.MaxUint16 {
		return nil, ErrActionDenied
	}
	occupied := map[int64]bool{}
	for _, c := range v.Contents {
		occupied[c.RootID] = true
	}
	var eligible []PlayerInventoryItemState
	for _, i := range v.Durable.Items {
		if i.ProtoID == q.Coins && i.ID != q.Input.Item && !occupied[i.ID] {
			eligible = append(eligible, i)
		}
	}
	debits, _, err := debitReagents(eligible, []ReagentCost{{ProtoID: q.Coins, Qty: int32(q.Cost)}}, 0)
	return debits, err
}

func (r ServiceRequest) apply(e *Engine) (Quote, error) { return e.Quote(r) }
func (e *Engine) EnqueueQuote(ctx context.Context, r ServiceRequest) (Quote, error) {
	return submitOwner(ctx, e, r)
}
